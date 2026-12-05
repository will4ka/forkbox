package geo

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// newTestDownloader returns a downloader whose custom URLs point at srv.
func newTestDownloader(t *testing.T, srv *httptest.Server, dir string) *Downloader {
	t.Helper()
	return &Downloader{
		Dir: dir,
		CustomURL: func(id string) (string, bool) {
			return srv.URL + "/" + id + ".srs", true
		},
	}
}

func TestDownloadCycle(t *testing.T) {
	var mu sync.Mutex
	bodies := map[string]string{"geoip-ru": "SRS" + strings.Repeat("x", 200<<10)}
	var codes = map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".srs")
		mu.Lock()
		body, ok := bodies[id]
		code := codes[id]
		mu.Unlock()
		if code != 0 {
			w.WriteHeader(code)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	dir := t.TempDir()
	var progress int
	d := newTestDownloader(t, srv, dir)
	d.OnProgress = func(p Progress) { progress++ }

	res, err := d.Download(context.Background(), []string{"geoip-ru"})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if len(res) != 1 || res[0].Err != nil || !res[0].Updated || res[0].Size != int64(len(bodies["geoip-ru"])) {
		t.Fatalf("result = %+v", res)
	}
	if progress == 0 {
		t.Error("OnProgress was not called")
	}
	ok, err := d.Exists("geoip-ru")
	if err != nil || !ok {
		t.Fatalf("Exists = %v, %v", ok, err)
	}

	// Failed download keeps the old file untouched.
	mu.Lock()
	codes["geoip-ru"] = http.StatusNotFound
	mu.Unlock()
	res, err = d.Download(context.Background(), []string{"geoip-ru"})
	if err == nil {
		t.Error("expected an error for 404")
	}
	if len(res) != 1 || res[0].Err == nil || res[0].Updated {
		t.Errorf("404 result = %+v", res)
	}
	data, err := os.ReadFile(filepath.Join(dir, "geoip-ru.srs"))
	if err != nil || string(data) != bodies["geoip-ru"] {
		t.Errorf("old file was touched: err=%v size=%d", err, len(data))
	}

	// A successful download replaces the old file.
	mu.Lock()
	codes["geoip-ru"] = 0
	bodies["geoip-ru"] = "SRS-new"
	mu.Unlock()
	if _, err := d.Download(context.Background(), []string{"geoip-ru"}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	data, _ = os.ReadFile(filepath.Join(dir, "geoip-ru.srs"))
	if string(data) != "SRS-new" {
		t.Errorf("file not replaced: %q", data)
	}
}

func TestDownloadRejects(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		maxBytes int64
	}{
		{"no magic", "XYZ" + strings.Repeat("a", 100), 0},
		{"too large", "SRS" + strings.Repeat("a", 200<<10), 100 << 10},
		{"too short", "SR", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			dir := t.TempDir()
			d := newTestDownloader(t, srv, dir)
			d.MaxBytes = tc.maxBytes
			res, err := d.Download(context.Background(), []string{"x"})
			if err == nil || res[0].Err == nil {
				t.Fatalf("expected failure, got %+v", res)
			}
			if ok, _ := d.Exists("x"); ok {
				t.Error("file must not exist after a rejected body")
			}
		})
	}
}

func TestDownloadHugeContentLength(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "999999999")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		_, _ = w.Write([]byte("SRS"))
	}))
	defer srv.Close()
	d := newTestDownloader(t, srv, t.TempDir())
	d.MaxBytes = 1 << 10
	res, err := d.Download(context.Background(), []string{"x"})
	if err == nil || res[0].Err == nil {
		t.Fatalf("expected content-length rejection, got %+v", res)
	}
	if !strings.Contains(err.Error(), "content length") {
		t.Errorf("err = %v, want a content-length rejection", err)
	}
}

func TestListStaleDeleteVerify(t *testing.T) {
	dir := t.TempDir()
	d := &Downloader{Dir: dir}
	old := filepath.Join(dir, "geoip-old.srs")
	fresh := filepath.Join(dir, "geoip-new.srs")
	for _, p := range []string{old, fresh} {
		if err := os.WriteFile(p, []byte("SRS-data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(old, time.Now().Add(-40*24*time.Hour), time.Now().Add(-40*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	list, err := d.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	byID := map[string]Installed{}
	for _, in := range list {
		byID[in.ID] = in
	}
	if !byID["geoip-old"].Stale || byID["geoip-new"].Stale {
		t.Errorf("stale flags = %+v", list)
	}
	if err := d.Verify([]string{"geoip-old", "geoip-missing"}); err == nil ||
		!strings.Contains(err.Error(), "geoip-missing") {
		t.Errorf("Verify err = %v", err)
	}
	if err := d.Delete("geoip-old"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if ok, _ := d.Exists("geoip-old"); ok {
		t.Error("file still exists")
	}
	for _, bad := range []string{"", "..", "a/b", "../x"} {
		if err := d.Delete(bad); err == nil {
			t.Errorf("Delete(%q) should fail", bad)
		}
	}
}

func TestDownloadConcurrent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "SRS%s", r.URL.Path)
	}))
	defer srv.Close()
	d := newTestDownloader(t, srv, t.TempDir())
	ids := []string{"geoip-a", "geoip-b", "geosite-x", "geoip-c"}
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			if _, err := d.Download(context.Background(), []string{id}); err != nil {
				t.Errorf("download %s: %v", id, err)
			}
		}(id)
	}
	wg.Wait()
	if err := d.Verify(ids); err != nil {
		t.Fatal(err)
	}
}
