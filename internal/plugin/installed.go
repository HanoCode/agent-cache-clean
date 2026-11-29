package plugin

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// InstalledPlugins loads every ENABLED entry in the store as a Plugin and
// reports one Status per entry. It is the bridge between the installed-plugin
// store and the Registry.
//
// Isolate-failure: a declarative package whose agents fail to compile, or a
// native plugin that fails to launch or returns bad bytes, becomes a
// Status{State:"failed"} and contributes NO agents — it never aborts loading.
// A plugin is fail-closed: when we can't prove it's well-formed, it adds nothing.
func InstalledPlugins(env paths.Env, st *Store) ([]Plugin, []Status) {
	var plugins []Plugin
	var statuses []Status
	for _, e := range st.List() {
		if !e.Enabled {
			continue
		}
		pkg, err := LoadPackage(e.InstallPath)
		if err != nil {
			statuses = append(statuses, Status{
				Manifest: Manifest{ID: e.ID, Name: e.Name, Version: e.Version, Source: "plugin", Path: e.InstallPath},
				State:    "failed",
				Why:      err.Error(),
			})
			continue
		}
		switch e.Kind {
		case KindDeclarative:
			p, st := declarativeEntry(env, pkg, e)
			plugins = append(plugins, p)
			statuses = append(statuses, st)
		case KindNative:
			p, st := nativeEntry(env, pkg, e)
			plugins = append(plugins, p)
			statuses = append(statuses, st)
		default:
			statuses = append(statuses, Status{
				Manifest: Manifest{ID: e.ID, Name: e.Name, Version: e.Version, Source: "plugin", Path: e.InstallPath},
				State:    "failed",
				Why:      "unknown plugin kind " + e.Kind,
			})
		}
	}
	return plugins, statuses
}

// declarativeEntry wraps an installed declarative package as a Plugin.
func declarativeEntry(env paths.Env, pkg *Package, e Entry) (Plugin, Status) {
	man := Manifest{
		ID:      e.ID,
		Name:    e.Name,
		Version: e.Version,
		Source:  "plugin",
		Path:    e.InstallPath,
	}
	var agents []domain.Agent
	var why string
	for _, f := range pkg.AgentFiles() {
		b, err := readSmall(f)
		if err != nil {
			why = err.Error()
			break
		}
		comp, err := CompileDeclarativeBytes(b, extOf(f), e.ID+"."+baseName(f))
		if err != nil {
			why = err.Error()
			break
		}
		agents = append(agents, comp...)
	}
	if why != "" {
		return nil, Status{Manifest: man, State: "failed", Why: why}
	}
	st := Status{Manifest: man, State: "ok"}
	for _, a := range agents {
		st.Agents = append(st.Agents, a.ID)
	}
	return Static(man, agents), st
}

// nativeEntry wraps an installed native package as a Plugin backed by a
// subprocess (see native.go). Implemented in native.go.
func nativeEntry(env paths.Env, pkg *Package, e Entry) (Plugin, Status) {
	return newNativePlugin(env, pkg, e)
}

// readSmall reads a file of at most 1 MiB (declarative agent files are tiny).
func readSmall(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const max = 1 << 20
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if len(b) > max {
		return nil, fmt.Errorf("%s exceeds %d bytes", path, max)
	}
	return b, nil
}

func extOf(p string) string { return strings.ToLower(filepath.Ext(p)) }

func baseName(p string) string { return filepath.Base(p) }
