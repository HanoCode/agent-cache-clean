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

// InstalledPlugins 把存储中每一个 ENABLED 条目加载为一个 Plugin，并对每个条目
// 报告一个 Status。它是已安装插件存储与 Registry 之间的桥梁。
//
// 失败隔离：一个声明式包若其 agent 编译失败，或一个原生插件启动失败或返回坏字节，
// 则成为 Status{State:"failed"} 且不提供任何 agent —— 它绝不会中止加载。
// 插件是 fail-closed 的：当我们无法证明它格式良好时，它不添加任何东西。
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

// declarativeEntry 把一个已安装的声明式包包装为 Plugin。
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

// nativeEntry 把一个已安装的原生包包装为由子进程支撑的 Plugin (见 native.go)。
// 在 native.go 中实现。
func nativeEntry(env paths.Env, pkg *Package, e Entry) (Plugin, Status) {
	return newNativePlugin(env, pkg, e)
}

// readSmall 读取至多 1 MiB 的文件（声明式 agent 文件很小）。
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
