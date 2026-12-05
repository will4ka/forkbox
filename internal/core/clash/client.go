// Package clash is a minimal client of the sing-box family clash API
// (TCP controller + bearer secret). Everything is polling based: no
// websocket, std library only.
package clash

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrUnavailable reports that the core API could not be reached at all
// (refused connection, timeout, transport failure). Callers use it to tell
// "core is down" from "core rejected the request".
var ErrUnavailable = errors.New("clash api unavailable")

// DefaultTimeout bounds a single request; Delay adds its own budget.
const DefaultTimeout = 10 * time.Second

// APIError is a non-2xx answer of the API.
type APIError struct {
	Status  int    // HTTP status code
	Message string // message field of the clash error body
}

func (e *APIError) Error() string {
	return fmt.Sprintf("clash api: %s (status %d)", e.Message, e.Status)
}

// Client talks to one running core.
type Client struct {
	base   string
	secret string
	http   *http.Client
}

// New returns a client for the clash API at base (e.g.
// "http://127.0.0.1:2090"). An empty secret means no Authorization header.
func New(base, secret string) *Client {
	return &Client{
		base:   strings.TrimRight(base, "/"),
		secret: secret,
		http:   &http.Client{Timeout: DefaultTimeout},
	}
}

// do performs one request and decodes a 200 answer into out (nil to skip).
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("clash api: encode body: %w", err)
		}
		rdr = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rdr)
	if err != nil {
		return fmt.Errorf("clash api: request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return apiError(resp)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		io.Copy(io.Discard, resp.Body) //nolint:errcheck // draining keeps keep-alive
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return nil // empty body is a valid zero answer
		}
		return fmt.Errorf("clash api: decode %s %s: %w", method, path, err)
	}
	return nil
}

// apiError builds an *APIError from a non-2xx response. Both clash shapes are
// accepted: {"message": "..."} and {"error": {"message": "..."}}.
func apiError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	e := &APIError{Status: resp.StatusCode}
	var eb struct {
		Message string `json:"message"`
		Error   *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &eb) == nil {
		switch {
		case eb.Message != "":
			e.Message = eb.Message
		case eb.Error != nil && eb.Error.Message != "":
			e.Message = eb.Error.Message
		}
	}
	if e.Message == "" {
		e.Message = strings.TrimSpace(string(raw))
	}
	if e.Message == "" {
		e.Message = http.StatusText(resp.StatusCode)
	}
	return e
}

// esc escapes one path segment (proxy tag or connection id) including "/".
func esc(s string) string { return url.PathEscape(s) }

// Version returns the core version string.
func (c *Client) Version(ctx context.Context) (string, error) {
	var v struct {
		Version string `json:"version"`
	}
	if err := c.do(ctx, http.MethodGet, "/version", nil, &v); err != nil {
		return "", err
	}
	return v.Version, nil
}

// DelayHistory is one recorded delay probe.
type DelayHistory struct {
	Time  time.Time `json:"time"`
	Delay uint32    `json:"delay"`
}

// Proxy is an outbound or a group as reported by /proxies.
type Proxy struct {
	Name    string         `json:"name"`
	Type    string         `json:"type"`
	UDP     bool           `json:"udp"`
	Now     string         `json:"now,omitempty"`
	All     []string       `json:"all,omitempty"`
	History []DelayHistory `json:"history"`
}

// Proxies returns the proxy table keyed by tag.
func (c *Client) Proxies(ctx context.Context) (map[string]Proxy, error) {
	var v struct {
		Proxies map[string]Proxy `json:"proxies"`
	}
	if err := c.do(ctx, http.MethodGet, "/proxies", nil, &v); err != nil {
		return nil, err
	}
	return v.Proxies, nil
}

// delayBudget is how long the HTTP request may take for a probe with the given
// core-side timeout: the core answers (or fails) at timeout, plus slack.
func delayBudget(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return timeout + 5*time.Second
}

// Delay probes tag through the core and returns the delay in milliseconds.
func (c *Client) Delay(ctx context.Context, tag, testURL string, timeout time.Duration) (int, error) {
	ms := int64(5000)
	if timeout > 0 {
		ms = timeout.Milliseconds()
	}
	q := url.Values{}
	q.Set("url", testURL)
	q.Set("timeout", strconv.FormatInt(ms, 10))

	ctx, cancel := context.WithTimeout(ctx, delayBudget(timeout))
	defer cancel()

	var v struct {
		Delay int `json:"delay"`
		// Message is present on a failed probe with a 200 answer in some
		// builds; a real delay of 0 also means "no answer".
		Message string `json:"message"`
	}
	if err := c.do(ctx, http.MethodGet, "/proxies/"+esc(tag)+"/delay?"+q.Encode(), nil, &v); err != nil {
		return 0, err
	}
	if v.Message != "" {
		return 0, &APIError{Status: http.StatusOK, Message: v.Message}
	}
	return v.Delay, nil
}

// UrlTest is Delay under the name used by the UI.
func (c *Client) UrlTest(ctx context.Context, tag, testURL string, timeout time.Duration) (int, error) {
	return c.Delay(ctx, tag, testURL, timeout)
}

// Select sets the now node of a selector group.
func (c *Client) Select(ctx context.Context, group, tag string) error {
	body := struct {
		Name string `json:"name"`
	}{Name: tag}
	return c.do(ctx, http.MethodPut, "/proxies/"+esc(group), body, nil)
}

// ConnMeta is the metadata block of a connection.
type ConnMeta struct {
	Network         string `json:"network"`
	Type            string `json:"type"`
	SourceIP        string `json:"sourceIP"`
	DestinationIP   string `json:"destinationIP"`
	SourcePort      string `json:"sourcePort"`
	DestinationPort string `json:"destinationPort"`
	Host            string `json:"host"`
	// sing-box reports the executable path as processPath.
	Process string `json:"processPath"`
}

// Connection is one active connection as reported by /connections.
type Connection struct {
	ID       string    `json:"id"`
	Metadata ConnMeta  `json:"metadata"`
	Upload   int64     `json:"upload"`
	Download int64     `json:"download"`
	Start    time.Time `json:"start"`
	Chains   []string  `json:"chains"`
}

// ConnectionsInfo is the /connections payload.
type ConnectionsInfo struct {
	DownloadTotal int64        `json:"downloadTotal"`
	UploadTotal   int64        `json:"uploadTotal"`
	Connections   []Connection `json:"connections"`
}

// Connections returns active connections and totals since start.
func (c *Client) Connections(ctx context.Context) (*ConnectionsInfo, error) {
	var v ConnectionsInfo
	if err := c.do(ctx, http.MethodGet, "/connections", nil, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

// CloseConnection closes one connection by id.
func (c *Client) CloseConnection(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/connections/"+esc(id), nil, nil)
}

// CloseAll closes every active connection.
func (c *Client) CloseAll(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/connections", nil, nil)
}
