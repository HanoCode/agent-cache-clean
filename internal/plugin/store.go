package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// The installed-plugin store: the on-disk record of which plugin packages the
// user has installed, mirroring magpie's plugins.json (Entry{Spec,Off}).
//
// It lives under env.Config()/sensesearch/, so it inherits FAKE_ROOT: a test
// that sets FAKE_ROOT redirects the entire store and every installed plugin
// tree into the fixture, and the engine can be exercised end-to-end with no
// possibility of touching real data.

// Kinds of plugin package.
const (
	KindDeclarative = "declarative"
	KindNative      = "native"
)

// Entry is one installed plugin package.
type Entry struct {
	// ID is the package id ([a-z0-9][a-z0-9-]*). It equals the install dir name.
	ID string `json:"id"`
	// Name is the human-readable name from plugin.yaml.
	Name string `json:"name"`
	// Version is the version string from plugin.yaml; the update checker compares it.
	Version string `json:"version"`
	// Kind is "declarative" or "native".
	Kind string `json:"kind"`
	// Spec is how it was added: "market:<id>", "https://…", or "local:<path>".
	Spec string `json:"spec"`
	// Enabled is false for a plugin the user turned off. A disabled plugin is
	// loaded by the store but contributes no agents (see InstalledPlugins).
	Enabled bool `json:"enabled"`
	// InstallPath is the absolute directory the package was extracted into. It
	// is always under PluginDir(env); Uninstall refuses anything else.
	InstallPath string `json:"installPath"`
	// Sha512 is the hex sha512 of the installed tree/tarball, recorded at
	// install time and re-verified before a native plugin is launched.
	Sha512 string `json:"sha512,omitempty"`
	// Capabilities is the native capability list (agents, detect, hooks, ui).
	Capabilities []string `json:"capabilities,omitempty"`
	// Entry is the resolved native entrypoint (relative to InstallPath).
	Entry string `json:"entry,omitempty"`
	// InstalledAt records when it was added.
	InstalledAt time.Time `json:"installedAt"`
}

// Store is the installed-plugin record. It is safe for concurrent use.
type Store struct {
	mu      sync.Mutex
	path    string
	entries []Entry
}

// PluginDir returns the base directory installed plugin packages live in.
// Derived from env.Config(), so FAKE_ROOT redirects it for tests.
func PluginDir(env paths.Env) string {
	return filepath.Join(env.Config(), "sensesearch", "plugins")
}

// StorePath returns the on-disk path of the installed-plugin record.
func StorePath(env paths.Env) string {
	return filepath.Join(PluginDir(env), "installed.json")
}

// LoadStore reads the installed-plugin record. A missing file is an empty
// store, not an error (nothing installed yet). A present-but-unreadable or
// corrupt record is an error — never silently treated as "nothing installed",
// because that would drop tighten-only overlays from plugins the user relies on.
func LoadStore(env paths.Env) (*Store, error) {
	s := &Store{path: StorePath(env)}
	b, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, fmt.Errorf("read %s: %w", s.path, err)
	}
	if len(b) == 0 {
		return s, nil
	}
	var entries []Entry
	if err := json.Unmarshal(b, &entries); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.path, err)
	}
	s.entries = entries
	return s, nil
}

// List returns every installed entry, sorted by ID.
func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Entry, len(s.entries))
	copy(out, s.entries)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Get returns one entry by ID.
func (s *Store) Get(id string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// Enabled reports whether an installed plugin is on.
func (s *Store) Enabled(id string) bool {
	e, ok := s.Get(id)
	return ok && e.Enabled
}

// SetEnabled turns a plugin on or off. It returns an error if no such plugin.
func (s *Store) SetEnabled(id string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	for i := range s.entries {
		if s.entries[i].ID == id {
			s.entries[i].Enabled = on
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("no installed plugin %q", id)
	}
	return s.saveLocked()
}

// Add upserts an entry by ID.
func (s *Store) Add(e Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == e.ID {
			s.entries[i] = e
			return s.saveLocked()
		}
	}
	s.entries = append(s.entries, e)
	return s.saveLocked()
}

// Remove drops an entry by ID and returns the removed entry. It removes the
// record only — deleting the package directory is the caller's job (see
// Uninstall), so this method never touches the filesystem beyond the record.
func (s *Store) Remove(id string) (Entry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == id {
			e := s.entries[i]
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			return e, true, s.saveLocked()
		}
	}
	return Entry{}, false, nil
}

// saveLocked writes the record atomically (temp file + rename). Callers hold mu.
//
// Atomicity matters: installed.json is read on every scan, and a torn write
// must never be read as "no plugins" (which would silently drop the
// tighten-only overlays a plugin contributes).
func (s *Store) saveLocked() error {
	sort.Slice(s.entries, func(i, j int) bool { return s.entries[i].ID < s.entries[j].ID })
	b, err := json.MarshalIndent(s.entries, "", "  ")
	if err != nil {
		return fmt.Errorf("encode installed plugins: %w", err)
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(s.path), err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "installed.json.*")
	if err != nil {
		return fmt.Errorf("temp file: %w", err)
	}
	tmpName := tmp.Name()
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmpName, s.path)
	}
	if werr != nil {
		os.Remove(tmpName)
		return fmt.Errorf("write %s: %w", s.path, werr)
	}
	return nil
}

// ErrNotInPluginDir marks an install path that is not under PluginDir. Uninstall
// refuses such a path rather than delete it, so a corrupted store record can
// never aim the uninstaller at a real cache or config directory.
var ErrNotInPluginDir = errors.New("install path is not under the plugin directory")
