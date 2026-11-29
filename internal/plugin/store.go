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

// 已安装插件存储：用户已安装哪些插件包的磁盘记录，
// 对应 magpie 的 plugins.json (Entry{Spec,Off})。
//
// 它位于 env.Config()/sensesearch/ 下，因此继承 FAKE_ROOT：设置 FAKE_ROOT 的测试
// 会把整个存储和每一棵已安装插件树重定向进 fixture，从而可以端到端地运行 engine，
// 绝无触碰真实数据的可能。

// 插件包的种类。
const (
	KindDeclarative = "declarative"
	KindNative      = "native"
)

// Entry 是一个已安装的插件包。
type Entry struct {
	// ID 是包 id ([a-z0-9][a-z0-9-]*)。它等于安装目录名。
	ID string `json:"id"`
	// Name 是来自 plugin.yaml 的给人看的名字。
	Name string `json:"name"`
	// Version 是来自 plugin.yaml 的版本字符串；更新检查器会比对它。
	Version string `json:"version"`
	// Kind 是 "declarative" 或 "native"。
	Kind string `json:"kind"`
	// Spec 是它的来源："market:<id>"、"https://…" 或 "local:<path>"。
	Spec string `json:"spec"`
	// Enabled 对于用户关闭的插件为 false。被禁用的插件会被存储加载，
	// 但不提供任何 agent（见 InstalledPlugins）。
	Enabled bool `json:"enabled"`
	// InstallPath 是包被解压到的绝对目录。它总是在 PluginDir(env) 之下；
	// Uninstall 拒绝其它任何东西。
	InstallPath string `json:"installPath"`
	// Sha512 是已安装树/tarball 的 hex sha512，在安装时记录，
	// 并在原生插件启动前重新验证。
	Sha512 string `json:"sha512,omitempty"`
	// Capabilities 是原生 capability 列表 (agents, detect, hooks, ui)。
	Capabilities []string `json:"capabilities,omitempty"`
	// Entry 是解析后的原生入口点（相对 InstallPath）。
	Entry string `json:"entry,omitempty"`
	// InstalledAt 记录它何时被添加。
	InstalledAt time.Time `json:"installedAt"`
}

// Store 是已安装插件记录。它对并发使用是安全的。
type Store struct {
	mu      sync.Mutex
	path    string
	entries []Entry
}

// PluginDir 返回已安装插件包所在的基目录。
// 它派生自 env.Config()，因此 FAKE_ROOT 会为测试重定向它。
func PluginDir(env paths.Env) string {
	return filepath.Join(env.Config(), "sensesearch", "plugins")
}

// StorePath 返回已安装插件记录的磁盘路径。
func StorePath(env paths.Env) string {
	return filepath.Join(PluginDir(env), "installed.json")
}

// LoadStore 读取已安装插件记录。文件缺失视为空存储，不是错误（尚未安装任何东西）。
// 存在但不可读或已损坏的记录是错误 —— 绝不会静默当作"没有安装任何东西"，
// 因为那会丢掉用户依赖的插件提供的 tighten-only 叠加层。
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

// List 返回每一个已安装条目，按 ID 排序。
func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Entry, len(s.entries))
	copy(out, s.entries)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Get 按 ID 返回一个条目。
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

// Enabled 报告某个已安装插件是否开启。
func (s *Store) Enabled(id string) bool {
	e, ok := s.Get(id)
	return ok && e.Enabled
}

// SetEnabled 开启或关闭一个插件。若不存在该插件则返回错误。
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

// Add 按 ID upsert 一个条目。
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

// Remove 按 ID 删除一个条目并返回被删的条目。它只删除记录 —— 删除包目录是调用方的
// 职责（见 Uninstall），因此本方法除记录外绝不触碰文件系统。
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

// saveLocked 原子性地写记录（临时文件 + rename）。调用方持有 mu。
//
// 原子性很重要：installed.json 在每次扫描时都被读取，一次撕裂写入
// 绝不能被读成"无插件"（那会静默丢掉某个插件提供的 tighten-only 叠加层）。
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

// ErrNotInPluginDir 标记一个不在 PluginDir 之下的安装路径。Uninstall 拒绝这样的路径
// 而不是删除它，因此一条损坏的存储记录绝不能把卸载器指向真实的缓存或 config 目录。
var ErrNotInPluginDir = errors.New("install path is not under the plugin directory")
