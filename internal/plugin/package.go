package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"
)

// 一个 plugin PACKAGE 是一个目录，根目录恰有一个 plugin.yaml 描述插件是什么、
// 内容位于何处。本文件定义 package manifest 的 schema 以及一个 package 如何被加载和验证。
//
// package 有两种：
//   - kind: declarative —— 它在 sensesearch/v1 schema 内发 agents/*.yaml 文件，
//     不含可执行代码；或
//   - kind: native —— 它额外在 bin/ 下发一个按平台的可执行文件，
//     并讲 stdio JSON-RPC 协议（见 native.go）。
//
// plugin.yaml 是 DATA。一个 package 能带的唯一可执行文件是 native 入口点，
// 它绝不由删除权限运行（见 plugins.md）。

// PackageAPIVersion 是唯一被接受的 plugin.yaml apiVersion。
const PackageAPIVersion = "sensesearch-plugin/v1"

// 原生 capability。每个授予一个狭窄的、构造时只读的权力。
// 没有 capability —— 也没有协议方法 —— 授予删除权限。
const (
	CapAgents = "agents" // 提供来自共享验证器的 agent 定义
	CapDetect = "detect" // 提供额外的只读探测信号
	CapHooks  = "hooks"  // read-only plan/clean notifications (observe/annotate/warn)
	CapUI     = "ui"     // 提供一个 GUI 面板描述符
)

// PackageManifest 是 plugin.yaml 在磁盘上的 schema。
type PackageManifest struct {
	APIVersion string `yaml:"apiVersion" json:"apiVersion"`
	Kind       string `yaml:"kind" json:"kind"`
	ID         string `yaml:"id" json:"id"`
	Name       string `yaml:"name" json:"name"`
	Version    string `yaml:"version" json:"version"`
	Summary    string `yaml:"summary,omitempty" json:"summary,omitempty"`
	Author     string `yaml:"author,omitempty" json:"author,omitempty"`
	License    string `yaml:"license,omitempty" json:"license,omitempty"`
	// Agents 列出这个 plugin 发的声明式文件（相对 package root）。
	// 对 kind: declarative 是必需的。
	Agents []string `yaml:"agents,omitempty" json:"agents,omitempty"`
	// Capabilities 是原生 capability 列表。对 kind: native 是必需的（非空）。
	Capabilities []string `yaml:"capabilities,omitempty" json:"capabilities,omitempty"`
	// Entry 把 "<GOOS>_<GOARCH>" 映射到相对 package root 的原生入口点路径。
	// 对 kind: native 是必需的。
	Entry map[string]string `yaml:"entry,omitempty" json:"entry,omitempty"`
}

// Package 是一个已加载、已验证的 plugin package，以 Dir 为根。
type Package struct {
	Manifest PackageManifest
	// Dir 是 package 的绝对根。
	Dir string
}

// LoadPackage 读取并验证一个 plugin package 目录。它强制 package 格式规则：
// 恰有一个 plugin.yaml、一个等于目录名的有效 id、声明 kind 的正确内容，
// 以及 —— 至关重要的 —— manifest 声明的每一条路径都必须留在 package 内。
// 一条指向自己 package 之外（绝对路径或 ".." 逃逸）的 manifest 会被拒绝，
// 因此绝不可能写一个 plugin，使其在磁盘其他地方造成读写。
//
// 它不验证校验和（那是安装器的职责），也不执行任何东西。
// 它用 Lstat 遍历 package 并拒绝任何 symlink、hardlink 或非常规条目，
// 使 package 无法通过链接把安装器或 host 重定向。
func LoadPackage(dir string) (*Package, error) {
	mb, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	if err != nil {
		return nil, fmt.Errorf("read plugin.yaml: %w", err)
	}
	var m PackageManifest
	if err := yaml.Unmarshal(mb, &m); err != nil {
		return nil, fmt.Errorf("parse plugin.yaml: %w", err)
	}
	if err := validateManifest(&m, dir); err != nil {
		return nil, err
	}
	// 遍历 package 以拒绝 symlink / 不规则文件。这是一条安全边界：
	// 否则 package 内的一个符号链接文件可能使安装器或 host 读到或写到 package 之外。
	if err := walkNoLinks(dir); err != nil {
		return nil, err
	}
	return &Package{Manifest: m, Dir: dir}, nil
}

func validateManifest(m *PackageManifest, dir string) error {
	if m.APIVersion != PackageAPIVersion {
		return fmt.Errorf("unsupported apiVersion %q (want %s)", m.APIVersion, PackageAPIVersion)
	}
	if m.ID == "" {
		return fmt.Errorf("id is required")
	}
	if !idRe.MatchString(m.ID) {
		return fmt.Errorf("id %q invalid (want [a-z0-9][a-z0-9-]*)", m.ID)
	}
	if dir != "" {
		if base := filepath.Base(dir); base != m.ID {
			return fmt.Errorf("id %q must equal the package directory name %q", m.ID, base)
		}
	}
	if m.Name == "" {
		m.Name = m.ID
	}
	switch m.Kind {
	case KindDeclarative:
		if len(m.Agents) == 0 {
			return fmt.Errorf("kind: declarative requires at least one agents/ file")
		}
		if len(m.Capabilities) > 0 {
			return fmt.Errorf("kind: declarative must not declare capabilities")
		}
		for _, a := range m.Agents {
			if err := checkInside(dir, a); err != nil {
				return fmt.Errorf("agents entry: %w", err)
			}
		}
	case KindNative:
		if len(m.Capabilities) == 0 {
			return fmt.Errorf("kind: native requires a non-empty capabilities list")
		}
		for _, c := range m.Capabilities {
			switch c {
			case CapAgents, CapDetect, CapHooks, CapUI:
			default:
				return fmt.Errorf("unknown capability %q", c)
			}
		}
		if len(m.Entry) == 0 {
			return fmt.Errorf("kind: native requires an entry map")
		}
		for platform, p := range m.Entry {
			if err := checkInside(dir, p); err != nil {
				return fmt.Errorf("entry[%s]: %w", platform, err)
			}
		}
	default:
		return fmt.Errorf("unsupported kind %q (want %s or %s)", m.Kind, KindDeclarative, KindNative)
	}
	return nil
}

// checkInside 拒绝绝对路径或通过 ".." 逃出 dir 的 manifest 路径。
// 它是自己的包含性检查（不是 paths.Env.Within），使 LoadPackage 不需要 Env 就能运行；
// 在 Windows 上它折叠大小写，以匹配 paths.Within 的行为。
func checkInside(dir, rel string) error {
	if rel == "" {
		return fmt.Errorf("empty path")
	}
	if filepath.IsAbs(rel) {
		return fmt.Errorf("absolute path %q not allowed (use a path relative to the package)", rel)
	}
	if dir == "" {
		return nil // 调用方在目录已知后再验证包含性
	}
	resolved := filepath.Clean(filepath.Join(dir, rel))
	base := filepath.Clean(dir)
	if runtime.GOOS == "windows" {
		base = strings.ToLower(base)
		resolved = strings.ToLower(resolved)
	}
	if resolved != base && !strings.HasPrefix(resolved, base+string(filepath.Separator)) {
		return fmt.Errorf("path %q escapes the package directory", rel)
	}
	return nil
}

// walkNoLinks 拒绝 dir 内的任何 symlink、hardlink（unix 上 unix 类型的非常规、非目录）
// 或其他 irregular 条目。
func walkNoLinks(dir string) error {
	return filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink %q inside a package is not allowed", p)
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return fmt.Errorf("irregular file %q inside a package is not allowed", p)
		}
		return nil
	})
}

// platformKey 是 plugin.yaml entry 映射里使用的 "<GOOS>_<GOARCH>" 键。
func platformKey(goos, goarch string) string { return goos + "_" + goarch }

// AgentFiles 返回 package 声明的声明式文件的绝对路径，按 manifest 顺序。
// 安装器/host 通过 CompileDeclarativeBytes（共享验证器）逐个编译它们。
// 对原生 plugin 来说，这些就是它在磁盘上发的 agent；它通过协议返回的 agent
// 由 host 单独编译。
func (p *Package) AgentFiles() []string {
	out := make([]string, 0, len(p.Manifest.Agents))
	for _, a := range p.Manifest.Agents {
		out = append(out, filepath.Join(p.Dir, a))
	}
	return out
}

// ValidatePackage 验证一个 plugin package 目录并返回给人看的 Status
// （用于 `plugins validate <dir>`）。它施加与 LoadPackage 相同的规则，
// 并通过共享验证器编译每个 agents/ 文件，使一个安装时会失败的 package 在这里也失败。
func ValidatePackage(dir string) (Status, error) {
	pkg, err := LoadPackage(dir)
	if err != nil {
		return Status{
			Manifest: Manifest{Path: dir, Source: "plugin"},
			State:    "failed",
			Why:      err.Error(),
		}, err
	}
	st := Status{Manifest: Manifest{
		ID: pkg.Manifest.ID, Name: pkg.Manifest.Name,
		Version: pkg.Manifest.Version, Source: "plugin", Path: dir,
	}, State: "ok"}
	for _, f := range pkg.AgentFiles() {
		b, err := os.ReadFile(f)
		if err != nil {
			return Status{Manifest: st.Manifest, State: "failed", Why: err.Error()}, err
		}
		comp, err := CompileDeclarativeBytes(b, extOf(f), pkg.Manifest.ID+"."+baseName(f))
		if err != nil {
			return Status{Manifest: st.Manifest, State: "failed", Why: err.Error()}, err
		}
		for _, a := range comp {
			st.Agents = append(st.Agents, a.ID)
		}
	}
	if pkg.Manifest.Kind == KindNative {
		st.Why = "kind: native; capabilities: " + strings.Join(pkg.Manifest.Capabilities, ", ")
	}
	return st, nil
}

// NativeEntry 为给定平台解析原生入口点，检查它在 package 内并且是常规文件。
// 调用方在启动前仍要重新验证它的校验和（见 native.go）。goos/goarch 由参数传入
// （而不是从 runtime 读取），使测试能演练任何平台的入口。
func (p *Package) NativeEntry(goos, goarch string) (rel string, abs string, err error) {
	key := platformKey(goos, goarch)
	rel, ok := p.Manifest.Entry[key]
	if !ok {
		return "", "", fmt.Errorf("package %s has no native entry for %s", p.Manifest.ID, key)
	}
	if err := checkInside(p.Dir, rel); err != nil {
		return "", "", err
	}
	abs = filepath.Clean(filepath.Join(p.Dir, rel))
	fi, err := os.Lstat(abs)
	if err != nil {
		return "", "", fmt.Errorf("stat entry: %w", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return "", "", fmt.Errorf("native entry %q must be a regular file", rel)
	}
	return rel, abs, nil
}
