package plugin

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/HanoCode/agent-cache-clean/internal/netfetch"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// 插件市场：SenseScrub 提供的插件，来自市场仓库保存的一份 registry.json，
// 当网络不可达时使用内建的副本。参照 magpie 的 internal/plugin/market.go。
//
// 市场列表只是一个 OFFER。这里没有任何东西会自己安装插件；
// 安装是用户运行的独立、显式的 `plugins install`。

// DefaultMarketURL 是市场列表保存的位置。SENSESSEARCH_MARKET_URL 会移动它；
// 设为 "off" 则只使用内建副本，不触碰网络。
const DefaultMarketURL = "https://raw.githubusercontent.com/HanoCode/agent-cache-clean-market/main/registry.json"

//go:embed market.json
var builtinMarket []byte

// Download 描述列表中的一个工件：从哪里获取它，以及它必须匹配的 sha512（hex）。
// 没有固定 Sha512 的列表会在安装时被拒绝 —— 我们绝不安装无法验证的工件。
type Download struct {
	URL    string `json:"url"`
	Sha512 string `json:"sha512"`
	Size   int64  `json:"size,omitempty"`
}

// Listing 是市场提供的一个插件。
type Listing struct {
	ID       string              `json:"id"`
	Name     string              `json:"name"`
	Version  string              `json:"version"`
	Kind     string              `json:"kind"`              // declarative | native
	Summary  map[string]string   `json:"summary,omitempty"` // by language: en, zh
	Author   string              `json:"author,omitempty"`
	License  string              `json:"license,omitempty"`
	Download map[string]Download `json:"download"` // key "universal", or "<GOOS>_<GOARCH>"
}

// MarketIndex 是解析后的 registry.json。
type MarketIndex struct {
	Plugins []Listing `json:"plugins"`
}

// LoadBuiltinMarket 返回内建到二进制中的市场列表。它是离线回退：在网络不可达时、
// SENSESSEARCH_MARKET_URL=off 时、或第一次成功 fetch 之前，工具提供的内容。
func LoadBuiltinMarket() MarketIndex {
	var idx MarketIndex
	if err := json.Unmarshal(builtinMarket, &idx); err != nil {
		// 内嵌副本被编译进去且必须总能解析；这里的错误是构建 bug，
		// 因此我们呈现它而不是服务一个空市场。
		panic(fmt.Sprintf("builtin market.json is invalid: %v", err))
	}
	return idx
}

// marketURL 返回 registry URL，遵守 SENSESSEARCH_MARKET_URL。"off"
// （或 "builtin"）表示：只用内建副本，绝不用网络。
func marketURL(env paths.Env) string {
	if v := env.Getenv("SENSESSEARCH_MARKET_URL"); v != "" {
		return v
	}
	return DefaultMarketURL
}

// FetchMarket 返回当前市场列表。只有在本方法被调用时（显式的 `market refresh` / `update`
// 路径）它才会通过网络获取 registry.json。任何错误下它都回退到内建副本并报告 ok=false，
// 因此一次失败的市场 fetch 绝不会破坏用户的命令 —— 它只是提供最后已知的一组。
func FetchMarket(ctx context.Context, env paths.Env, c *netfetch.Client) (MarketIndex, bool) {
	url := marketURL(env)
	if url == "off" || url == "builtin" {
		return LoadBuiltinMarket(), false
	}
	idx, err := fetchAndCacheMarket(ctx, env, c, url)
	if err != nil {
		return LoadBuiltinMarket(), false
	}
	return idx, true
}

// fetchAndCacheMarket 获取 registry，并在成功时把它缓存到 cache 目录下，
// 作为后续离线运行的第二层回退。
func fetchAndCacheMarket(ctx context.Context, env paths.Env, c *netfetch.Client, url string) (MarketIndex, error) {
	b, err := c.Get(ctx, url)
	if err != nil {
		// 回退到之前一次成功 fetch 缓存的副本。
		if cached, ok := readCachedMarket(env); ok {
			return cached, nil
		}
		return MarketIndex{}, err
	}
	var idx MarketIndex
	if err := json.Unmarshal(b, &idx); err != nil {
		if cached, ok := readCachedMarket(env); ok {
			return cached, nil
		}
		return MarketIndex{}, fmt.Errorf("parse registry: %w", err)
	}
	cacheMarket(env, b)
	return idx, nil
}

// cachedMarketPath 是最后一次成功的 registry fetch 保存的位置。
func cachedMarketPath(env paths.Env) string {
	return filepath.Join(env.Cache(), "sensesearch", "market", "registry.json")
}

func readCachedMarket(env paths.Env) (MarketIndex, bool) {
	b, err := os.ReadFile(cachedMarketPath(env))
	if err != nil {
		return MarketIndex{}, false
	}
	var idx MarketIndex
	if err := json.Unmarshal(b, &idx); err != nil {
		return MarketIndex{}, false
	}
	return idx, true
}

// cacheMarket 通过 temp+rename 写 registry，因此一次部分写入绝不会被当作完整写入读取。
func cacheMarket(env paths.Env, b []byte) {
	p := cachedMarketPath(env)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), "registry.json.*")
	if err != nil {
		return
	}
	name := tmp.Name()
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(name, p)
	}
	if werr != nil {
		os.Remove(name)
	}
}

// CachedMarket 返回最后一次成功获取的 registry（如果有的话）。`market list` 优先使用它
// 而不是内建副本，使刷新过的用户在离线时看到当前的一组。
func CachedMarket(env paths.Env) (MarketIndex, bool) {
	return readCachedMarket(env)
}

// Get 按 id 返回一个列表项。
func (m MarketIndex) Get(id string) (Listing, bool) {
	for _, l := range m.Plugins {
		if l.ID == id {
			return l, true
		}
	}
	return Listing{}, false
}

// DownloadFor 为运行平台解析要获取的工件，优先选择平台特定的下载，而不是 "universal"。
func (l Listing) DownloadFor(goos, goarch string) (Download, bool) {
	if d, ok := l.Download[platformKey(goos, goarch)]; ok {
		return d, true
	}
	if d, ok := l.Download["universal"]; ok {
		return d, true
	}
	return Download{}, false
}
