package plugin

import (
	"encoding/json"
	"fmt"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// DeclarativeFile 是 agents.d/*.yaml|json 的磁盘 schema。
// 一个文件可以定义一个 agent (kind: Agent) 或一个列表 (kind: AgentList)。
type DeclarativeFile struct {
	APIVersion string          `yaml:"apiVersion" json:"apiVersion"`
	Kind       string          `yaml:"kind" json:"kind"`
	Metadata   DeclarativeMeta `yaml:"metadata" json:"metadata"`
	Spec       DeclarativeSpec `yaml:"spec" json:"spec"`
	// 对 kind: AgentList
	Items []DeclarativeItem `yaml:"items,omitempty" json:"items,omitempty"`
}

// DeclarativeItem 是 AgentList 中的一个 agent。
type DeclarativeItem struct {
	Metadata DeclarativeMeta `yaml:"metadata" json:"metadata"`
	Spec     DeclarativeSpec `yaml:"spec" json:"spec"`
}

// DeclarativeMeta 标识 agent。
type DeclarativeMeta struct {
	ID         string              `yaml:"id" json:"id"`
	Name       string              `yaml:"name" json:"name"`
	Color      string              `yaml:"color,omitempty" json:"color,omitempty"`
	Home       string              `yaml:"home" json:"home"`
	Bin        string              `yaml:"bin,omitempty" json:"bin,omitempty"`
	DesktopApp map[string][]string `yaml:"desktopApp,omitempty" json:"desktopApp,omitempty"`
}

// DeclarativeSpec 持有 components 和 protected 条目。
type DeclarativeSpec struct {
	Components []DeclarativeComponent `yaml:"components" json:"components"`
	Protected  []string               `yaml:"protected,omitempty" json:"protected,omitempty"`
}

// DeclarativeComponent 对应 domain.Component。
type DeclarativeComponent struct {
	ID      string              `yaml:"id" json:"id"`
	Label   string              `yaml:"label" json:"label"`
	Kind    string              `yaml:"kind" json:"kind"`
	Targets []DeclarativeTarget `yaml:"targets" json:"targets"`
}

// DeclarativeTarget 对应 domain.Target。
type DeclarativeTarget struct {
	ID          string `yaml:"id" json:"id"`
	RelPath     string `yaml:"relPath" json:"relPath"`
	Kind        string `yaml:"kind" json:"kind"`
	Risk        string `yaml:"risk" json:"risk"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Cleanup     string `yaml:"cleanup,omitempty" json:"cleanup,omitempty"`
	RunSafe     bool   `yaml:"runSafe,omitempty" json:"runSafe,omitempty"`
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// LoadFile 读取并验证一个声明式插件文件。它返回编译后的插件，
// 或一个描述该文件为何被拒绝的错误。该错误可以安全地展示给用户/CLI。
func LoadFile(path string) (Plugin, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	var df DeclarativeFile
	if err := decodeDeclarative(b, path, &df); err != nil {
		return nil, err
	}
	items, err := declarativeItems(&df)
	if err != nil {
		return nil, err
	}
	agents, err := CompileItems(items)
	if err != nil {
		return nil, err
	}
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	if len(agents) == 1 && agents[0].Name != "" {
		name = agents[0].Name
	}
	manifest := Manifest{
		ID:     "agentsd." + sanitizeID(name),
		Name:   name,
		Source: "agents.d",
		Path:   path,
	}
	return &staticPlugin{manifest: manifest, agents: agents}, nil
}

// decodeDeclarative 解析一个声明式文件（按扩展名）并检查其 apiVersion。
// 它被 LoadFile 和原生宿主共享，因此两者接受相同的字节并强制同一版本门。
func decodeDeclarative(b []byte, path string, df *DeclarativeFile) error {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		if err := json.Unmarshal(b, df); err != nil {
			return fmt.Errorf("parse json: %w", err)
		}
	default: // .yaml, .yml
		if err := yaml.Unmarshal(b, df); err != nil {
			return fmt.Errorf("parse yaml: %w", err)
		}
	}
	if df.APIVersion == "" {
		df.APIVersion = "sensesearch/v1"
	}
	if df.APIVersion != "sensesearch/v1" {
		return fmt.Errorf("unsupported apiVersion %q (want sensesearch/v1)", df.APIVersion)
	}
	return nil
}

// declarativeItems 把一个声明式文件规范化为它定义的 agent 项列表
// (kind: Agent => 一个，kind: AgentList => 多个)。
func declarativeItems(df *DeclarativeFile) ([]DeclarativeItem, error) {
	switch df.Kind {
	case "Agent":
		return []DeclarativeItem{{Metadata: df.Metadata, Spec: df.Spec}}, nil
	case "AgentList":
		return df.Items, nil
	default:
		return nil, fmt.Errorf("unsupported kind %q (want Agent or AgentList)", df.Kind)
	}
}

// CompileItems 验证并编译一个声明式 agent 项列表为 domain.Agents。这是唯一的 tighten-only 门：
// 它被 LoadFile（agents.d 和声明式插件）以及原生宿主使用，因此一个可执行插件提供的
// agent 定义所通过的验证，与人手写的字面相同。原生插件若返回试图把受保护路径
// 降级为 safe 的字节，会在这里被拒绝，完全如同人手写的一样。
func CompileItems(items []DeclarativeItem) ([]domain.Agent, error) {
	if len(items) == 0 {
		return nil, fmt.Errorf("no agents defined")
	}
	agents := make([]domain.Agent, 0, len(items))
	ids := map[string]bool{}
	for i, it := range items {
		ag, err := compileAgent(it)
		if err != nil {
			return nil, fmt.Errorf("items[%d] (%s): %w", i, it.Metadata.ID, err)
		}
		if ids[ag.ID] {
			return nil, fmt.Errorf("duplicate agent id %q in file", ag.ID)
		}
		ids[ag.ID] = true
		agents = append(agents, ag)
	}
	return agents, nil
}

// CompileDeclarativeBytes 验证并编译原始声明式文件字节 (YAML 或 JSON，由 ext 决定)。
// 原生宿主对一个可执行插件通过协议返回的字节调用它，把它们路由到与磁盘文件相同的
// apiVersion/kind/逐字段检查。ext 是 ".yaml"/".yml"/".json"；name 只用于错误文本。
func CompileDeclarativeBytes(b []byte, ext, name string) ([]domain.Agent, error) {
	var df DeclarativeFile
	if err := decodeDeclarative(b, name+ext, &df); err != nil {
		return nil, err
	}
	items, err := declarativeItems(&df)
	if err != nil {
		return nil, err
	}
	return CompileItems(items)
}

// LoadDir 按字典序从 dir 加载所有 *.yaml/*.yml/*.json 文件。
// 无效文件被报告为 failed Status 条目，但不阻止其它文件加载。目录缺失不是错误。
func LoadDir(dir string) ([]Plugin, []Status) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []Status{{Manifest: Manifest{ID: "agentsd.dir", Source: "agents.d", Path: dir}, State: "failed", Why: err.Error()}}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	var plugins []Plugin
	var statuses []Status
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".yaml" && ext != ".yml" && ext != ".json" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		p, err := LoadFile(path)
		if err != nil {
			statuses = append(statuses, Status{
				Manifest: Manifest{ID: "agentsd." + sanitizeID(strings.TrimSuffix(e.Name(), ext)), Source: "agents.d", Path: path},
				State:    "failed",
				Why:      err.Error(),
			})
			continue
		}
		plugins = append(plugins, p)
		st := Status{Manifest: p.Manifest(), State: "ok"}
		for _, a := range p.Agents(paths.Env{}) {
			st.Agents = append(st.Agents, a.ID)
		}
		statuses = append(statuses, st)
	}
	return plugins, statuses
}

func compileAgent(it DeclarativeItem) (domain.Agent, error) {
	m := it.Metadata
	if m.ID == "" {
		return domain.Agent{}, fmt.Errorf("metadata.id is required")
	}
	if !idRe.MatchString(m.ID) {
		return domain.Agent{}, fmt.Errorf("metadata.id %q invalid (want [a-z0-9][a-z0-9_-]*)", m.ID)
	}
	if m.Name == "" {
		m.Name = m.ID
	}
	if m.Home == "" {
		return domain.Agent{}, fmt.Errorf("metadata.home is required")
	}
	if err := validateRelHome(m.Home); err != nil {
		return domain.Agent{}, fmt.Errorf("metadata.home: %w", err)
	}

	ag := domain.Agent{
		ID:    m.ID,
		Name:  m.Name,
		Color: m.Color,
		Home:  m.Home,
		Bin:   m.Bin,
	}
	if len(m.DesktopApp) > 0 {
		// 声明式格式：{darwin:[...], windows:[...]} 尽力而为的映射。
		if v := m.DesktopApp["darwin"]; len(v) > 0 {
			ag.Desktop.MacApp = v[0]
		}
		if v := m.DesktopApp["windows"]; len(v) > 0 {
			ag.Desktop.WinLocalApp = v[0]
		}
	}

	seenComp := map[string]bool{}
	for _, c := range it.Spec.Components {
		if c.ID == "" || !idRe.MatchString(c.ID) {
			return domain.Agent{}, fmt.Errorf("component id %q invalid", c.ID)
		}
		if seenComp[c.ID] {
			return domain.Agent{}, fmt.Errorf("duplicate component id %q", c.ID)
		}
		seenComp[c.ID] = true
		kind, err := parseKind(c.Kind)
		if err != nil {
			return domain.Agent{}, fmt.Errorf("component %s: %w", c.ID, err)
		}
		comp := domain.AgentComponent{ID: c.ID, Label: c.Label, Kind: kind}
		seenT := map[string]bool{}
		for _, t := range c.Targets {
			if t.ID == "" || !idRe.MatchString(t.ID) {
				return domain.Agent{}, fmt.Errorf("component %s target id %q invalid", c.ID, t.ID)
			}
			if seenT[t.ID] {
				return domain.Agent{}, fmt.Errorf("component %s duplicate target id %q", c.ID, t.ID)
			}
			seenT[t.ID] = true
			if err := validateRelPath(t.RelPath); err != nil {
				return domain.Agent{}, fmt.Errorf("component %s target %s relPath: %w", c.ID, t.ID, err)
			}
			risk, err := parseRisk(t.Risk)
			if err != nil {
				return domain.Agent{}, fmt.Errorf("component %s target %s: %w", c.ID, t.ID, err)
			}
			cleanup, err := parseCleanup(t.Cleanup)
			if err != nil {
				return domain.Agent{}, fmt.Errorf("component %s target %s: %w", c.ID, t.ID, err)
			}
			comp.Targets = append(comp.Targets, domain.Target{
				ID: t.ID, RelPath: t.RelPath, Kind: cleanup, Risk: risk,
				Description: t.Description, RunSafe: t.RunSafe,
			})
		}
		ag.Components = append(ag.Components, comp)
	}
	for _, p := range it.Spec.Protected {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.Contains(p, "..") || filepath.IsAbs(p) {
			return domain.Agent{}, fmt.Errorf("protected %q: must be a relative name/pattern without '..'", p)
		}
		ag.Protected = append(ag.Protected, p)
	}
	return ag, nil
}

func validateRelHome(home string) error {
	if strings.HasPrefix(home, "~") || strings.HasPrefix(home, "%") {
		return nil // 由 paths.Resolve 解析
	}
	if filepath.IsAbs(home) {
		return fmt.Errorf("absolute paths not allowed in declarative plugins (use ~ or %%ENV%%)")
	}
	return nil
}

func validateRelPath(p string) error {
	if p == "" {
		return fmt.Errorf("empty")
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "~") || strings.HasPrefix(p, "%") {
		return fmt.Errorf("must be relative to agent home")
	}
	clean := filepath.Clean(p)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path escapes home via '..'")
	}
	return nil
}

func parseRisk(s string) (domain.Risk, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "protected":
		return domain.RiskProtected, nil
	case "sensitive":
		return domain.RiskSensitive, nil
	case "regret":
		return domain.RiskRegret, nil
	case "confirm":
		return domain.RiskConfirm, nil
	case "safe":
		return domain.RiskSafe, nil
	case "unknown":
		return domain.RiskUnknown, nil
	default:
		return domain.RiskUnknown, fmt.Errorf("unknown risk %q", s)
	}
}

func parseKind(s string) (domain.Kind, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "session":
		return domain.KindSession, nil
	case "plugin":
		return domain.KindPlugin, nil
	case "skill":
		return domain.KindSkill, nil
	case "mcp":
		return domain.KindMCP, nil
	case "codegraph":
		return domain.KindCodegraph, nil
	case "depcache":
		return domain.KindDepCache, nil
	case "log":
		return domain.KindLog, nil
	case "temp":
		return domain.KindTemp, nil
	case "model":
		return domain.KindModel, nil
	case "config":
		return domain.KindConfig, nil
	case "credential":
		return domain.KindConfig, nil
	case "other", "":
		return domain.KindOther, nil
	default:
		return domain.KindOther, fmt.Errorf("unknown kind %q", s)
	}
}

func parseCleanup(s string) (domain.TargetKind, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "contents":
		return domain.TargetContents, nil
	case "directory":
		return domain.TargetDirectory, nil
	case "file":
		return domain.TargetFile, nil
	case "glob":
		return domain.TargetGlob, nil
	case "stale_versions":
		return domain.TargetStaleVersions, nil
	default:
		return domain.TargetContents, fmt.Errorf("unknown cleanup %q", s)
	}
}

func sanitizeID(s string) string {
	s = strings.ToLower(s)
	s = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, s)
	s = strings.Trim(s, "-_")
	if s == "" {
		return "plugin"
	}
	return s
}
