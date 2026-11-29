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

// The plugin market: the plugins SenseScrub offers, from a registry.json kept
// by the market repo, with a copy built in for when the network can't be
// reached. Modeled on magpie's internal/plugin/market.go.
//
// A market listing is an OFFER only. Nothing here installs a plugin on its own;
// installation is a separate, explicit `plugins install` the user runs.

// DefaultMarketURL is where the market listing is kept. SENSESSEARCH_MARKET_URL
// moves it; setting it to "off" keeps to the built-in copy and touches no network.
const DefaultMarketURL = "https://raw.githubusercontent.com/HanoCode/agent-cache-clean-market/main/registry.json"

//go:embed market.json
var builtinMarket []byte

// Download describes one artifact of a listing: where to fetch it and the
// sha512 (hex) it must match. A listing without a pinned Sha512 is refused at
// install time — we never install an artifact we can't verify.
type Download struct {
	URL    string `json:"url"`
	Sha512 string `json:"sha512"`
	Size   int64  `json:"size,omitempty"`
}

// Listing is one plugin the market offers.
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

// MarketIndex is the parsed registry.json.
type MarketIndex struct {
	Plugins []Listing `json:"plugins"`
}

// LoadBuiltinMarket returns the market listing built into the binary. It is the
// offline fallback: what the tool offers when the network is unreachable, when
// SENSESSEARCH_MARKET_URL=off, or before a first successful fetch.
func LoadBuiltinMarket() MarketIndex {
	var idx MarketIndex
	if err := json.Unmarshal(builtinMarket, &idx); err != nil {
		// The embedded copy is compiled in and must always parse; an error here
		// is a build bug, so we surface it rather than serve an empty market.
		panic(fmt.Sprintf("builtin market.json is invalid: %v", err))
	}
	return idx
}

// marketURL returns the registry URL, honoring SENSESSEARCH_MARKET_URL. "off"
// (or "builtin") means: use only the built-in copy, never the network.
func marketURL(env paths.Env) string {
	if v := env.Getenv("SENSESSEARCH_MARKET_URL"); v != "" {
		return v
	}
	return DefaultMarketURL
}

// FetchMarket returns the current market listing. It fetches registry.json over
// the network ONLY when this is called (the explicit `market refresh` / `update`
// path). On any error it falls back to the built-in copy and reports ok=false,
// so a market fetch that fails never breaks a user's command — it just offers
// the last known set.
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

// fetchAndCacheMarket fetches the registry and, on success, caches it under the
// cache dir as a second fallback for later offline runs.
func fetchAndCacheMarket(ctx context.Context, env paths.Env, c *netfetch.Client, url string) (MarketIndex, error) {
	b, err := c.Get(ctx, url)
	if err != nil {
		// Fall back to the cached copy from a previous successful fetch.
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

// cachedMarketPath is where the last successful registry fetch is kept.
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

// cacheMarket writes the registry through temp+rename so a partial write is
// never read as a whole one.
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

// CachedMarket returns the last successfully fetched registry, if any. `market
// list` prefers it over the built-in copy so a user who refreshed sees the
// current set offline.
func CachedMarket(env paths.Env) (MarketIndex, bool) {
	return readCachedMarket(env)
}

// Get returns one listing by id.
func (m MarketIndex) Get(id string) (Listing, bool) {
	for _, l := range m.Plugins {
		if l.ID == id {
			return l, true
		}
	}
	return Listing{}, false
}

// DownloadFor resolves the artifact to fetch for the running platform,
// preferring a platform-specific download over a "universal" one.
func (l Listing) DownloadFor(goos, goarch string) (Download, bool) {
	if d, ok := l.Download[platformKey(goos, goarch)]; ok {
		return d, true
	}
	if d, ok := l.Download["universal"]; ok {
		return d, true
	}
	return Download{}, false
}
