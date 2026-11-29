// Package paths 在 macOS 与 Windows 上解析 agent 主目录和系统目录，
// 并展开规则中使用的以 "~" 开头的相对路径。
//
// 设计遵循 cleanzo 与 cx-clear 已验证的"two-list"模式：
// 规则作者写 POSIX 风格的路径（"/" 分隔，"~" 表示主目录），本包把它们转换为
// host OS 的原生分隔符，并锚定到正确的按 OS 基目录。
package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Env 抽象进程环境，使测试可以注入 HOME / USERPROFILE / XDG 目录而不触碰真实机器。
// 生产代码使用 OS。
type Env struct {
	Home string

	// OS 是 "darwin"、"windows" 或 "linux"。测试可以覆盖它。
	OS string

	// Getenv 读取一个环境变量。
	Getenv func(string) string
}

// OS 返回绑定真实用户与环境的生产 Env。
//
// FAKE_ROOT 在被设置时，把主目录锚点重定向到该目录，使一次扫描完全在 fixture
// 树内运行，绝不可能触碰真实数据。这是 390 的 AICLEAN_FAKE_ROOT 证明过的零风险
// 测试模式：整个 engine 针对已知字节运行，没有任何附带损害的可能。
func OS() Env {
	if fake := os.Getenv("FAKE_ROOT"); fake != "" {
		return Env{
			Home:   fake,
			OS:     runtime.GOOS,
			Getenv: func(string) string { return "" }, // 忽略真实 XDG/APPDATA
		}
	}
	var home string
	if runtime.GOOS == "windows" {
		// cx-clear 的教训：在 Windows 上 USERPROFILE 比 user.home /
		// os.UserHomeDir 更可靠。
		home = os.Getenv("USERPROFILE")
		if home == "" {
			home = os.Getenv("HOMEDRIVE") + os.Getenv("HOMEPATH")
		}
	} else {
		home = os.Getenv("HOME")
	}
	return Env{
		Home:   home,
		OS:     runtime.GOOS,
		Getenv: os.Getenv,
	}
}

// IsWindows 报告这个 Env 是否面向 Windows。
func (e Env) IsWindows() bool { return e.OS == "windows" }

// Config 返回按用户配置的基目录。
//   - Windows: %APPDATA%（Roaming）
//   - macOS:   ~/Library/Application Support
//   - Linux:   $XDG_CONFIG_HOME 或 ~/.config
func (e Env) Config() string {
	if e.IsWindows() {
		if v := e.Getenv("APPDATA"); v != "" {
			return v
		}
		return filepath.Join(e.Home, "AppData", "Roaming")
	}
	if e.OS == "darwin" {
		return filepath.Join(e.Home, "Library", "Application Support")
	}
	if v := e.Getenv("XDG_CONFIG_HOME"); v != "" {
		return v
	}
	return filepath.Join(e.Home, ".config")
}

// Data 返回按用户数据的基目录。
//   - Windows: %LOCALAPPDATA%
//   - macOS:   ~/Library/Application Support
//   - Linux:   $XDG_DATA_HOME 或 ~/.local/share
func (e Env) Data() string {
	if e.IsWindows() {
		if v := e.Getenv("LOCALAPPDATA"); v != "" {
			return v
		}
		return filepath.Join(e.Home, "AppData", "Local")
	}
	if e.OS == "darwin" {
		return filepath.Join(e.Home, "Library", "Application Support")
	}
	if v := e.Getenv("XDG_DATA_HOME"); v != "" {
		return v
	}
	return filepath.Join(e.Home, ".local", "share")
}

// Cache 返回按用户缓存的基目录。
//   - Windows: %LOCALAPPDATA%（Windows 没有独立的缓存基目录）
//   - macOS:   ~/Library/Caches
//   - Linux:   $XDG_CACHE_HOME 或 ~/.cache
func (e Env) Cache() string {
	if e.IsWindows() {
		if v := e.Getenv("LOCALAPPDATA"); v != "" {
			return v
		}
		return filepath.Join(e.Home, "AppData", "Local")
	}
	if e.OS == "darwin" {
		return filepath.Join(e.Home, "Library", "Caches")
	}
	if v := e.Getenv("XDG_CACHE_HOME"); v != "" {
		return v
	}
	return filepath.Join(e.Home, ".cache")
}

// expandHome 把开头的 "~/" 或 "~" 转换为主目录。它在输入上同时接受 "/" 与 "\"
// 两种分隔符（cleanzo 的 expandHome 行为）。
func (e Env) expandHome(p string) string {
	if p == "~" {
		return e.Home
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(e.Home, p[2:])
	}
	return p
}

// Resolve 把规则作者写的路径转换为绝对的原生路径。
//
// 规则使用 "/" 分隔符，可以以 "~" 开头。Resolve 展开 "~"，把分隔符转换为 host 的，
// 并清理结果。它不验证存在性。
func (e Env) Resolve(rulePath string) string {
	p := e.expandHome(rulePath)
	p = filepath.FromSlash(p)
	return filepath.Clean(p)
}

// ResolveUnder 解析 rulePath，如果它是相对路径，就把它锚定到 base 之下。
// 用于把一个 Target.RelPath 相对一个 agent 的主目录解析。
func (e Env) ResolveUnder(base, rulePath string) string {
	rp := e.expandHome(rulePath)
	if filepath.IsAbs(rp) {
		return filepath.Clean(filepath.FromSlash(rp))
	}
	return filepath.Clean(filepath.Join(filepath.FromSlash(base), filepath.FromSlash(rp)))
}

// Within 报告 target 是否等于 base 或嵌套在 base 之内。
//
// 在 Windows 上比较不区分大小写（cleanzo 的 within()）。边界包含 base 本身，
// 但排除 base 的父目录。
//
// 它读取 Env 的 OS（不是 runtime.GOOS），使测试可以在任何 host 上演练
// Windows 风格的大小写折叠。
func (e Env) Within(base, target string) bool {
	base = filepath.Clean(base)
	target = filepath.Clean(target)
	if e.IsWindows() {
		base = strings.ToLower(base)
		target = strings.ToLower(target)
	}
	if base == target {
		return true
	}
	return strings.HasPrefix(target, base+string(filepath.Separator))
}
