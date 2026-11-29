package plugin

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/netfetch"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// 安装器：它把一个插件 PACKAGE 从某个 spec（本地目录、https tarball 或市场
// 条目）移动到 PluginDir(env)，记录到 store 中，并在卸载时再将其删除。
//
// 两条不变量约束着这里的每条路径：
//
//  1. 只有当工件的 sha512 与源所固定的值匹配时才会安装（本地目录因为位于本机
//     上而被信任；市场或 https 工件在其条目中携带哈希值）。完整性 != 信任：
//     哈希守护的是传输过程，而来源的审核守护的是字节内容本身。
//  2. 卸载只会删除 PluginDir(env)/<id> —— 即插件 CODE，绝不会是扫描路径或用户
//     缓存路径。它不是一次 clean 操作，也绝不触及 domain.Agent 目标。这样能让
//     “删除必须经过 policy→clean”这条不变量保持诚实，而不是悄悄开一个例外。

// CLI 将这些错误映射为各自独立的提示信息。
var (
	ErrIntegrity = errors.New("downloaded artifact does not match its pinned sha512")
	// ErrNotInPluginDir 为调用方重新导出（见 store.go）。
)

// InstallSource 是 spec 可识别的前缀。
const (
	SpecPrefixLocal  = "local:"
	SpecPrefixMarket = "market:"
)

// Installer 把插件包移入/移出 PluginDir(env)，并维护 store。
type Installer struct {
	Env   paths.Env
	Store *Store
	HTTP  *netfetch.Client
	// Now 可注入以便测试使用（用于 installedAt 时间戳）。
	Now func() time.Time
}

func (in *Installer) now() time.Time {
	if in.Now != nil {
		return in.Now()
	}
	return time.Now()
}

// ensurePluginDir 在缺失时创建 PluginDir(env)。每条安装路径都需要它
// （临时解压目录和最终的 <id>/ 都位于其下）。
func (in *Installer) ensurePluginDir() error {
	if err := os.MkdirAll(PluginDir(in.Env), 0o755); err != nil {
		return fmt.Errorf("create plugin dir: %w", err)
	}
	return nil
}

// Install 根据 spec 添加一个插件并记录它。spec 的形式：
//
//	local:<abs-or-rel-path>      安装一个已存在的包目录（不联网）
//	market:<id>（或裸 id）       解析一个市场条目并抓取其固定的工件
//	https://…/x.tar.gz           抓取一个 tarball，其 sha512 必须由 --sha512 固定
func (in *Installer) Install(ctx context.Context, spec, sha512Hex string) (Entry, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return Entry{}, fmt.Errorf("no plugin given")
	}
	switch {
	case strings.HasPrefix(spec, SpecPrefixLocal):
		return in.installLocal(strings.TrimPrefix(spec, SpecPrefixLocal))
	case strings.HasPrefix(spec, SpecPrefixMarket):
		return in.installMarket(ctx, strings.TrimPrefix(spec, SpecPrefixMarket))
	case strings.HasPrefix(spec, "https://"), strings.HasPrefix(spec, "http://"):
		// 接受 http:// 仅仅是为了让本地测试环境（httptest）和开发用市场能够工作；
		// 它仍然是一次联网抓取，且仍然要求一个固定的 sha512。在这里，向不受信任
		// 的主机发起的明文 http 并不比 https 更难校验，因为真正建立完整性的是
		// sha512 本身。
		if sha512Hex == "" {
			return Entry{}, fmt.Errorf("installing %q requires a pinned sha512 (pass --sha512)", spec)
		}
		return in.installTarball(ctx, spec, sha512Hex, spec)
	default:
		// 裸单词被视为一个市场 id。
		if !idRe.MatchString(spec) {
			return Entry{}, fmt.Errorf("%q is not a plugin spec (want local:<path>, market:<id>, or an http(s):// tarball)", spec)
		}
		return in.installMarket(ctx, spec)
	}
}

// installLocal 从磁盘上的一个目录安装（或重新安装）一个包，不联网。
// 这是 FAKE_ROOT 端到端测试和仓库内 demo 所使用的路径。
func (in *Installer) installLocal(src string) (Entry, error) {
	if err := in.ensurePluginDir(); err != nil {
		return Entry{}, err
	}
	abs, err := filepath.Abs(src)
	if err != nil {
		return Entry{}, fmt.Errorf("resolve %q: %w", src, err)
	}
	fi, err := os.Lstat(abs)
	if err != nil {
		return Entry{}, fmt.Errorf("stat %q: %w", src, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return Entry{}, fmt.Errorf("%q is not a directory", src)
	}
	pkg, err := LoadPackage(abs)
	if err != nil {
		return Entry{}, err
	}
	// 把副本重新根植到 PluginDir，使所有已安装插件都集中在一处
	// （也让本地开发插件不会被原地引用，否则用户可能在其后被扫描使用期间
	// 编辑或删除它）。
	dst := filepath.Join(PluginDir(in.Env), pkg.Manifest.ID)
	if err := in.replaceDir(dst, abs); err != nil {
		return Entry{}, err
	}
	sha, err := hashTree(dst)
	if err != nil {
		return Entry{}, err
	}
	return in.record(pkg, "local:"+abs, dst, sha)
}

// installMarket 解析一个市场条目并抓取其固定的工件。
func (in *Installer) installMarket(ctx context.Context, id string) (Entry, error) {
	idx := LoadBuiltinMarket()
	listing, ok := idx.Get(id)
	if !ok {
		return Entry{}, fmt.Errorf("no market plugin %q", id)
	}
	dl, ok := listing.DownloadFor(envOS(in.Env), envArch(in.Env))
	if !ok {
		return Entry{}, fmt.Errorf("market plugin %q has no download for this platform", id)
	}
	if dl.Sha512 == "" {
		return Entry{}, fmt.Errorf("market plugin %q has no pinned sha512; refusing to install", id)
	}
	return in.installTarball(ctx, dl.URL, dl.Sha512, "market:"+id)
}

// installTarball 抓取一个 .tar.gz，将其 sha512 与 wantHex 校验，然后
// 解包到 PluginDir/<id>。
func (in *Installer) installTarball(ctx context.Context, url, wantHex, spec string) (Entry, error) {
	if in.HTTP == nil {
		in.HTTP = netfetch.New()
	}
	if err := in.ensurePluginDir(); err != nil {
		return Entry{}, err
	}
	b, err := in.HTTP.Get(ctx, url)
	if err != nil {
		return Entry{}, err
	}
	if !verifySha512(b, wantHex) {
		return Entry{}, fmt.Errorf("%w (%s)", ErrIntegrity, url)
	}
	// 先解包到临时目录，以便查看包的 id。
	tmp, err := os.MkdirTemp(PluginDir(in.Env), ".fetch-")
	if err != nil {
		return Entry{}, fmt.Errorf("temp dir: %w", err)
	}
	os.RemoveAll(tmp) // 我们只想要这个路径名，解压时会自行创建
	if err := untarInto(tmp, b); err != nil {
		os.RemoveAll(tmp)
		return Entry{}, err
	}
	root, err := packageRoot(tmp)
	if err != nil {
		os.RemoveAll(tmp)
		return Entry{}, err
	}
	pkg, err := LoadPackage(root)
	if err != nil {
		os.RemoveAll(tmp)
		return Entry{}, err
	}
	dst := filepath.Join(PluginDir(in.Env), pkg.Manifest.ID)
	// 把已校验的临时目录树重命名到位，替换掉之前的任何安装。
	if err := os.RemoveAll(dst); err != nil {
		os.RemoveAll(tmp)
		return Entry{}, err
	}
	if err := os.Rename(root, dst); err != nil {
		os.RemoveAll(tmp)
		return Entry{}, err
	}
	os.RemoveAll(tmp)
	sum := sumSha512(b)
	return in.record(pkg, spec, dst, hex.EncodeToString(sum[:]))
}

// record 再次校验已安装的目录树，并写入 store 条目。
func (in *Installer) record(pkg *Package, spec, dir, sha string) (Entry, error) {
	// 重新校验真正会运行的那份副本，而不仅仅是源字节。
	if _, err := LoadPackage(dir); err != nil {
		os.RemoveAll(dir)
		return Entry{}, fmt.Errorf("installed package failed validation: %w", err)
	}
	e := Entry{
		ID:           pkg.Manifest.ID,
		Name:         pkg.Manifest.Name,
		Version:      pkg.Manifest.Version,
		Kind:         pkg.Manifest.Kind,
		Spec:         spec,
		Enabled:      true,
		InstallPath:  dir,
		Sha512:       sha,
		Capabilities: pkg.Manifest.Capabilities,
		InstalledAt:  in.now(),
	}
	if pkg.Manifest.Kind == KindNative {
		rel, _, err := pkg.NativeEntry(envOS(in.Env), envArch(in.Env))
		if err != nil {
			os.RemoveAll(dir)
			return Entry{}, err
		}
		e.Entry = rel
		if err := os.Chmod(filepath.Join(dir, rel), 0o755); err != nil && !os.IsNotExist(err) {
			// 在忽略 chmod 的主机（Windows）上，chmod 尽力而为即可。
			_ = err
		}
	}
	if err := in.Store.Add(e); err != nil {
		return Entry{}, err
	}
	return e, nil
}

// Uninstall 删除一个插件的包目录及其 store 条目。它只删除
// PluginDir(env)/<id>：如果 store 中记录的路径已漂移到插件目录之外
// （记录被破坏或被手工编辑过），它会拒绝而不是删除，从而使卸载器
// 永远无法被指向真实的用户数据。
func (in *Installer) Uninstall(id string) error {
	e, ok := in.Store.Get(id)
	if !ok {
		return fmt.Errorf("no installed plugin %q", id)
	}
	base := filepath.Clean(PluginDir(in.Env))
	target := filepath.Clean(e.InstallPath)
	if target != filepath.Join(base, id) {
		return fmt.Errorf("refusing to uninstall %q: install path %q is not under %s", id, e.InstallPath, base)
	}
	if _, _, err := in.Store.Remove(id); err != nil {
		return err
	}
	if err := os.RemoveAll(target); err != nil {
		return fmt.Errorf("remove %s: %w", target, err)
	}
	return nil
}

// UpdateInfo 描述一个在市场上有更新版本可用的插件。
type UpdateInfo struct {
	ID        string `json:"id"`
	Current   string `json:"current"`
	Available string `json:"available"`
}

// PendingUpdates 将已安装插件的版本与市场进行比较。它会联网抓取市场
// （这就是显式的 `update --check` 路径），并回退到内置/缓存的副本。
// 没有市场条目的插件不会被报告 —— 它很可能是从本地目录或 https URL
// 安装的，需要带外更新。
func (in *Installer) PendingUpdates(ctx context.Context, id string) ([]UpdateInfo, error) {
	if in.HTTP == nil {
		in.HTTP = netfetch.New()
	}
	idx, _ := FetchMarket(ctx, in.Env, in.HTTP)
	var out []UpdateInfo
	for _, e := range in.Store.List() {
		if id != "" && e.ID != id {
			continue
		}
		l, ok := idx.Get(e.ID)
		if !ok {
			continue
		}
		if versionLess(e.Version, l.Version) {
			out = append(out, UpdateInfo{ID: e.ID, Current: e.Version, Available: l.Version})
		}
	}
	return out, nil
}

// UpdateAll 更新一个插件（id != ""）或所有有待处理市场更新的已安装插件
// （id == ""）。它返回被更新的 id。只有市场条目携带固定 sha512 的插件
// 才能在这里被更新。
func (in *Installer) UpdateAll(ctx context.Context, id string) ([]string, error) {
	pending, err := in.PendingUpdates(ctx, id)
	if err != nil {
		return nil, err
	}
	var updated []string
	for _, u := range pending {
		if _, err := in.installMarket(ctx, u.ID); err != nil {
			return updated, fmt.Errorf("update %s: %w", u.ID, err)
		}
		updated = append(updated, u.ID)
	}
	return updated, nil
}

// versionLess 按段逐段以数值方式比较两个点分版本字符串
// （"0.2.10" > "0.2.9"）。它刻意保持简单 —— 不处理预发布版本或元数据 ——
// 因为插件版本只是一个简短的点分数字。
func versionLess(a, b string) bool {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var an, bn int
		if i < len(as) {
			fmt.Sscanf(as[i], "%d", &an)
		}
		if i < len(bs) {
			fmt.Sscanf(bs[i], "%d", &bn)
		}
		if an != bn {
			return an < bn
		}
	}
	return false
}

// replaceDir 将 src 复制到 dst，替换掉之前的任何 dst。它通过临时目录 +
// 重命名来完成，从而使复制失败时绝不会留下一个安装了一半的插件。
func (in *Installer) replaceDir(dst, src string) error {
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(PluginDir(in.Env), ".install-")
	if err != nil {
		return err
	}
	tmpDst := filepath.Join(tmp, filepath.Base(dst))
	if err := copyTree(tmpDst, src); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	if err := os.Rename(tmpDst, dst); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	os.RemoveAll(tmp)
	return nil
}

// --- 辅助函数 ---

func envOS(env paths.Env) string { return env.OS }
func envArch(_ paths.Env) string { return archValue() }

// archValue 返回构建时的 GOARCH。把它包在函数背后，是为了让测试可以
// 针对单一的间接层进行推理。
func archValue() string { return runtime.GOARCH }

// packageRoot 返回已解压 tarball 临时目录内唯一的那一个顶层目录，以便我们
// 能把它重命名到位。如果 tarball 解压出多个顶层目录，则拒绝。
func packageRoot(tmp string) (string, error) {
	entries, err := os.ReadDir(tmp)
	if err != nil {
		return "", err
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, filepath.Join(tmp, e.Name()))
		}
	}
	if len(dirs) != 1 {
		return "", fmt.Errorf("package tarball must contain a single top-level directory (found %d)", len(dirs))
	}
	return dirs[0], nil
}

// verifySha512 以恒定时间判断 b 的 sha512 是否与 wantHex（十六进制、大小写
// 不敏感）匹配。
func verifySha512(b []byte, wantHex string) bool {
	sum := sumSha512(b)
	got := hex.EncodeToString(sum[:])
	want := strings.ToLower(strings.TrimSpace(wantHex))
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func sumSha512(b []byte) [sha512.Size]byte { return sha512.Sum512(b) }

// hashTree 按排序顺序遍历一个目录树，对其中的文件名和内容计算 sha512 并返回
// 十六进制结果，用作已安装包的稳定标识。
func hashTree(dir string) (string, error) {
	h := sha512.New()
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		io.WriteString(h, rel)
		io.WriteString(h, "\x00")
		if d.IsDir() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%d\x00", fi.Size())
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(h, f)
		return err
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// untarInto 将一个 .tar.gz 解包到 dir，并做了加固：拒绝绝对路径成员名、任何
// ".." 元素、symlink/硬链接/设备文件，以及任何解析后路径逃逸出 dir 的成员。
// 单文件大小和总大小都有上限。
func untarInto(dir string, b []byte) error {
	gz, err := gzip.NewReader(strings.NewReader(string(b)))
	if err != nil {
		return fmt.Errorf("open tarball: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	const maxFile int64 = 64 << 20
	var total int64
	const maxTotal int64 = 256 << 20
	cleanDir := filepath.Clean(dir)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tarball: %w", err)
		}
		name := hdr.Name
		if filepath.IsAbs(name) || strings.HasPrefix(filepath.ToSlash(name), "/") {
			return fmt.Errorf("tarball member %q has an absolute path", name)
		}
		if strings.Contains(filepath.ToSlash(name), "..") {
			return fmt.Errorf("tarball member %q escapes the package", name)
		}
		switch hdr.Typeflag {
		case tar.TypeReg, tar.TypeDir:
		default:
			// 拒绝 symlink（TypeSymlink）、硬链接（TypeLink）、设备文件等：
			// 它们可能把读写重定向到包之外。
			return fmt.Errorf("tarball member %q is not a regular file or directory (type %d)", name, hdr.Typeflag)
		}
		target := filepath.Clean(filepath.Join(cleanDir, name))
		if target != cleanDir && !strings.HasPrefix(target, cleanDir+string(filepath.Separator)) {
			return fmt.Errorf("tarball member %q escapes the package", name)
		}
		total += hdr.Size
		if total > maxTotal {
			return fmt.Errorf("tarball exceeds %d bytes", maxTotal)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if hdr.Size > maxFile {
				return fmt.Errorf("tarball member %q exceeds %d bytes", name, maxFile)
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			n, err := io.Copy(f, tr)
			cerr := f.Close()
			if err == nil {
				err = cerr
			}
			if err != nil {
				return fmt.Errorf("write %q: %w", name, err)
			}
			if n != hdr.Size {
				return fmt.Errorf("tarball member %q: short write", name)
			}
		}
	}
	return nil
}

// copyTree 递归地把 src 复制到 dst，不跟随 symlink（遇到则拒绝，与
// LoadPackage 保持一致）。
func copyTree(dst, src string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink %q in a package is not allowed", p)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("irregular file %q in a package is not allowed", p)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		cerr := out.Close()
		if err == nil {
			err = cerr
		}
		return err
	})
}
