// Package paths resolves agent homes and system directories across macOS
// and Windows, and expands the "~"-prefixed relative paths used in rules.
//
// The design follows the "two-list" pattern proven by cleanzo and cx-clear:
// rule authors write POSIX-style paths ("/"-separated, "~" for home), and
// this package converts them to the host OS's native separators and anchors
// them to the correct per-OS base directory.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Env abstracts the process environment so tests can inject HOME /
// USERPROFILE / XDG dirs without touching the real machine. Production code
// uses OS.
type Env struct {
	Home string

	// OS is "darwin", "windows", or "linux". Tests may override it.
	OS string

	// Getenv reads an environment variable.
	Getenv func(string) string
}

// OS returns the production Env bound to the real user and environment.
//
// FAKE_ROOT, when set, redirects the home anchor to that directory so a scan
// runs entirely inside a fixture tree and can never touch real data. This is
// the zero-risk testing pattern proven by 390's AICLEAN_FAKE_ROOT: the whole
// engine is exercised against known bytes with no possibility of collateral
// damage.
func OS() Env {
	if fake := os.Getenv("FAKE_ROOT"); fake != "" {
		return Env{
			Home:   fake,
			OS:     runtime.GOOS,
			Getenv: func(string) string { return "" }, // ignore real XDG/APPDATA
		}
	}
	var home string
	if runtime.GOOS == "windows" {
		// cx-clear's lesson: USERPROFILE is more reliable than user.home /
		// os.UserHomeDir on Windows.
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

// IsWindows reports whether this Env targets Windows.
func (e Env) IsWindows() bool { return e.OS == "windows" }

// Config returns the per-user config base directory.
//   - Windows: %APPDATA% (Roaming)
//   - macOS:   ~/Library/Application Support
//   - Linux:   $XDG_CONFIG_HOME or ~/.config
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

// Data returns the per-user data base directory.
//   - Windows: %LOCALAPPDATA%
//   - macOS:   ~/Library/Application Support
//   - Linux:   $XDG_DATA_HOME or ~/.local/share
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

// Cache returns the per-user cache base directory.
//   - Windows: %LOCALAPPDATA% (Windows has no separate cache base)
//   - macOS:   ~/Library/Caches
//   - Linux:   $XDG_CACHE_HOME or ~/.cache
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

// expandHome turns a leading "~/" or "~" into the home directory. It accepts
// both "/" and "\" separators on input (cleanzo's expandHome behaviour).
func (e Env) expandHome(p string) string {
	if p == "~" {
		return e.Home
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(e.Home, p[2:])
	}
	return p
}

// Resolve converts a rule-authored path into an absolute native path.
//
// Rules use "/" separators and may start with "~". Resolve expands "~",
// converts separators to the host's, and cleans the result. It does NOT
// verify existence.
func (e Env) Resolve(rulePath string) string {
	p := e.expandHome(rulePath)
	p = filepath.FromSlash(p)
	return filepath.Clean(p)
}

// ResolveUnder resolves rulePath and, if it is relative, anchors it under
// base. Used to resolve a Target.RelPath against an agent's home.
func (e Env) ResolveUnder(base, rulePath string) string {
	rp := e.expandHome(rulePath)
	if filepath.IsAbs(rp) {
		return filepath.Clean(filepath.FromSlash(rp))
	}
	return filepath.Clean(filepath.Join(filepath.FromSlash(base), filepath.FromSlash(rp)))
}

// Within reports whether target is equal to or nested inside base.
//
// On Windows the comparison is case-insensitive (cleanzo's within()). The
// boundary is inclusive of base itself but excludes base's parent.
//
// It reads the Env's OS (not runtime.GOOS) so tests can exercise
// Windows-style case folding on any host.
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
