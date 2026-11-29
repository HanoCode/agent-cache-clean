// Package netfetch 是 SenseScrub 执行网络 I/O 的唯一入口。
//
// 它的存在是为了把"本工具永不主动联网"这件事集中在一个文件里便于审计：每个
// 请求都是对一个固定 URL 的普通 GET，不带请求体、不带查询参数、不带凭据、
// 也不带 cookie。这里不存在任何可能传输被扫描文件路径、文件名或文件内容的
// 代码路径——调用方唯一传入的东西就是一个 URL 字符串。守卫测试
// (TestNoNetworkOutsideFetch) 断言没有其他包导入 net/http。
//
// 它是一个叶子包：仅依赖标准库。internal/plugin 中的调用方只在显式命令路径上
// 调用它（plugins install / update / market refresh）。只读命令（scan、
// plan、agents、schema、plugins list）以及原生插件宿主从不导入 netfetch。
package netfetch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// DefaultMaxBytes 限制单个响应体的大小，使恶意或行为异常的 registry 无法耗尽内存。
const DefaultMaxBytes int64 = 32 << 20 // 32 MiB

// requestTimeout 限定单个请求的时长。挂起的服务器绝不能挂住用户的 CLI。
const requestTimeout = 15 * time.Second

// Client 获取插件包与 marketplace 列表。
type Client struct {
	// HTTP 是底层传输。测试注入一个围绕 httptest server 构建的 *http.Client，
	// 因此任何测试都不会触达真实网络。
	HTTP *http.Client
	max  int64
}

// New 返回一个带有生产级 transport 和 DefaultMaxBytes 上限的 Client。
func New() *Client {
	return &Client{
		HTTP: &http.Client{Timeout: requestTimeout},
		max:  DefaultMaxBytes,
	}
}

// MaxBytes 设置响应大小上限，并返回该 client 以便链式调用。
func (c *Client) MaxBytes(n int64) *Client {
	if n > 0 {
		c.max = n
	}
	return c
}

// Get 以普通 GET 获取 url，并返回响应体，最多到 client 的大小上限。它不发送
// 请求体、查询字符串、认证头，也不发送 cookie——URL 是唯一由调用方提供的值，
// 这正是被扫描数据永远不会被发送到网络上的原因。
func (c *Client) Get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	// 刻意不设置 req.Body、req.URL.RawQuery、req.SetCookie 以及
	// Authorization 头——参见包注释。
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get %s: status %d", url, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, c.max+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", url, err)
	}
	if int64(len(b)) > c.max {
		return nil, fmt.Errorf("get %s: response exceeds %d bytes", url, c.max)
	}
	return b, nil
}

// GetJSON 获取 url 并将响应体反序列化到 v 中。
func (c *Client) GetJSON(ctx context.Context, url string, v any) error {
	b, err := c.Get(ctx, url)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("parse %s: %w", url, err)
	}
	return nil
}
