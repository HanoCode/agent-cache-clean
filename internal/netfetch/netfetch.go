// Package netfetch is the single place SenseScrub performs network I/O.
//
// It exists to make "the tool never phones home" auditable in one file: every
// request is a plain GET of a fixed URL, with no request body, no query
// parameters, no credentials, and no cookies. There is no code path here that
// could transmit a scanned file path, a file name, or file contents — the only
// thing a caller passes is a URL string. A guard test
// (TestNoNetworkOutsideFetch) asserts no other package imports net/http.
//
// It is a leaf package: it depends only on the standard library. Callers in
// internal/plugin invoke it ONLY on the explicit command path
// (plugins install / update / market refresh). The read-only commands (scan,
// plan, agents, schema, plugins list) and the native plugin host never import
// netfetch.
package netfetch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// DefaultMaxBytes caps a single response body so a hostile or misbehaving
// registry cannot exhaust memory.
const DefaultMaxBytes int64 = 32 << 20 // 32 MiB

// requestTimeout bounds one request. A hung server must not hang a user's CLI.
const requestTimeout = 15 * time.Second

// Client fetches plugin packages and marketplace listings.
type Client struct {
	// HTTP is the underlying transport. Tests inject an *http.Client built
	// around an httptest server so no test ever reaches the real network.
	HTTP *http.Client
	max  int64
}

// New returns a Client with a production transport and a DefaultMaxBytes cap.
func New() *Client {
	return &Client{
		HTTP: &http.Client{Timeout: requestTimeout},
		max:  DefaultMaxBytes,
	}
}

// MaxBytes sets the response-size cap and returns the client for chaining.
func (c *Client) MaxBytes(n int64) *Client {
	if n > 0 {
		c.max = n
	}
	return c
}

// Get fetches url with a plain GET and returns the body, up to the client's
// size cap. It sends no body, no query string, no auth header and no cookies —
// the URL is the only caller-supplied value, which is what keeps scanned data
// from ever reaching the wire.
func (c *Client) Get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	// Deliberately no req.Body, no req.URL.RawQuery, no req.SetCookie, and no
	// Authorization header are set — see the package comment.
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

// GetJSON fetches url and unmarshals the body into v.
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
