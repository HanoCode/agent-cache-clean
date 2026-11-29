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
	"io/fs"
	"os"
	"path/filepath"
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
		size, files, serr := s.sizeTree(root)
		fi = statWithSize(fi, size)
		c := s.candidate(a, comp, tgt, root, fi, false, reason)
		c.Files = files
		return []domain.Candidate{c}, serr

	case domain.TargetContents:
		return s.scanContents(ctx, a, comp, tgt, root, reason)

	default:
		// TargetGlob / TargetStaleVersions 将在 M2 引入；在 M0 阶段我们把根路径
		// 作为单个候选抛出，以免任何内容被悄悄丢弃。
		return []domain.Candidate{s.candidate(a, comp, tgt, root, fi, false, reason)}, nil
	}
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
				size  int64
				files int
				mtime time.Time
				serr  []ScanError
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
				size, files, serr = s.sizeTree(child)
			default:
				if fi, err := os.Stat(child); err == nil {
					size = sizeOf(fi)
					mtime = fi.ModTime()
				} else {
					serr = []ScanError{{Path: child, Err: err}}
				}
			}

			c := domain.Candidate{
				Key:          domain.TargetKey{AgentID: a.ID, ComponentID: comp.ID, TargetID: tgt.ID},
				AgentName:    a.Name,
				AgentColor:   a.Color,
				Kind:         comp.Kind,
				ComponentID:  comp.ID,
				TargetID:     tgt.ID,
				ResolvedPath: child,
				DisplayPath:  displayPath(s.opts.Env, child),
				Risk:         tgt.Risk,
				Size:         size,
				Files:        files,
				ModTime:      mtime,
				Description:  tgt.Description,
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

// candidate 为整目录或文件目标构建单个候选。
func (s *Scanner) candidate(a *registry.Agent, comp domain.AgentComponent, tgt domain.Target, path string, fi os.FileInfo, locked bool, reason string) domain.Candidate {
	c := domain.Candidate{
		Key:          domain.TargetKey{AgentID: a.ID, ComponentID: comp.ID, TargetID: tgt.ID},
		AgentName:    a.Name,
		AgentColor:   a.Color,
		Kind:         comp.Kind,
		ComponentID:  comp.ID,
		TargetID:     tgt.ID,
		ResolvedPath: path,
		DisplayPath:  displayPath(s.opts.Env, path),
		Risk:         tgt.Risk,
		Size:         sizeOf(fi),
		Files:        1,
		ModTime:      fi.ModTime(),
		Description:  tgt.Description,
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

// sizeTree 返回一个目录的 (totalBytes, fileCount)，绝不跟随 symlink。
// 各条目的读取错误会被收集，不会导致致命错误。
func (s *Scanner) sizeTree(root string) (int64, int, []ScanError) {
	var (
		size  int64
		files int
		errs  []ScanError
	)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			errs = append(errs, ScanError{Path: p, Err: err})
			return nil // keep walking siblings
		}
		// 绝不跟随链接。链接本身的大小计入总量，目标的大小不计入。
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
		size += sizeOf(fi)
		files++
		return nil
	})
	if err != nil {
		errs = append(errs, ScanError{Path: root, Err: err})
	}
	return size, files, errs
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
