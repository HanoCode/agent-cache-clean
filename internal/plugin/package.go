package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"
)

// A plugin PACKAGE is a directory with exactly one plugin.yaml at its root
// describing what the plugin is and where its content lives. This file defines
// the package manifest schema and how a package is loaded and validated.
//
// A package is either:
//   - kind: declarative — it ships agents/*.yaml files in the sensesearch/v1
//     schema and contains no executable code; or
//   - kind: native — it additionally ships a per-platform executable under bin/
//     and speaks the stdio JSON-RPC protocol (see native.go).
//
// plugin.yaml is DATA. The only executable a package may carry is the native
// entrypoint, and it never runs with deletion authority (see plugins.md).

// PackageAPIVersion is the only accepted plugin.yaml apiVersion.
const PackageAPIVersion = "sensesearch-plugin/v1"

// Native capabilities. Each grants a narrow, read-only-by-construction power.
// No capability — and no protocol method — grants deletion authority.
const (
	CapAgents = "agents" // contributes agent definitions (through the shared validator)
	CapDetect = "detect" // contributes extra read-only detection signals
	CapHooks  = "hooks"  // read-only plan/clean notifications (observe/annotate/warn)
	CapUI     = "ui"     // contributes a GUI panel descriptor
)

// PackageManifest is the on-disk schema for plugin.yaml.
type PackageManifest struct {
	APIVersion string `yaml:"apiVersion" json:"apiVersion"`
	Kind       string `yaml:"kind" json:"kind"`
	ID         string `yaml:"id" json:"id"`
	Name       string `yaml:"name" json:"name"`
	Version    string `yaml:"version" json:"version"`
	Summary    string `yaml:"summary,omitempty" json:"summary,omitempty"`
	Author     string `yaml:"author,omitempty" json:"author,omitempty"`
	License    string `yaml:"license,omitempty" json:"license,omitempty"`
	// Agents lists declarative files (relative to the package root) this plugin
	// ships. Required for kind: declarative.
	Agents []string `yaml:"agents,omitempty" json:"agents,omitempty"`
	// Capabilities is the native capability list. Required (non-empty) for kind: native.
	Capabilities []string `yaml:"capabilities,omitempty" json:"capabilities,omitempty"`
	// Entry maps "<GOOS>_<GOARCH>" to a native entrypoint path relative to the
	// package root. Required for kind: native.
	Entry map[string]string `yaml:"entry,omitempty" json:"entry,omitempty"`
}

// Package is a loaded, validated plugin package rooted at Dir.
type Package struct {
	Manifest PackageManifest
	// Dir is the absolute package root.
	Dir string
}

// LoadPackage reads and validates one plugin package directory. It enforces the
// package-format rules: a single plugin.yaml, a valid id equal to the directory
// name, the right content for the declared kind, and — critically — that every
// path the manifest names stays INSIDE the package. A manifest that points
// outside its own package (an absolute path or ".." escape) is refused, so a
// plugin can never be written to cause reads or writes elsewhere on disk.
//
// It does NOT verify checksums (that is the installer's job) and does NOT
// execute anything. It walks the package with Lstat and refuses any symlink,
// hardlink or non-regular entry, so a package cannot redirect the installer or
// the host through a link.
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
	// Walk the package to refuse symlinks / irregular files. This is a
	// safety boundary: a symlinked file inside a package could otherwise make
	// the installer or host read or write outside the package.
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

// checkInside refuses a manifest path that is absolute or escapes dir via "..".
// It is its own containment check (not paths.Env.Within) so LoadPackage can run
// without an Env; it folds case on Windows to match paths.Within's behavior.
func checkInside(dir, rel string) error {
	if rel == "" {
		return fmt.Errorf("empty path")
	}
	if filepath.IsAbs(rel) {
		return fmt.Errorf("absolute path %q not allowed (use a path relative to the package)", rel)
	}
	if dir == "" {
		return nil // caller validates containment after the directory is known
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

// walkNoLinks refuses any symlink, hardlink (non-regular, non-dir on a unix
// type) or other irregular entry inside dir.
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

// platformKey is the "<GOOS>_<GOARCH>" key used in plugin.yaml entry maps.
func platformKey(goos, goarch string) string { return goos + "_" + goarch }

// AgentFiles returns the absolute paths of the declarative files the package
// names, in manifest order. The installer/host compiles each through
// CompileDeclarativeBytes (the shared validator). For a native plugin these are
// the agents it ships on disk; agents it returns over the protocol are compiled
// separately by the host.
func (p *Package) AgentFiles() []string {
	out := make([]string, 0, len(p.Manifest.Agents))
	for _, a := range p.Manifest.Agents {
		out = append(out, filepath.Join(p.Dir, a))
	}
	return out
}

// ValidatePackage validates a plugin package directory and returns a
// human-readable Status (for `plugins validate <dir>`). It applies the same
// rules as LoadPackage and compiles every agents/ file through the shared
// validator, so a package that would fail at install time fails here too.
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

// NativeEntry resolves the native entrypoint for the given platform, checked
// to be inside the package and to be a regular file. The caller still re-verifies
// its checksum before launch (see native.go). goos/goarch are passed in (rather
// than read from runtime) so tests can exercise any platform's entry.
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
