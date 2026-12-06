package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
)

// BaseURL is the logical origin of the Control API; the transport always
// dials the unix socket.
const BaseURL = "http://forkbox"

// APIError is a non-2xx response of the Control API.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("api: %d %s", e.Status, e.Message)
	}
	return fmt.Sprintf("api: %d %s: %s", e.Status, e.Code, e.Message)
}

// newAPIError builds an APIError from a response status and body.
func newAPIError(status int, body []byte) *APIError {
	e := &APIError{Status: status, Message: http.StatusText(status)}
	var env errorEnvelope
	if err := json.Unmarshal(body, &env); err == nil {
		if env.Error.Code != "" {
			e.Code = env.Error.Code
			e.Message = env.Error.Message
		}
	}
	return e
}

// Client talks to the Control API over a unix socket.
type Client struct {
	socketPath string
	http       *http.Client
}

// NewClient returns a client bound to the given socket path.
func NewClient(socketPath string) *Client {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		},
		DisableCompression: true,
		MaxIdleConns:       16,
	}
	return &Client{socketPath: socketPath, http: &http.Client{Transport: tr}}
}

// Do performs one request. A non-nil in is sent as the JSON body; a non-nil
// out receives the JSON response (skipped for 204 or empty bodies).
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	return c.DoWith(ctx, method, path, nil, in, out)
}

// DoWith is Do with extra request headers, for example If-Match for the
// conditional save of a profile document.
func (c *Client) DoWith(ctx context.Context, method, path string, headers map[string]string, in, out any) error {
	var body io.Reader
	if in != nil {
		buf, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("api: encode request: %w", err)
		}
		body = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, BaseURL+path, body)
	if err != nil {
		return fmt.Errorf("api: build request: %w", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("api: request %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return newAPIError(resp.StatusCode, data)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		if err == io.EOF {
			return nil
		}
		return fmt.Errorf("api: decode response %s %s: %w", method, path, err)
	}
	return nil
}

// escapePath escapes a dynamic path segment.
func escapePath(v string) string { return url.PathEscape(v) }

// Get performs a GET and decodes the response into T.
func Get[T any](ctx context.Context, c *Client, path string) (T, error) {
	var out T
	err := c.Do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// Post performs a POST with an optional body and decodes the response into T.
func Post[T any](ctx context.Context, c *Client, path string, body any) (T, error) {
	var out T
	err := c.Do(ctx, http.MethodPost, path, body, &out)
	return out, err
}

// Put performs a PUT with an optional body and decodes the response into T.
func Put[T any](ctx context.Context, c *Client, path string, body any) (T, error) {
	var out T
	err := c.Do(ctx, http.MethodPut, path, body, &out)
	return out, err
}

// Delete performs a DELETE and decodes the response into T.
func Delete[T any](ctx context.Context, c *Client, path string) (T, error) {
	var out T
	err := c.Do(ctx, http.MethodDelete, path, nil, &out)
	return out, err
}

// PutCustomCore saves a user-defined core definition.
func (c *Client) PutCustomCore(ctx context.Context, def CustomCoreDef) (CoreInfo, error) {
	return Put[CoreInfo](ctx, c, PathCoresCustom, def)
}

// DeleteCustomCore removes a user-defined core definition and its binary.
func (c *Client) DeleteCustomCore(ctx context.Context, name string) error {
	_, err := Delete[struct{}](ctx, c, fmt.Sprintf(PathCoreCustom, escapePath(name)))
	return err
}
