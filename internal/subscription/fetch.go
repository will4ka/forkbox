package subscription

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"forklient/internal/netdial"
)

const (
	maxBody    = 16 << 20
	fetchLimit = 30 * time.Second
	// DefaultUserAgent is sent when Fetcher.UserAgent is empty.
	DefaultUserAgent = "forklient/0.1.0 sing-box"
)

// UserInfo is the parsed Subscription-Userinfo response header.
type UserInfo struct {
	Upload   int64     `json:"upload"`
	Download int64     `json:"download"`
	Total    int64     `json:"total"`
	Expire   time.Time `json:"expire,omitempty"`
}

// Result is the outcome of one subscription fetch.
type Result struct {
	Nodes     []Node
	Warnings  []string
	Body      []byte
	Header    http.Header
	UserInfo  *UserInfo
	FetchedAt time.Time
	FromCache bool
}

// Fetcher downloads and parses subscriptions, caching the last good body.
type Fetcher struct {
	// Client performs the request (typically bound to the physical interface).
	Client *http.Client
	// Fallback retries connection failures only (never HTTP status errors).
	Fallback *http.Client
	// CacheDir holds <id>.body and <id>.json.
	CacheDir string
	// HWIDFile stores the generated device id for hwid "auto".
	HWIDFile string
	// UserAgent overrides DefaultUserAgent.
	UserAgent string
}

// Fetch downloads url, parses, filters and tags the nodes, then caches the
// body. On network, HTTP or parse failures it falls back to the cached copy.
func (f *Fetcher) Fetch(ctx context.Context, id, rawURL string, hwid string, include, exclude []string) (*Result, error) {
	body, hdr, ui, fetchedAt, err := f.download(ctx, rawURL, hwid)
	if err == nil {
		nodes, warns, perr := buildNodes(body, include, exclude)
		if perr == nil {
			res := &Result{
				Nodes:     nodes,
				Warnings:  warns,
				Body:      body,
				Header:    hdr,
				UserInfo:  ui,
				FetchedAt: fetchedAt,
			}
			if cerr := f.writeCache(id, body, ui, fetchedAt); cerr != nil {
				res.Warnings = append(res.Warnings, "cache write failed: "+cerr.Error())
			}
			return res, nil
		}
		err = perr
	}
	if cached, cerr := f.readCache(id, include, exclude); cerr == nil {
		cached.Warnings = append(cached.Warnings,
			fmt.Sprintf("subscription %s: using cached copy: %v", id, err))
		return cached, nil
	}
	return nil, err
}

func (f *Fetcher) download(ctx context.Context, rawURL, hwid string) ([]byte, http.Header, *UserInfo, time.Time, error) {
	if _, err := url.Parse(rawURL); err != nil {
		return nil, nil, nil, time.Time{}, fmt.Errorf("subscription: invalid url %s", RedactURL(rawURL))
	}
	hwidValue, err := f.hwidValue(hwid)
	if err != nil {
		return nil, nil, nil, time.Time{}, err
	}
	client := f.Client
	if client == nil {
		client = netdial.NewClient(netdial.Options{})
	}
	userAgent := f.UserAgent
	if userAgent == "" {
		userAgent = DefaultUserAgent
	}
	ctx, cancel := context.WithTimeout(ctx, fetchLimit)
	defer cancel()

	body, hdr, _, err := doRequest(ctx, client, rawURL, userAgent, hwidValue)
	if err != nil && f.Fallback != nil && isConnError(err) {
		body, hdr, _, err = doRequest(ctx, f.Fallback, rawURL, userAgent, hwidValue)
	}
	if err != nil {
		return nil, nil, nil, time.Time{}, fmt.Errorf("subscription: fetch %s: %v", RedactURL(rawURL), err)
	}
	return body, hdr, parseUserInfo(hdr), time.Now().UTC(), nil
}

// isConnError distinguishes dial/TLS failures from an HTTP status rejection.
func isConnError(err error) bool {
	var he *httpStatusError
	return !errors.As(err, &he)
}

type httpStatusError struct{ code int }

func (e *httpStatusError) Error() string { return fmt.Sprintf("unexpected HTTP status %d", e.code) }

func doRequest(ctx context.Context, client *http.Client, rawURL, userAgent, hwid string) ([]byte, http.Header, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("invalid request: %v", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	if hwid != "" {
		req.Header.Set("X-Hwid", hwid)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.Header, resp.StatusCode, &httpStatusError{code: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, resp.Header, resp.StatusCode, fmt.Errorf("read body: %v", err)
	}
	if len(body) > maxBody {
		return nil, resp.Header, resp.StatusCode, errors.New("response body exceeds 16 MiB")
	}
	return body, resp.Header, resp.StatusCode, nil
}

func buildNodes(body []byte, include, exclude []string) ([]Node, []string, error) {
	nodes, warnings, err := ParseBody(body)
	if err != nil {
		return nil, warnings, err
	}
	nodes, err = ApplyFilter(nodes, include, exclude)
	if err != nil {
		return nil, warnings, err
	}
	if len(nodes) == 0 {
		return nil, warnings, ErrNoNodes
	}
	AssignTags(nodes, map[string]bool{"direct": true, "block": true})
	return nodes, warnings, nil
}

func (f *Fetcher) hwidValue(hwid string) (string, error) {
	switch hwid {
	case "":
		return "", nil
	case "auto":
		if f.HWIDFile == "" {
			return "", errors.New("subscription: hwid auto requires HWIDFile")
		}
		if b, err := os.ReadFile(f.HWIDFile); err == nil {
			if s := strings.TrimSpace(string(b)); s != "" {
				return s, nil
			}
		}
		buf := make([]byte, 16)
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("subscription: generate hwid: %v", err)
		}
		s := hex.EncodeToString(buf)
		if err := os.MkdirAll(filepath.Dir(f.HWIDFile), 0o700); err != nil {
			return "", fmt.Errorf("subscription: create hwid dir: %v", err)
		}
		if err := os.WriteFile(f.HWIDFile, []byte(s), 0o600); err != nil {
			return "", fmt.Errorf("subscription: write hwid: %v", err)
		}
		return s, nil
	}
	return hwid, nil
}

func parseUserInfo(h http.Header) *UserInfo {
	v := h.Get("Subscription-Userinfo")
	if v == "" {
		return nil
	}
	ui := &UserInfo{}
	found := false
	for _, part := range strings.Split(v, ";") {
		key, val, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64)
		if err != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "upload":
			ui.Upload = n
		case "download":
			ui.Download = n
		case "total":
			ui.Total = n
		case "expire":
			ui.Expire = time.Unix(n, 0).UTC()
		}
		found = true
	}
	if !found {
		return nil
	}
	return ui
}

type cacheMeta struct {
	FetchedAt time.Time `json:"fetched_at"`
	UserInfo  *UserInfo `json:"userinfo,omitempty"`
}

func cacheID(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	s := strings.Trim(b.String(), ".")
	if s == "" {
		return "sub"
	}
	return s
}

func (f *Fetcher) writeCache(id string, body []byte, ui *UserInfo, fetchedAt time.Time) error {
	if f.CacheDir == "" {
		return nil
	}
	if err := os.MkdirAll(f.CacheDir, 0o700); err != nil {
		return fmt.Errorf("create cache dir: %v", err)
	}
	base := cacheID(id)
	meta, err := json.Marshal(cacheMeta{FetchedAt: fetchedAt, UserInfo: ui})
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(f.CacheDir, base+".body"), body); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(f.CacheDir, base+".json"), meta)
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func (f *Fetcher) readCache(id string, include, exclude []string) (*Result, error) {
	if f.CacheDir == "" {
		return nil, errors.New("subscription: no cache dir")
	}
	base := filepath.Join(f.CacheDir, cacheID(id))
	body, err := os.ReadFile(base + ".body")
	if err != nil {
		return nil, err
	}
	var meta cacheMeta
	if b, err := os.ReadFile(base + ".json"); err == nil {
		_ = json.Unmarshal(b, &meta)
	}
	nodes, warnings, err := buildNodes(body, include, exclude)
	if err != nil {
		return nil, err
	}
	return &Result{
		Nodes:     nodes,
		Warnings:  warnings,
		Body:      body,
		UserInfo:  meta.UserInfo,
		FetchedAt: meta.FetchedAt,
		FromCache: true,
	}, nil
}
