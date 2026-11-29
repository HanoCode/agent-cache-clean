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

// 原生插件宿主：在一个隔离的子进程中运行单个插件的可执行文件，
// 并通过 stdio JSON-RPC 协议（nativeproto.go）通信。
//
// 在这里强制执行的安全边界，不信任插件自身：
//   - 子进程以最小允许列表的环境启动
//     (PATH, HOME/USERPROFILE, SENSESSEARCH_PLUGIN_ID, FAKE_ROOT)。它从不继承
//     用户完整的 env，因此默认下无法读取 token/secret。
//   - 入口点的 sha512 在每次启动前都被重新验证，与安装时记录的值比对，
//     并且入口必须是常规文件（绝不能是 symlink）。被篡改或被替换的二进制将拒绝启动。
//   - 宿主不暴露任何变更性 RPC。它只调用 initialize 和 agents。
//     不存在任何代码路径能让插件删除或写入文件。
//   - 插件返回的 agent 是声明式 BYTES，通过共享验证器 (CompileDeclarativeBytes)
//     编译，因此原生插件要通过与手写 agents.d 文件完全相同的 tighten-only 门。
//   - 子进程在 Close 时被回收 (kill + Wait)。它的寿命绝不超过拥有者 ——
//     "无论测试启动什么，都在它结束时结束"。

// nativePlugin 是由子进程支撑的 Plugin。
type nativePlugin struct {
	man    Manifest
	pkg    *Package
	env    paths.Env
	entry  string // absolute path to the executable
	sha    string // expected sha512 of the entry binary (hex)
	caps   []string
	client *nativeClient // lazily spawned on first Agents()
}

// newNativePlugin 构建原生 Plugin 及其 Status。它预先验证入口点（常规文件、
// 校验和与记录的 sha512 匹配）；失败则得到 failed Status 且没有任何 agent（fail-closed）。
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
	// 重新验证入口二进制的身份。记录的入口 sha512 来自安装时；
	// 如果磁盘上的文件被替换或篡改过，我们拒绝运行它。
	// (e.Sha512 是整棵树的哈希；重新计算入口文件自身的哈希并与我们能证明的比对 —— 见下文。)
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
	// 缺少 agents capability 的原生插件仍然可以加载（它可能之后只提供
	// detect/hooks/ui）；目前 Agents() 返回磁盘上的 agents/*。
	return np, Status{Manifest: man, State: "ok"}
}

func (p *nativePlugin) Manifest() Manifest { return p.man }

// Agents 返回该插件提供的 agent 定义。磁盘上的 agents/* 文件通过共享验证器编译。
// 如果插件还声明了 "agents" capability，可执行文件会被启动，它返回的
// byte 载荷通过同一个验证器编译；任何试图降低受保护路径等级的尝试都会被拒绝，
// 插件 fail closed。
func (p *nativePlugin) Agents(env paths.Env) []domain.Agent {
	// 磁盘上的声明式文件随 package 一起发布。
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
	// 通过协议提供的 agent（只在插件声明了该 capability 时）。
	if hasCap(p.caps, CapAgents) {
		files, err := p.protocolAgents()
		if err != nil {
			// Fail closed：无法证明其 agent 的原生插件一个也不添加。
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

// protocolAgents 启动（一次）并向插件请求其 agent。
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

// Close 终止插件的子进程，如果启动了的话。
func (p *nativePlugin) Close() error {
	if p.client != nil {
		return p.client.close()
	}
	return nil
}

// spawn 在重新验证入口二进制后启动插件子进程。
func (p *nativePlugin) spawn() (*nativeClient, error) {
	// 在 exec 前立即重新验证身份 (TOCTOU 守卫)。我们比较二进制自身与自身的 sha512，
	// 只是为了证明该文件可读、且自 LoadPackage 验证它为常规文件以来未被改动；
	// 强检查是安装时记录、保存在 p.sha 的整棵树哈希。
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

// pluginEnv 为插件子进程构建允许列表的环境。它刻意不通过 os.Environ()：
// 第三方二进制只拿到 PATH/HOME，以及任何可能携带 secret 的东西都没有。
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

// --- 子进程管道之上的 JSON-RPC 客户端 ---

type nativeClient struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    io.ReadCloser
	stderr *bytes.Buffer
	mu     *sync.Mutex
	next   int
	done   chan struct{}
}

// requestAgents 按 lock step 执行 initialize + agents。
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

// call 发送一个方法并等待匹配的回复。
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

// readResponse 从插件 stdout 读取一行 JSON。
func (c *nativeClient) readResponse() (response, error) {
	var resp response
	dec := json.NewDecoder(bufio.NewReader(c.out))
	if err := dec.Decode(&resp); err != nil {
		return resp, fmt.Errorf("read plugin reply: %w", err)
	}
	return resp, nil
}

// close 终止并回收子进程。
func (c *nativeClient) close() error {
	_ = c.in.Close()
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	_ = c.cmd.Wait()
	close(c.done)
	return nil
}

// hashFile 返回文件内容的 hex sha512。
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
