package subscription

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const fetchBody = "vless://11111111-1111-1111-1111-111111111111@a.example.com:443?security=tls&sni=a.example.com#NodeA\n" +
	"vless://22222222-2222-2222-2222-222222222222@b.example.com:443?security=tls&sni=b.example.com#NodeB\n"

type headers struct {
	ua, accept, hwid string
}

func newServer(t *testing.T, h *headers, status *int32, body string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ua = r.Header.Get("User-Agent")
		h.accept = r.Header.Get("Accept")
		h.hwid = r.Header.Get("X-Hwid")
		if status != nil && atomic.LoadInt32(status) != 0 {
			w.WriteHeader(int(atomic.LoadInt32(status)))
			return
		}
		w.Header().Set("Subscription-Userinfo", "upload=10; download=20; total=1000; expire=1700000000")
		io.WriteString(w, body)
	}))
}

func TestFetchSuccess(t *testing.T) {
	var h headers
	srv := newServer(t, &h, nil, fetchBody)
	defer srv.Close()
	dir := t.TempDir()
	f := &Fetcher{CacheDir: dir, HWIDFile: filepath.Join(dir, "hwid")}
	res, err := f.Fetch(context.Background(), "sub1", srv.URL, "auto", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.FromCache || len(res.Nodes) != 2 {
		t.Fatalf("from_cache=%v nodes=%d", res.FromCache, len(res.Nodes))
	}
	if res.Nodes[0].Tag != "NodeA" || res.Nodes[1].Tag != "NodeB" {
		t.Fatalf("tags: %q %q", res.Nodes[0].Tag, res.Nodes[1].Tag)
	}
	if h.ua != DefaultUserAgent || h.accept != "*/*" {
		t.Fatalf("headers: %+v", h)
	}
	if len(h.hwid) != 32 || strings.Trim(h.hwid, "0123456789abcdef") != "" {
		t.Fatalf("hwid auto = %q, want 32 hex chars", h.hwid)
	}
	info, err := os.Stat(filepath.Join(dir, "hwid"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("hwid file mode = %v", info.Mode().Perm())
	}
	if res.UserInfo == nil || res.UserInfo.Upload != 10 || res.UserInfo.Total != 1000 || res.UserInfo.Expire.Unix() != 1700000000 {
		t.Fatalf("userinfo: %+v", res.UserInfo)
	}
	for _, name := range []string{"sub1.body", "sub1.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("cache file %s: %v", name, err)
		}
	}
	if res.FetchedAt.IsZero() {
		t.Fatal("fetched_at not set")
	}
}

func TestFetchHwidVariants(t *testing.T) {
	var h headers
	srv := newServer(t, &h, nil, fetchBody)
	defer srv.Close()
	dir := t.TempDir()
	f := &Fetcher{CacheDir: dir, HWIDFile: filepath.Join(dir, "hwid")}
	if _, err := f.Fetch(context.Background(), "s1", srv.URL, "auto", nil, nil); err != nil {
		t.Fatal(err)
	}
	first := h.hwid
	if _, err := f.Fetch(context.Background(), "s1", srv.URL, "auto", nil, nil); err != nil {
		t.Fatal(err)
	}
	if h.hwid != first {
		t.Fatalf("hwid not stable: %q != %q", h.hwid, first)
	}
	if _, err := f.Fetch(context.Background(), "s2", srv.URL, "device-42", nil, nil); err != nil {
		t.Fatal(err)
	}
	if h.hwid != "device-42" {
		t.Fatalf("literal hwid = %q", h.hwid)
	}
	if _, err := f.Fetch(context.Background(), "s3", srv.URL, "", nil, nil); err != nil {
		t.Fatal(err)
	}
	if h.hwid != "" {
		t.Fatalf("empty hwid must not be sent, got %q", h.hwid)
	}
}

func TestFetchCacheOnHTTPError(t *testing.T) {
	var h headers
	var status int32
	srv := newServer(t, &h, &status, fetchBody)
	defer srv.Close()
	dir := t.TempDir()
	f := &Fetcher{CacheDir: dir}
	if _, err := f.Fetch(context.Background(), "sub1", srv.URL, "", nil, nil); err != nil {
		t.Fatal(err)
	}
	atomic.StoreInt32(&status, http.StatusInternalServerError)
	res, err := f.Fetch(context.Background(), "sub1", srv.URL, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.FromCache || len(res.Nodes) != 2 {
		t.Fatalf("from_cache=%v nodes=%d", res.FromCache, len(res.Nodes))
	}
	if len(res.Warnings) == 0 {
		t.Fatal("expected cache warning")
	}
	if strings.Contains(res.Warnings[0], "?") {
		t.Fatalf("warning leaks url query: %q", res.Warnings[0])
	}
}

func TestFetchNoCacheError(t *testing.T) {
	var h headers
	var status int32 = http.StatusBadGateway
	srv := newServer(t, &h, &status, fetchBody)
	defer srv.Close()
	f := &Fetcher{CacheDir: t.TempDir()}
	_, err := f.Fetch(context.Background(), "sub1", srv.URL, "", nil, nil)
	if err == nil {
		t.Fatal("expected error without cache")
	}
	if strings.Contains(err.Error(), "?") || strings.Contains(err.Error(), "token") {
		t.Fatalf("error leaks url details: %v", err)
	}
	if !strings.Contains(err.Error(), "/…") {
		t.Fatalf("error should carry redacted url: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFetchFallbackOnConnError(t *testing.T) {
	var h headers
	srv := newServer(t, &h, nil, fetchBody)
	defer srv.Close()
	broken := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("dial tcp: connection refused")
	})}
	f := &Fetcher{Client: broken, Fallback: http.DefaultClient, CacheDir: t.TempDir()}
	res, err := f.Fetch(context.Background(), "sub1", srv.URL, "x", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Nodes) != 2 {
		t.Fatalf("fallback nodes=%d", len(res.Nodes))
	}
}

func TestFetchStatusSkipsFallback(t *testing.T) {
	var h headers
	var status int32 = http.StatusInternalServerError
	srv := newServer(t, &h, &status, fetchBody)
	defer srv.Close()
	var calls int32
	fallback := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		atomic.AddInt32(&calls, 1)
		return http.DefaultTransport.RoundTrip(r)
	})}
	f := &Fetcher{Fallback: fallback, CacheDir: t.TempDir()}
	if _, err := f.Fetch(context.Background(), "sub1", srv.URL, "", nil, nil); err == nil {
		t.Fatal("expected error")
	}
	if atomic.LoadInt32(&calls) != 0 {
		t.Fatal("HTTP status error must not use the fallback client")
	}
}

func TestFetchFilterAndInclude(t *testing.T) {
	var h headers
	srv := newServer(t, &h, nil, fetchBody)
	defer srv.Close()
	f := &Fetcher{CacheDir: t.TempDir()}
	res, err := f.Fetch(context.Background(), "sub1", srv.URL, "", []string{"NodeA"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Nodes) != 1 || res.Nodes[0].Tag != "NodeA" {
		t.Fatalf("filtered nodes: %+v", res.Nodes)
	}
}
