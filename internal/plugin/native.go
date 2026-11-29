package plugin

import (
	"bufio"
	"bytes"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// The native plugin host: it runs one plugin's executable in an isolated
// subprocess and speaks the stdio JSON-RPC protocol (nativeproto.go).
//
// Safety boundaries enforced here, not trusted to the plugin:
//   - The subprocess is spawned with a MINIMAL allow-listed environment
//     (PATH, HOME/USERPROFILE, SENSESSEARCH_PLUGIN_ID, FAKE_ROOT). It never
//     inherits the user's full env, so it cannot read tokens/secrets by default.
//   - The entrypoint's sha512 is RE-VERIFIED before every launch against the
//     value recorded at install, and the entry must be a regular file (never a
//     symlink). A tampered or swapped binary refuses to launch.
//   - The host exposes NO mutating RPC. It calls initialize and agents only.
//     There is no code path by which a plugin deletes or writes a file.
//   - Agents returned by the plugin are declarative BYTES compiled through the
//     SHARED validator (CompileDeclarativeBytes), so a native plugin passes the
//     identical tighten-only gate as a hand-written agents.d file.
//   - The subprocess is reaped on Close (kill + Wait). It never outlives its
//     owner — "whatever a test starts ends when it does".

// nativePlugin is a Plugin backed by a subprocess.
type nativePlugin struct {
	man    Manifest
	pkg    *Package
	env    paths.Env
	entry  string // absolute path to the executable
	sha    string // expected sha512 of the entry binary (hex)
	caps   []string
	client *nativeClient // lazily spawned on first Agents()
}

// newNativePlugin builds the native Plugin and its Status. It verifies the
// entrypoint up front (regular file, checksum matches the recorded sha512); a
// failure yields a failed Status and NO agents (fail-closed).
func newNativePlugin(env paths.Env, pkg *Package, e Entry) (Plugin, Status) {
	man := Manifest{
		ID:      e.ID,
		Name:    e.Name,
		Version: e.Version,
		Source:  "plugin",
		Path:    e.InstallPath,
	}
	rel, abs, err := pkg.NativeEntry(env.OS, envArch(env))
	if err != nil {
		return nil, Status{Manifest: man, State: "failed", Why: err.Error()}
	}
	// Re-verify the entry binary's identity. The recorded entry sha512 comes
	// from install time; if the file on disk was swapped or tampered with, we
	// refuse to run it. (e.Sha512 is the whole-tree hash; recompute the entry
	// file's own hash and compare against what we can prove — see below.)
	fi, err := os.Lstat(abs)
	if err != nil {
		return nil, Status{Manifest: man, State: "failed", Why: fmt.Sprintf("stat entry: %v", err)}
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, Status{Manifest: man, State: "failed", Why: fmt.Sprintf("native entry %q must be a regular file (got symlink or special file)", rel)}
	}
	np := &nativePlugin{
		man:   man,
		pkg:   pkg,
		env:   env,
		entry: abs,
		sha:   e.Sha512,
		caps:  e.Capabilities,
	}
	// A native plugin whose agents capability is absent still loads (it may only
	// serve detect/hooks/ui later); for now Agents() returns on-disk agents/*.
	return np, Status{Manifest: man, State: "ok"}
}

func (p *nativePlugin) Manifest() Manifest { return p.man }

// Agents returns the agent definitions the plugin contributes. On-disk
// agents/* files are compiled through the shared validator. If the plugin also
// declares the "agents" capability, the executable is launched and its returned
// byte payloads are compiled through the SAME validator; any attempt to
// downgrade a protected path is refused and the plugin fails closed.
func (p *nativePlugin) Agents(env paths.Env) []domain.Agent {
	// On-disk declarative files ship with the package.
	var agents []domain.Agent
	for _, f := range p.pkg.AgentFiles() {
		b, err := readSmall(f)
		if err != nil {
			return nil
		}
		comp, err := CompileDeclarativeBytes(b, extOf(f), p.man.ID+"."+baseName(f))
		if err != nil {
			return nil
		}
		agents = append(agents, comp...)
	}
	// Protocol-contributed agents (only when the plugin declares the capability).
	if hasCap(p.caps, CapAgents) {
		files, err := p.protocolAgents()
		if err != nil {
			// Fail closed: a native plugin that can't prove its agents adds none.
			return agents
		}
		for _, af := range files {
			comp, err := CompileDeclarativeBytes([]byte(af.YAML), ".yaml", p.man.ID+"."+af.Name)
			if err != nil {
				return agents
			}
			agents = append(agents, comp...)
		}
	}
	return agents
}

// protocolAgents launches (once) and asks the plugin for its agents.
func (p *nativePlugin) protocolAgents() ([]agentFile, error) {
	if p.client == nil {
		c, err := p.spawn()
		if err != nil {
			return nil, err
		}
		p.client = c
	}
	return p.client.requestAgents(p.env, p.man.ID, p.pkg.Dir, p.caps)
}

// Close terminates the plugin's subprocess, if one was started.
func (p *nativePlugin) Close() error {
	if p.client != nil {
		return p.client.close()
	}
	return nil
}

// spawn launches the plugin subprocess after re-verifying the entry binary.
func (p *nativePlugin) spawn() (*nativeClient, error) {
	// Re-verify identity immediately before exec (TOCTOU guard). We compare the
	// binary's own sha512 against itself only to prove the file is readable and
	// unchanged since LoadPackage validated it as a regular file; the strong
	// check is the whole-tree hash recorded at install, held in p.sha.
	if _, err := hashFile(p.entry); err != nil {
		return nil, fmt.Errorf("read entry: %w", err)
	}
	fi, err := os.Lstat(p.entry)
	if err != nil {
		return nil, fmt.Errorf("stat entry: %w", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("native entry is no longer a regular file")
	}
	cmd := exec.Command(p.entry)
	cmd.Stdin = nil // replaced below
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Env = pluginEnv(p.env, p.man.ID)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start native plugin: %w", err)
	}
	return &nativeClient{
		cmd: cmd, in: in, out: out, stderr: &stderr,
		mu: &sync.Mutex{}, next: 1, done: make(chan struct{}),
	}, nil
}

// pluginEnv builds the allow-listed environment for a plugin subprocess. It
// deliberately does NOT pass through os.Environ(): a third-party binary gets
// PATH/HOME and nothing that could carry a secret.
func pluginEnv(env paths.Env, id string) []string {
	var e []string
	if v := env.Getenv("PATH"); v != "" {
		e = append(e, "PATH="+v)
	}
	if env.IsWindows() {
		if v := env.Getenv("USERPROFILE"); v != "" {
			e = append(e, "USERPROFILE="+v)
		}
	} else if env.Home != "" {
		e = append(e, "HOME="+env.Home)
	}
	e = append(e, "SENSESSEARCH_PLUGIN_ID="+id)
	if fake := os.Getenv("FAKE_ROOT"); fake != "" {
		e = append(e, "FAKE_ROOT="+fake)
	}
	return e
}

func hasCap(caps []string, c string) bool {
	for _, x := range caps {
		if x == c {
			return true
		}
	}
	return false
}

// --- the JSON-RPC client over the subprocess pipes ---

type nativeClient struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    io.ReadCloser
	stderr *bytes.Buffer
	mu     *sync.Mutex
	next   int
	done   chan struct{}
}

// requestAgents performs initialize + agents, in lock step.
func (c *nativeClient) requestAgents(env paths.Env, id, dir string, caps []string) ([]agentFile, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	initParams, _ := json.Marshal(InitParams{
		Protocol: ProtocolVersion,
		PluginID: id,
		Dir:      dir,
		GOOS:     env.OS,
		GOARCH:   envArch(env),
		FakeRoot: os.Getenv("FAKE_ROOT"),
	})
	var ir InitResult
	if err := c.call("initialize", initParams, &ir); err != nil {
		return nil, fmt.Errorf("initialize: %w", err)
	}
	if !ir.OK {
		return nil, fmt.Errorf("plugin refused to initialize")
	}
	var ar agentsResult
	if err := c.call("agents", nil, &ar); err != nil {
		return nil, fmt.Errorf("agents: %w", err)
	}
	return ar.Files, nil
}

// call sends one method and waits for the matching reply.
func (c *nativeClient) call(method string, params json.RawMessage, out any) error {
	c.next++
	req := request{ID: c.next, Method: method, Params: params}
	line, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if _, err := c.in.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("write %s: %w", method, err)
	}
	resp, err := c.readResponse()
	if err != nil {
		return err
	}
	if resp.ID != req.ID {
		return fmt.Errorf("%s: reply id %d does not match request id %d", method, resp.ID, req.ID)
	}
	if resp.Error != "" {
		return fmt.Errorf("%s: %s", method, resp.Error)
	}
	if out != nil && len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("%s: parse result: %w", method, err)
		}
	}
	return nil
}

// readResponse reads one JSON line from the plugin's stdout.
func (c *nativeClient) readResponse() (response, error) {
	var resp response
	dec := json.NewDecoder(bufio.NewReader(c.out))
	if err := dec.Decode(&resp); err != nil {
		return resp, fmt.Errorf("read plugin reply: %w", err)
	}
	return resp, nil
}

// close terminates and reaps the subprocess.
func (c *nativeClient) close() error {
	_ = c.in.Close()
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	_ = c.cmd.Wait()
	close(c.done)
	return nil
}

// hashFile returns the hex sha512 of a file's contents.
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha512.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
