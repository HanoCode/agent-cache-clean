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

// DeclarativeFile is the on-disk schema for agents.d/*.yaml|json.
// One file may define one agent (kind: Agent) or a list (kind: AgentList).
type DeclarativeFile struct {
	APIVersion string          `yaml:"apiVersion" json:"apiVersion"`
	Kind       string          `yaml:"kind" json:"kind"`
	Metadata   DeclarativeMeta `yaml:"metadata" json:"metadata"`
	Spec       DeclarativeSpec `yaml:"spec" json:"spec"`
	// For kind: AgentList
	Items []DeclarativeItem `yaml:"items,omitempty" json:"items,omitempty"`
}

// DeclarativeItem is one agent inside an AgentList.
type DeclarativeItem struct {
	Metadata DeclarativeMeta `yaml:"metadata" json:"metadata"`
	Spec     DeclarativeSpec `yaml:"spec" json:"spec"`
}

// DeclarativeMeta identifies the agent.
type DeclarativeMeta struct {
	ID         string              `yaml:"id" json:"id"`
	Name       string              `yaml:"name" json:"name"`
	Color      string              `yaml:"color,omitempty" json:"color,omitempty"`
	Home       string              `yaml:"home" json:"home"`
	Bin        string              `yaml:"bin,omitempty" json:"bin,omitempty"`
	DesktopApp map[string][]string `yaml:"desktopApp,omitempty" json:"desktopApp,omitempty"`
}

// DeclarativeSpec holds components and protected entries.
type DeclarativeSpec struct {
	Components []DeclarativeComponent `yaml:"components" json:"components"`
	Protected  []string               `yaml:"protected,omitempty" json:"protected,omitempty"`
}

// DeclarativeComponent maps to domain.Component.
type DeclarativeComponent struct {
	ID      string              `yaml:"id" json:"id"`
	Label   string              `yaml:"label" json:"label"`
	Kind    string              `yaml:"kind" json:"kind"`
	Targets []DeclarativeTarget `yaml:"targets" json:"targets"`
}

// DeclarativeTarget maps to domain.Target.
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

// LoadFile reads and validates one declarative plugin file. It returns the
// compiled plugin, or an error describing why the file was rejected. The
// error is safe to show to the user/CLI.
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

// decodeDeclarative unmarshals one declarative file (by extension) and checks
// its apiVersion. It is shared by LoadFile and the native host, so both accept
// the same bytes and enforce the same version gate.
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

// declarativeItems normalizes a declarative file into the list of agent items
// it defines (kind: Agent => one, kind: AgentList => many).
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

// CompileItems validates and compiles a list of declarative agent items into
// domain.Agents. This is the single tighten-only gate: it is used by LoadFile
// (agents.d and declarative plugins) AND by the native host, so an agent
// definition contributed by an executable plugin passes literally the same
// validation as one written by hand. A native plugin that returns bytes trying
// to downgrade a protected path to safe is refused here, exactly as if a human
// had written it.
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

// CompileDeclarativeBytes validates and compiles raw declarative-file bytes
// (YAML or JSON, chosen by ext). The native host calls this on the bytes an
// executable plugin returns over the protocol, routing them through the same
// apiVersion/kind/per-field checks as a file on disk. ext is ".yaml"/".yml"/
// ".json"; name is used only in error text.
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

// LoadDir loads all *.yaml/*.yml/*.json files from dir in lexical order.
// Invalid files are reported as failed Status entries but do not stop other
// files from loading. Missing dir is not an error.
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
		// Declarative format: {darwin:[...], windows:[...]} best-effort mapping.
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
		return nil // resolved by paths.Resolve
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
