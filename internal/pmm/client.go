// Package pmm is a thin client for a Percona Monitoring and Management (PMM)
// server. PMM proxies a VictoriaMetrics/Prometheus-compatible API under
// /prometheus, which dbctl uses as an optional enrichment source for the
// performance advisor. The client is deliberately small and defensive: every
// method has a short timeout and PMM being unreachable must never break callers.
package pmm

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Config holds connection settings for a PMM server.
type Config struct {
	Address       string // e.g. "pmm.ecoex.ir" or "https://pmm.ecoex.ir"
	Username      string // typically "admin"
	Password      string // decrypted in-memory only
	TLSSkipVerify bool
	// PrometheusPath overrides the metrics API mount; defaults to "/prometheus".
	PrometheusPath string
}

// Client talks to a PMM server's metrics API.
type Client struct {
	base     *url.URL
	promPath string
	user     string
	pass     string
	http     *http.Client
}

// New builds a Client from cfg. The address may omit the scheme (https assumed).
func New(cfg Config) (*Client, error) {
	addr := strings.TrimSpace(cfg.Address)
	if addr == "" {
		return nil, fmt.Errorf("pmm: address is empty")
	}
	if !strings.Contains(addr, "://") {
		addr = "https://" + addr
	}
	u, err := url.Parse(addr)
	if err != nil {
		return nil, fmt.Errorf("pmm: invalid address %q: %w", cfg.Address, err)
	}
	promPath := cfg.PrometheusPath
	if promPath == "" {
		promPath = "/prometheus"
	}

	transport := &http.Transport{}
	if cfg.TLSSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // #nosec G402 -- operator opt-in for self-signed PMM endpoints.
	}
	return &Client{
		base:     u,
		promPath: strings.TrimRight(promPath, "/"),
		user:     cfg.Username,
		pass:     cfg.Password,
		http:     &http.Client{Timeout: 10 * time.Second, Transport: transport},
	}, nil
}

// TestConnection verifies the server is reachable and authentication works by
// issuing the trivial PromQL query `up`.
func (c *Client) TestConnection(ctx context.Context) error {
	_, err := c.QueryInstant(ctx, "up")
	return err
}

// promResponse models the subset of the Prometheus query API we consume.
type promResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Value  []interface{}     `json:"value"` // [ <ts float>, "<value string>" ]
		} `json:"result"`
	} `json:"data"`
	ErrorType string `json:"errorType"`
	Error     string `json:"error"`
}

// QueryInstant runs an instant PromQL query and returns the first sample value.
// The bool is false when the query succeeded but returned no samples.
func (c *Client) QueryInstant(ctx context.Context, promQL string) (float64, error) {
	endpoint := c.base.JoinPath(c.promPath, "api", "v1", "query")
	q := endpoint.Query()
	q.Set("query", promQL)
	endpoint.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return 0, err
	}
	if c.user != "" || c.pass != "" {
		req.SetBasicAuth(c.user, c.pass)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("pmm: request failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized {
		return 0, fmt.Errorf("pmm: authentication failed (401) — check username/password")
	}

	// Prometheus/VictoriaMetrics report query errors as 4xx with a JSON body that
	// carries the real reason — surface it rather than a bare status code.
	var pr promResponse
	jsonErr := json.Unmarshal(body, &pr)
	if resp.StatusCode != http.StatusOK {
		if jsonErr == nil && pr.Error != "" {
			return 0, fmt.Errorf("pmm: query rejected (%d): %s", resp.StatusCode, pr.Error)
		}
		return 0, fmt.Errorf("pmm: unexpected status %d: %s", resp.StatusCode, snippet(body))
	}
	if jsonErr != nil {
		return 0, fmt.Errorf("pmm: decode response: %w", jsonErr)
	}
	if pr.Status != "success" {
		return 0, fmt.Errorf("pmm: query error: %s", pr.Error)
	}
	if len(pr.Data.Result) == 0 || len(pr.Data.Result[0].Value) < 2 {
		return 0, errNoData
	}
	raw, ok := pr.Data.Result[0].Value[1].(string)
	if !ok {
		return 0, errNoData
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("pmm: parse value %q: %w", raw, err)
	}
	return v, nil
}

// snippet returns a short, single-line preview of a response body for error messages.
func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// errNoData signals a successful query with no samples; callers treat it as "metric unavailable".
var errNoData = fmt.Errorf("pmm: no data")

// IsNoData reports whether err means the query returned no samples.
func IsNoData(err error) bool { return err == errNoData }
