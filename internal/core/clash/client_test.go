package clash

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testSecret = "s3cr3t"

// newServer serves fixed fixtures and asserts the bearer token.
func newServer(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+testSecret {
			t.Errorf("Authorization = %q, want bearer secret", got)
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, testSecret)
}

func TestVersion(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/version" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		io.WriteString(w, `{"version":"1.14.7","meta":true}`)
	})
	got, err := c.Version(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got != "1.14.7" {
		t.Fatalf("version = %q", got)
	}
}

func TestVersionError(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"message":"bad request"}`)
	})
	_, err := c.Version(context.Background())
	var ae *APIError
	if !errors.As(err, &ae) {
		t.Fatalf("want *APIError, got %v", err)
	}
	if ae.Status != http.StatusBadRequest || ae.Message != "bad request" {
		t.Fatalf("api error = %+v", ae)
	}
	if errors.Is(err, ErrUnavailable) {
		t.Fatal("http error must not be ErrUnavailable")
	}
}

func TestProxies(t *testing.T) {
	const fixture = `{"proxies":{
		"group":{"name":"group","type":"Selector","udp":true,"now":"n1","all":["n1","n2"],
			"history":[{"time":"2026-12-06T10:00:00Z","delay":42}]},
		"n1":{"name":"n1","type":"VLESS","udp":true,"history":[]}}}`
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, fixture)
	})
	ps, err := c.Proxies(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	g, ok := ps["group"]
	if !ok {
		t.Fatalf("no group in %v", ps)
	}
	if g.Now != "n1" || len(g.All) != 2 || !g.UDP || g.Type != "Selector" {
		t.Fatalf("group = %+v", g)
	}
	if len(g.History) != 1 || g.History[0].Delay != 42 {
		t.Fatalf("history = %+v", g.History)
	}
	if want := "2026-12-06T10:00:00Z"; !g.History[0].Time.Equal(mustTime(t, want)) {
		t.Fatalf("history time = %v", g.History[0].Time)
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func TestDelay(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s", r.Method)
		}
		if r.URL.Path != "/proxies/n1/delay" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("url"); got != "https://www.gstatic.com/generate_204" {
			t.Errorf("url = %q", got)
		}
		if got := r.URL.Query().Get("timeout"); got != "2000" {
			t.Errorf("timeout = %q", got)
		}
		io.WriteString(w, `{"delay":87}`)
	})
	got, err := c.Delay(context.Background(), "n1", "https://www.gstatic.com/generate_204", 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if got != 87 {
		t.Fatalf("delay = %d", got)
	}
}

func TestDelayMessage(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusGatewayTimeout)
		io.WriteString(w, `{"message":"Timeout"}`)
	})
	_, err := c.Delay(context.Background(), "n1", "https://x/204", time.Second)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Message != "Timeout" {
		t.Fatalf("want APIError Timeout, got %v", err)
	}
	if errors.Is(err, ErrUnavailable) {
		t.Fatal("message error must not be ErrUnavailable")
	}
}

func TestTagEscaping(t *testing.T) {
	var seen atomic.Value
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.URL.EscapedPath() + "?" + r.URL.RawQuery)
		if r.Method == http.MethodPut {
			var body struct{ Name string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.Name != "sub/a b" {
				t.Errorf("body name = %q", body.Name)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		io.WriteString(w, `{"delay":5}`)
	})
	if _, err := c.Delay(context.Background(), "sub/a b", "https://x/204", time.Second); err != nil {
		t.Fatal(err)
	}
	if got := seen.Load().(string); !strings.HasPrefix(got, "/proxies/sub%2Fa%20b/delay?") {
		t.Fatalf("escaped path = %q", got)
	}
	if err := c.Select(context.Background(), "group/1 x", "sub/a b"); err != nil {
		t.Fatal(err)
	}
	if got := seen.Load().(string); !strings.HasPrefix(got, "/proxies/group%2F1%20x?") {
		t.Fatalf("select path = %q", got)
	}
}

func TestSelect(t *testing.T) {
	var mu sync.Mutex
	var calls int
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		if r.Method != http.MethodPut || r.URL.Path != "/proxies/group" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content-type = %q", ct)
		}
		raw, _ := io.ReadAll(r.Body)
		if strings.TrimSpace(string(raw)) != `{"name":"n2"}` {
			t.Errorf("body = %s", raw)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if err := c.Select(context.Background(), "group", "n2"); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestConnections(t *testing.T) {
	const fixture = `{"downloadTotal":1234,"uploadTotal":567,
		"connections":[{"id":"c1","metadata":{"network":"tcp","type":"Tun","sourceIP":"10.0.0.2",
		"destinationIP":"1.1.1.1","sourcePort":"34567","destinationPort":"443","host":"example.org",
		"processPath":"/usr/bin/curl"},"upload":10,"download":20,
		"start":"2026-12-06T10:00:00Z","chains":["n1","group"]}]}`
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, fixture)
			return
		}
		t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
	})
	info, err := c.Connections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.DownloadTotal != 1234 || info.UploadTotal != 567 || len(info.Connections) != 1 {
		t.Fatalf("info = %+v", info)
	}
	conn := info.Connections[0]
	if conn.ID != "c1" || conn.Metadata.SourceIP != "10.0.0.2" ||
		conn.Metadata.DestinationPort != "443" || conn.Metadata.Host != "example.org" ||
		conn.Metadata.Process != "/usr/bin/curl" || conn.Upload != 10 || conn.Download != 20 {
		t.Fatalf("conn = %+v", conn)
	}
	if len(conn.Chains) != 2 || conn.Chains[0] != "n1" {
		t.Fatalf("chains = %v", conn.Chains)
	}
	if !conn.Start.Equal(mustTime(t, "2026-12-06T10:00:00Z")) {
		t.Fatalf("start = %v", conn.Start)
	}
}

func TestCloseConnectionAndAll(t *testing.T) {
	var paths []string
	var mu sync.Mutex
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("method = %s", r.Method)
		}
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	if err := c.CloseConnection(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	if err := c.CloseAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || paths[0] != "/connections/c1" || paths[1] != "/connections" {
		t.Fatalf("paths = %v", paths)
	}
}

func TestConnectionsEmptyBody(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	info, err := c.Connections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.DownloadTotal != 0 || len(info.Connections) != 0 {
		t.Fatalf("info = %+v", info)
	}
}

func TestUnavailable(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()

	c := New("http://"+addr, "")
	if _, err := c.Version(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("version err = %v, want ErrUnavailable", err)
	}
	if _, err := c.Delay(context.Background(), "n1", "https://x/204", time.Second); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("delay err = %v, want ErrUnavailable", err)
	}
}

func TestNoSecret(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("Authorization = %q, want none", got)
		}
		io.WriteString(w, `{"version":"1.0.0"}`)
	}))
	defer srv.Close()
	if _, err := New(srv.URL, "").Version(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrent(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version":
			io.WriteString(w, `{"version":"1.14.7"}`)
		case "/connections":
			io.WriteString(w, `{"connections":[]}`)
		default:
			io.WriteString(w, `{"delay":10}`)
		}
	})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx := context.Background()
			if _, err := c.Version(ctx); err != nil {
				t.Error(err)
			}
			if _, err := c.Delay(ctx, "n1", "https://x/204", time.Second); err != nil {
				t.Error(err)
			}
			if _, err := c.Connections(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
