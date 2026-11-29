// Package scan 执行只读的文件系统遍历，将规则转化为 Candidates。它绝不修改磁盘。
//
// 设计要点：
//   - 遍历遵守 symlink 监狱：绝不跟随链接。之后删除一个链接只会移除该链接本身，
//     这是安全的；但我们绝不能对链接计算大小或穿越它。
//   - 计算大小采用廉价的汇总方式（cleanzo 的 dir_sizes 思路）：直接对文件 stat，
//     而不是调用外部 `du`。
//   - 并发是有界的。目录枚举在一个 worker 池上运行，从而让多块磁盘保持忙碌，
//     又不会无节制地生成 goroutine。
//   - 每个公开入口都接收一个 context，以便 GUI/CLI 能在扫描中途取消。
package scan

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/registry"
	"github.com/HanoCode/agent-cache-clean/internal/safety"
)

// Options 用于调校一次扫描。
type Options struct {
	// Env 用于解析 "~" 和操作系统路径。
	Env paths.Env
	// Now 作为年龄计算的基准。默认为 time.Now()。
	Now time.Time
	// Workers 限制并行计算目录大小的 worker 池规模。默认为 8。
	Workers int
	// ExtraProtected 是额外的绝对受保护路径（用户规则）。
	ExtraProtected []string
	// IncludeOrphans 为 true 时，还会报告那些二进制已不存在但 home 仍在的
	// agent（即孤立目录）。
	IncludeOrphans bool
}

// Result 是一次扫描的结果。
type Result struct {
	Candidates []domain.Candidate
	// Agents 是贡献了候选的 agent 列表。
	Agents []*registry.Agent
	// Errors 是非致命的逐路径问题（无法读取的目录、stat 失败等）。即使存在
	// 错误，扫描也算成功；这些错误会被抛出，以便 UI 显示"N 个路径无法读取"。
	Errors []ScanError
}

// ScanError 表示读取磁盘时遇到的一个非致命问题。
type ScanError struct {
	Path string
	Err  error
}

// Scanner 读取磁盘并产出候选。
type Scanner struct {
	opts  Options
	guard *safety.Guard
}

// New 构建一个 Scanner。
func New(opts Options) *Scanner {
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.Workers <= 0 {
		opts.Workers = 8
	}
	return &Scanner{
		opts:  opts,
		guard: safety.NewGuard(opts.Env, opts.Now, opts.ExtraProtected),
	}
}

// Run 扫描每个已检测到的 agent（若 ids 非空，则仅扫描这些），并返回带有标记的候选。
func (s *Scanner) Run(ctx context.Context, reg *registry.Registry, ids []string) (*Result, error) {
	var agents []*registry.Agent
	if len(ids) > 0 {
		for _, id := range ids {
			if a, ok := reg.Find(id); ok {
				agents = append(agents, a)
			}
		}
	} else {
		agents = reg.Detected(s.opts.Env)
	}

	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		out  []domain.Candidate
		errs []ScanError
		sem  = make(chan struct{}, s.opts.Workers)
	)

	for _, a := range agents {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, comp := range a.Components {
			for _, tgt := range comp.Targets {
				tgt := tgt
				wg.Add(1)
				sem <- struct{}{}
				go func() {
					defer wg.Done()
					defer func() { <-sem }()
					cands, serr := s.scanTarget(ctx, a, comp, tgt)
					mu.Lock()
					out = append(out, cands...)
					if serr != nil {
						errs = append(errs, serr...)
					}
					mu.Unlock()
				}()
			}
		}
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &Result{Candidates: out, Agents: agents, Errors: errs}, nil
}

// scanTarget 将一个 Target 相对于其 agent home 进行解析，产出零个或多个候选。
// 一个 target 可能产出多个候选（例如对一个含多个顶层子项的目录采用 "contents"
// 目标，每个子项各自按其年龄判定）。
func (s *Scanner) scanTarget(ctx context.Context, a *registry.Agent, comp domain.AgentComponent, tgt domain.Target) ([]domain.Candidate, []ScanError) {
	if a.AbsHome == "" {
		return nil, nil
	}
	root := s.opts.Env.ResolveUnder(a.AbsHome, tgt.RelPath)

	// TargetGlob 的 RelPath 是一个 glob 模式（含 * 等元字符），对它做 os.Stat
	// 必然失败——因此必须在 stat 之前分流。匹配本身在 scanGlob 里完成。
	if tgt.Kind == domain.TargetGlob {
		return s.scanGlob(ctx, a, comp, tgt, root, "")
	}

	fi, err := os.Stat(root)
	if err != nil {
		// 路径不存在不算错误——该 agent 只是没有这份数据而已。
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []ScanError{{Path: root, Err: err}}
	}

	// 先判定根路径本身（受保护名称、扩展名、操作系统受保护目录树、用户排除项）。
	verdict, reason := s.guard.Judge(root, fi.ModTime(), sizeOf(fi))
	if verdict == safety.VerdictDenied {
		return []domain.Candidate{s.candidate(a, comp, tgt, root, fi, true, reason)}, nil
	}

	switch tgt.Kind {
	case domain.TargetFile:
		return []domain.Candidate{s.candidate(a, comp, tgt, root, fi, false, reason)}, nil

	case domain.TargetDirectory:
		// 计算整个子树的大小（链接会在 sizeTree 内部被跳过）。
		size, files, sharedSize, serr := s.sizeTree(root)
		fi = statWithSize(fi, size)
		c := s.candidate(a, comp, tgt, root, fi, false, reason)
		c.Files = files
		c.SharedSize = sharedSize
		return []domain.Candidate{c}, serr

	case domain.TargetContents:
		return s.scanContents(ctx, a, comp, tgt, root, reason)

	case domain.TargetGlob:
		return s.scanGlob(ctx, a, comp, tgt, root, reason)

	case domain.TargetStaleVersions:
		return s.scanStaleVersions(ctx, a, comp, tgt, root, reason)

	default:
		// 未知 Kind：保守地把根路径作为单个候选抛出，以免任何内容被悄悄丢弃。
		return []domain.Candidate{s.candidate(a, comp, tgt, root, fi, false, reason)}, nil
	}
}

// scanGlob 把 RelPath 当作相对于 agent home 的 glob 模式，对每个匹配项各发一个
// 叶子候选（与 scanContents 相同的"逐个子项"形状），从而复用整条 plan→clean 链。
//
// 安全：走 filepath.Glob（只做词法匹配，不跟随链接穿越），且每个匹配项随后仍要
// 过 finalize 里的 guard.Judge + sizeTree（绝不跟随链接），因此 glob 不会成为越狱
// 通道。模式不匹配任何路径不算错误——该 agent 只是没有这份数据而已。
func (s *Scanner) scanGlob(ctx context.Context, a *registry.Agent, comp domain.AgentComponent, tgt domain.Target, pattern, rootReason string) ([]domain.Candidate, []ScanError) {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		// 语法错误的模式：报为扫描错误，而不是悄悄吞掉。
		return nil, []ScanError{{Path: pattern, Err: fmt.Errorf("scan glob %q: %w", pattern, err)}}
	}

	var (
		out  []domain.Candidate
		errs []ScanError
	)
	for _, m := range matches {
		if err := ctx.Err(); err != nil {
			return out, errs
		}
		// 用 Lstat：链接匹配项只算链接本身的大小（绝不算目标），与全仓不变量一致。
		fi, err := os.Lstat(m)
		if err != nil {
			// 竞态：glob 列出后到 Lstat 之间被删除。跳过即可。
			if os.IsNotExist(err) {
				continue
			}
			errs = append(errs, ScanError{Path: m, Err: err})
			continue
		}
		var (
			size       int64
			files      int
			sharedSize int64
			serr       []ScanError
		)
		if fi.IsDir() && fi.Mode()&fs.ModeSymlink == 0 {
			size, files, sharedSize, serr = s.sizeTree(m)
		} else {
			size = sizeOf(fi)
			files = 1
		}
		errs = append(errs, serr...)

		// 用有效 mtime（entryAge，遵守 AgeBy）驱动 finalize 的 recency 判定与
		// 年龄桶。直接用目录自身的 mtime 是错的：往目录里写文件会把它刷成"现在"，
		// 于是 24h recency 守卫会拦掉所有目录候选。链接/文件条目 entryAge 退化为
		// 自身 mtime，行为不变。
		eff := s.entryAge(m, fi, tgt.AgeBy)
		c := domain.Candidate{
			Key:             domain.TargetKey{AgentID: a.ID, ComponentID: comp.ID, TargetID: tgt.ID},
			AgentName:       a.Name,
			AgentColor:      a.Color,
			Kind:            comp.Kind,
			ComponentID:     comp.ID,
			TargetID:        tgt.ID,
			ResolvedPath:    m,
			DisplayPath:     displayPath(s.opts.Env, m),
			Risk:            tgt.Risk,
			Size:            size,
			Files:           files,
			SharedSize:      sharedSize,
			ModTime:         eff,
			Description:     tgt.Description,
			OfficialCommand: tgt.OfficialCommand,
		}
		s.finalize(&c, tgt, eff, rootReason)
		s.applyAgeGate(&c, tgt, eff)
		out = append(out, c)
	}
	return out, errs
}

// scanStaleVersions 把 root 下形如 "<name>-<version>" 的条目按 name 分组，只保留
// 每组最新的一个，其余各发一个叶子候选（对标 390 的 old_versions 模式与 cx-clear
// 的 STALE_VERSIONS 匹配）。用于 Electron 更新器残留、旧运行时等。
//
// 安全：只对 root 的直接子项分组，不递归、不跟随链接（链接子项只算自身大小）；
// 每个候选仍要过 finalize 的 guard.Judge。无法解析出版本号的条目一律当作"唯一
// 版本"保留，绝不误删。
func (s *Scanner) scanStaleVersions(ctx context.Context, a *registry.Agent, comp domain.AgentComponent, tgt domain.Target, root, rootReason string) ([]domain.Candidate, []ScanError) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, []ScanError{{Path: root, Err: err}}
	}

	type versioned struct {
		full    string // 完整条目名（含版本），emit 用它拼路径
		base    string // 去掉版本号的名字，用于分组
		version string
		mod     time.Time
	}
	var items []versioned
	for _, e := range entries {
		name := e.Name()
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if base, ver, ok := splitNameVersion(name); ok {
			items = append(items, versioned{full: name, base: base, version: ver, mod: fi.ModTime()})
		}
		// 无法解析版本号的条目：视为唯一版本，绝不当候选（保留）。
	}

	// 按 name 分组，每组保留 mod 最新的一个。
	type group struct {
		keep    versioned
		stale   []versioned
		hasKeep bool
	}
	groups := map[string]*group{}
	var order []string
	for _, it := range items {
		g, ok := groups[it.base]
		if !ok {
			g = &group{}
			groups[it.base] = g
			order = append(order, it.base)
		}
		switch {
		case !g.hasKeep || it.mod.After(g.keep.mod):
			if g.hasKeep {
				g.stale = append(g.stale, g.keep)
			}
			g.keep = it
			g.hasKeep = true
		default:
			g.stale = append(g.stale, it)
		}
	}

	var (
		out  []domain.Candidate
		errs []ScanError
	)
	emit := func(name string) {
		if err := ctx.Err(); err != nil {
			return
		}
		child := filepath.Join(root, name)
		// Lstat：绝不跟随链接。
		fi, err := os.Lstat(child)
		if err != nil {
			if !os.IsNotExist(err) {
				errs = append(errs, ScanError{Path: child, Err: err})
			}
			return
		}
		var (
			size       int64
			files      int
			sharedSize int64
			serr       []ScanError
		)
		if fi.IsDir() && fi.Mode()&fs.ModeSymlink == 0 {
			size, files, sharedSize, serr = s.sizeTree(child)
		} else {
			size = sizeOf(fi)
			files = 1
		}
		errs = append(errs, serr...)

		// 与 glob 同理：用有效 mtime（AgeBy）驱动 recency 判定与年龄桶，再应用
		// 目标级 Age 门控。目录自身的 mtime 会被最近写入刷新，不能反映真实新鲜度。
		eff := s.entryAge(child, fi, tgt.AgeBy)
		c := domain.Candidate{
			Key:             domain.TargetKey{AgentID: a.ID, ComponentID: comp.ID, TargetID: tgt.ID},
			AgentName:       a.Name,
			AgentColor:      a.Color,
			Kind:            comp.Kind,
			ComponentID:     comp.ID,
			TargetID:        tgt.ID,
			ResolvedPath:    child,
			DisplayPath:     displayPath(s.opts.Env, child),
			Risk:            tgt.Risk,
			Size:            size,
			Files:           files,
			SharedSize:      sharedSize,
			ModTime:         eff,
			Description:     tgt.Description,
			OfficialCommand: tgt.OfficialCommand,
		}
		s.finalize(&c, tgt, eff, rootReason)
		s.applyAgeGate(&c, tgt, eff)
		out = append(out, c)
	}

	for _, n := range order {
		for _, st := range groups[n].stale {
			emit(st.full)
		}
	}
	return out, errs
}

// versionRe 匹配结尾的版本号段，如 "app-1.2.3" → base="app", version="1.2.3"。
// 它要求 "-" 后紧跟至少一个数字，避免把 "my-tool-beta" 这类非版本名误拆。
var versionRe = regexp.MustCompile(`^(.+)-([0-9][0-9A-Za-z.\-_]*)$`)

// splitNameVersion 从形如 "<name>-<version>" 的条目名解析出 (name, version)。
// ok=false 表示无法可靠解析（例如纯名字、或 "-" 后无数字），调用方应将其视为
// "唯一版本" 保留，绝不误删。
func splitNameVersion(name string) (base, version string, ok bool) {
	m := versionRe.FindStringSubmatch(name)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// entryAge 计算"这个条目多老了"所依据的 mtime，遵守 Target.AgeBy 语义：
//
//   - "" / "file"：用条目自身的 mtime（Lstat，绝不跟随链接）。
//   - "entry"：用条目**内容**中最新的 mtime。这对目录至关重要——往目录里写文件
//     会把目录自身的 mtime 刷新为"现在"，但目录真正的"新鲜度"取决于它最近被
//     使用的时间。这正是 domain 里 AgeBy 字段注释定义、却长期未被消费的语义。
//     无内容时兜底用目录自身的 mtime。
//
// 它从不跟随 symlink：对链接条目只用 Lstat 的时间。
func (s *Scanner) entryAge(path string, fi os.FileInfo, ageBy string) time.Time {
	mt := fi.ModTime()
	if ageBy != "entry" || !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
		return mt
	}
	// 目录：只取其内容中最新的 mtime（不含目录自身的 mtime——它会被最近写入
	// 刷新为"现在"，不能反映真实使用时间）。无内容时兜底用目录自身。
	// 注意 newest 初值必须是零值：不能用 mt 兜底，否则"目录刚被写入 + 内容很旧"
	// 会被算成"目录很新"，正是这里要消除的误判。
	var (
		newest time.Time
		found  bool
	)
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // 读取错误不致命；跳过该条目继续
		}
		if p == path {
			return nil // 跳过目录自身（它的 mtime 会被最近写入刷新）
		}
		if d.Type()&fs.ModeSymlink != 0 {
			// 链接：用链接自身的时间，绝不跟随。
			if lfi, lerr := os.Lstat(p); lerr == nil {
				found = true
				if lfi.ModTime().After(newest) {
					newest = lfi.ModTime()
				}
			}
			return nil
		}
		if dfi, ierr := d.Info(); ierr == nil {
			found = true
			if dfi.ModTime().After(newest) {
				newest = dfi.ModTime()
			}
		}
		return nil
	})
	if !found || newest.IsZero() {
		return mt
	}
	return newest
}

// scanContents 对 root 的每个顶层子项各抛出一个候选，每个都独立计算大小并按年龄
// 判定。这正是"按项目清理 N 天前的会话"所依赖的能力。
func (s *Scanner) scanContents(ctx context.Context, a *registry.Agent, comp domain.AgentComponent, tgt domain.Target, root, rootReason string) ([]domain.Candidate, []ScanError) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, []ScanError{{Path: root, Err: err}}
	}

	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		sem  = make(chan struct{}, s.opts.Workers)
		out  []domain.Candidate
		errs []ScanError
	)

	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return out, errs
		}
		child := filepath.Join(root, e.Name())
		wg.Add(1)
		sem <- struct{}{}
		go func(name string, entryType fs.FileMode) {
			defer wg.Done()
			defer func() { <-sem }()

			var (
				size       int64
				files      int
				sharedSize int64
				mtime      time.Time
				serr       []ScanError
			)
			switch {
			case entryType&fs.ModeSymlink != 0:
				// 一个链接子项：只计算链接本身的大小，绝不算它的目标。这与
				// sizeTree 强制执行的是同一条不变量；scanContents 也必须遵守。
				// os.Stat 会跟随链接并报告目标的（可能非常巨大的）大小——
				// 这是测试曾经捕获的一个真实缺陷。
				if fi, err := os.Lstat(child); err == nil {
					size = sizeOf(fi)
					mtime = fi.ModTime()
				} else {
					serr = []ScanError{{Path: child, Err: err}}
				}
			case entryType.IsDir():
				size, files, sharedSize, serr = s.sizeTree(child)
			default:
				if fi, err := os.Stat(child); err == nil {
					size = sizeOf(fi)
					mtime = fi.ModTime()
				} else {
					serr = []ScanError{{Path: child, Err: err}}
				}
			}

			c := domain.Candidate{
				Key:             domain.TargetKey{AgentID: a.ID, ComponentID: comp.ID, TargetID: tgt.ID},
				AgentName:       a.Name,
				AgentColor:      a.Color,
				Kind:            comp.Kind,
				ComponentID:     comp.ID,
				TargetID:        tgt.ID,
				ResolvedPath:    child,
				DisplayPath:     displayPath(s.opts.Env, child),
				Risk:            tgt.Risk,
				Size:            size,
				Files:           files,
				SharedSize:      sharedSize,
				ModTime:         mtime,
				Description:     tgt.Description,
				OfficialCommand: tgt.OfficialCommand,
			}
			s.finalize(&c, tgt, mtime, rootReason)

			mu.Lock()
			out = append(out, c)
			errs = append(errs, serr...)
			mu.Unlock()
		}(e.Name(), e.Type())
	}
	wg.Wait()
	return out, errs
}

// finalize 应用安全判定结果并设置派生字段：年龄区间、默认选中状态、以及锁定状态。
func (s *Scanner) finalize(c *domain.Candidate, tgt domain.Target, mtime time.Time, reason string) {
	if !mtime.IsZero() {
		c.ModTime = mtime
	}
	c.AgeBucket = domain.BucketFor(s.opts.Now.Sub(c.ModTime))
	c.RunSafe = tgt.RunSafe

	// 结构性锁定：风险级别本身就禁止选中。
	if !c.Risk.Selectable() {
		c.Locked = true
		c.LockReason = reason
		c.Selected = false
		return
	}

	// 路径级安全判定。
	verdict, vreason := s.guard.Judge(c.ResolvedPath, c.ModTime, c.Size)
	switch verdict {
	case safety.VerdictDenied:
		c.Locked = true
		c.LockReason = vreason
		c.Selected = false
		return
	case safety.VerdictNeedsReview:
		c.LockReason = vreason
		c.Selected = false // never pre-select recent work
		return
	}

	// 普通默认选中状态。
	c.Selected = c.Risk.DefaultSelected()
	if reason != "" {
		c.LockReason = reason
	}
}

// applyAgeGate 在 finalize 之后应用 target 声明的最小年龄门控（Target.Age > 0）。
// 它用 entryAge（遵守 Target.AgeBy 语义）计算候选项的有效年龄，而非目录自身的
// mtime——往目录里写文件会把目录 mtime 刷新为"现在"，但目录真正的"新鲜度"取决于
// 它最近被使用的时间。Age == 0 时是 no-op（现有 target 均未设置 Age）。
//
// 它只收紧选择（把 Selected 置 false），绝不放宽：一个被 guard 锁定的候选不会被
// 这里重新打开。
func (s *Scanner) applyAgeGate(c *domain.Candidate, tgt domain.Target, effAge time.Time) {
	if tgt.Age <= 0 || effAge.IsZero() {
		return
	}
	if s.opts.Now.Sub(effAge) >= tgt.Age {
		return
	}
	if c.Selected {
		c.Selected = false
		if c.LockReason == "" {
			c.LockReason = "newer than target minimum age"
		}
	}
}

// candidate 为整目录或文件目标构建单个候选。
func (s *Scanner) candidate(a *registry.Agent, comp domain.AgentComponent, tgt domain.Target, path string, fi os.FileInfo, locked bool, reason string) domain.Candidate {
	c := domain.Candidate{
		Key:             domain.TargetKey{AgentID: a.ID, ComponentID: comp.ID, TargetID: tgt.ID},
		AgentName:       a.Name,
		AgentColor:      a.Color,
		Kind:            comp.Kind,
		ComponentID:     comp.ID,
		TargetID:        tgt.ID,
		ResolvedPath:    path,
		DisplayPath:     displayPath(s.opts.Env, path),
		Risk:            tgt.Risk,
		Size:            sizeOf(fi),
		Files:           1,
		ModTime:         fi.ModTime(),
		Description:     tgt.Description,
		OfficialCommand: tgt.OfficialCommand,
	}
	s.finalize(&c, tgt, fi.ModTime(), reason)
	if locked {
		c.Locked = true
		if c.LockReason == "" {
			c.LockReason = reason
		}
		c.Selected = false
	}
	return c
}

// sizeTree 返回一棵目录树的大小度量。绝不跟随 symlink。各条目的读取错误会被
// 收集，不会导致致命错误。
//
// 语义（诚实反映可回收量）：
//
//	size        = 逐文件累加（与历史行为一致；用户看到的"显示体积"）
//	sharedSize  = 其中因硬链接被树内其他路径重复引用而**虚增**的部分
//	可回收量     = size - sharedSize（删除该候选项后磁盘上真正释放的字节）
//
// 典型场景是 Hugging Face hub：一个 blob 被硬链接进 blobs/ 和多个
// snapshots/<rev>/。朴素地逐文件累加会把同一 inode 算多次（例如 5 处引用 →
// 5×2048），但磁盘上只存一份，删除后也只释放 2048 —— 于是 sharedSize 记下
// 4×2048 的虚增，size - sharedSize 恰好是真实可回收量。
//
// 在没有稳定 inode 的平台（Windows）上 hardlinkKey 返回 ok=false，去重被跳过：
// sharedSize 恒为 0，size 保持逐文件累加（此时没有硬链修正，是诚实的上界）。
func (s *Scanner) sizeTree(root string) (size int64, files int, sharedSize int64, errs []ScanError) {
	// seen 记录本棵树内已出现过一次以上的 (dev, inode)，用于识别重复引用。
	seen := map[[2]uint64]bool{}

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			errs = append(errs, ScanError{Path: p, Err: err})
			return nil // keep walking siblings
		}
		// 绝不跟随链接。链接自身的大小计入总量，目标的大小不计入。链接不参与
		// 硬链接去重（sizeOf(链接) 是链接条目自身的大小，不是目标的大小）。
		if d.Type()&fs.ModeSymlink != 0 {
			if fi, serr := os.Lstat(p); serr == nil {
				size += sizeOf(fi)
				files++
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		fi, serr := d.Info()
		if serr != nil {
			errs = append(errs, ScanError{Path: p, Err: serr})
			return nil
		}
		files++
		sz := sizeOf(fi)
		// 硬链接重复引用：第 2..N 次出现同一 inode 时，这一份并不在磁盘上新增
		// 占用 —— 它只是对同一物理文件的又一次路径引用，删除后也不会多释放。
		// 所以它计入 sharedSize（虚增部分），而非 size 的"真实磁盘占用"。
		// size 仍逐文件累加，因此可回收量 = size - sharedSize 是诚实的。
		// size 始终逐文件累加（显示体积）。
		size += sz
		if dev, ino, ok := hardlinkKey(fi); ok {
			key := [2]uint64{dev, ino}
			if seen[key] {
				// 重复引用：计入虚增部分，供"可回收量 = size - sharedSize"。
				sharedSize += sz
				return nil
			}
			seen[key] = true
		}
		return nil
	})
	if err != nil {
		errs = append(errs, ScanError{Path: root, Err: err})
	}
	return size, files, sharedSize, errs
}

func sizeOf(fi os.FileInfo) int64 {
	if fi == nil {
		return 0
	}
	if !fi.IsDir() {
		return fi.Size()
	}
	return 0
}

// statWithSize 返回一个覆盖了 Size 字段的 FileInfo——当我们已经计算出一个
// 目录的递归大小并希望它反映在 SizeOf 中时使用。
type sizedInfo struct {
	os.FileInfo
	size int64
}

func (s sizedInfo) Size() int64 { return s.size }

func statWithSize(fi os.FileInfo, size int64) os.FileInfo { return sizedInfo{FileInfo: fi, size: size} }

// displayPath 将绝对路径还原为相对于 "~" 的形式，供 UI 显示。
func displayPath(env paths.Env, abs string) string {
	if env.Home == "" {
		return abs
	}
	rel, err := filepath.Rel(env.Home, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return abs
	}
	return "~/" + filepath.ToSlash(rel)
}
