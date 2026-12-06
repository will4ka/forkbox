package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

type testServer struct {
	sock   string
	cancel context.CancelFunc
	done   chan error
	once   sync.Once
	err    error
}

func startTestServer(t *testing.T, h http.Handler) *testServer {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "control.sock")
	srv := NewServer(ServerOptions{SocketPath: sock}, h)
	if err := srv.Listen(); err != nil {
		t.Fatalf("Listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ts := &testServer{sock: sock, cancel: cancel, done: make(chan error, 1)}
	go func() { ts.done <- srv.Serve(ctx) }()
	t.Cleanup(func() { ts.stop() })
	return ts
}

func (ts *testServer) stop() {
	ts.once.Do(func() {
		ts.cancel()
		select {
		case ts.err = <-ts.done:
		case <-time.After(10 * time.Second):
			ts.err = errors.New("serve did not stop")
		}
	})
}

func roundTripHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusOK, Status{Core: "sing-box-lx", State: "running", Revision: "r1"})
	})
	mux.HandleFunc("POST /v1/apply", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Check bool `json:"check"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if !in.Check {
			WriteError(w, http.StatusBadRequest, CodeInvalid, "check required")
			return
		}
		WriteJSON(w, http.StatusOK, ApplyResult{OK: true, Revision: "r2"})
	})
	mux.HandleFunc("PUT /v1/profile", func(w http.ResponseWriter, r *http.Request) {
		var t Traffic
		if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
			WriteError(w, http.StatusBadRequest, CodeInvalid, "bad json")
			return
		}
		WriteJSON(w, http.StatusOK, t)
	})
	mux.HandleFunc("DELETE /v1/profiles/{name}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("name") == "active" {
			WriteError(w, http.StatusConflict, CodeConflict, "profile is active")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /v1/boom", func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, http.StatusNotFound, CodeNotFound, "no such node")
	})
	return mux
}

func TestRoundTrip(t *testing.T) {
	ts := startTestServer(t, roundTripHandler())
	c := NewClient(ts.sock)
	ctx := context.Background()

	st, err := Get[Status](ctx, c, PathStatus)
	if err != nil {
		t.Fatalf("Get status: %v", err)
	}
	if st.Core != "sing-box-lx" || st.State != "running" || st.Revision != "r1" {
		t.Fatalf("unexpected status: %+v", st)
	}

	ar, err := Post[ApplyResult](ctx, c, PathApply, map[string]bool{"check": true})
	if err != nil {
		t.Fatalf("Post apply: %v", err)
	}
	if !ar.OK || ar.Revision != "r2" {
		t.Fatalf("unexpected apply: %+v", ar)
	}

	tr, err := Put[Traffic](ctx, c, PathProfile, Traffic{Up: 1, DownloadTotal: 9})
	if err != nil {
		t.Fatalf("Put profile: %v", err)
	}
	if tr.Up != 1 || tr.DownloadTotal != 9 {
		t.Fatalf("unexpected traffic: %+v", tr)
	}

	if _, err := Delete[struct{}](ctx, c, "/v1/profiles/old"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
}

func TestErrorEnvelope(t *testing.T) {
	ts := startTestServer(t, roundTripHandler())
	c := NewClient(ts.sock)
	ctx := context.Background()

	_, err := Get[Status](ctx, c, "/v1/boom")
	if err == nil {
		t.Fatal("expected error")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("not APIError: %T %v", err, err)
	}
	if apiErr.Status != http.StatusNotFound || apiErr.Code != CodeNotFound || apiErr.Message != "no such node" {
		t.Fatalf("unexpected APIError: %+v", apiErr)
	}
	if !strings.Contains(apiErr.Error(), CodeNotFound) {
		t.Fatalf("Error() lacks code: %s", apiErr.Error())
	}

	_, err = Post[ApplyResult](ctx, c, PathApply, map[string]bool{"check": false})
	if !errors.As(err, &apiErr) || apiErr.Code != CodeInvalid {
		t.Fatalf("want invalid, got %v", err)
	}

	_, err = Delete[struct{}](ctx, c, "/v1/profiles/active")
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict {
		t.Fatalf("want conflict, got %v", err)
	}
}

func TestWriteJSONNoHTMLEscape(t *testing.T) {
	rec := newRecorder()
	WriteJSON(rec, http.StatusOK, map[string]string{"url": "a&b<c>d"})
	body := rec.body.String()
	if !strings.Contains(body, "a&b<c>d") {
		t.Fatalf("HTML escaped: %s", body)
	}
}

func TestJSONTags(t *testing.T) {
	buf, err := json.Marshal(Traffic{UploadTotal: 3})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(buf), `"upload_total":3`) {
		t.Fatalf("unexpected tags: %s", buf)
	}
}

func TestRouteConstants(t *testing.T) {
	cases := map[string]string{
		PathStatus:          "/v1/status",
		PathGroupSelect:     "/v1/groups/%s/select",
		PathProfileActivate: "/v1/profiles/%s/activate",
		PathSubUpdate:       "/v1/subscriptions/%s/update",
		PathCoreDefault:     "/v1/cores/%s/default",
		PathEvents:          "/v1/events",
		PathLogs:            "/v1/logs",
	}
	for got, want := range cases {
		if got != want {
			t.Fatalf("route %q, want %q", got, want)
		}
	}
}

func TestSSEEventsInOrder(t *testing.T) {
	hub := NewHub(8)
	mux := http.NewServeMux()
	mux.Handle(PathEvents, hub.Handler())
	ts := startTestServer(t, mux)
	c := NewClient(ts.sock)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	var got []Event
	done := make(chan error, 1)
	go func() {
		done <- c.Events(ctx, func(ev Event) error {
			mu.Lock()
			got = append(got, ev)
			n := len(got)
			mu.Unlock()
			if n == 3 {
				cancel()
			}
			return nil
		})
	}()

	waitForSubscribers(t, hub, 1)
	hub.Publish("state", map[string]string{"state": "running"})
	hub.Publish("traffic", Traffic{Up: 10, Down: 20})
	hub.Publish("log", LogEntry{Source: "daemon", Line: "started"})

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Events returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("events timed out")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 3 {
		t.Fatalf("got %d events, want 3", len(got))
	}
	want := []string{"state", "traffic", "log"}
	for i, ev := range got {
		if ev.Type != want[i] {
			t.Fatalf("event %d type %q, want %q", i, ev.Type, want[i])
		}
		if i > 0 && got[i].ID <= got[i-1].ID {
			t.Fatalf("ids not increasing: %d then %d", got[i-1].ID, got[i].ID)
		}
		if len(ev.Data) == 0 {
			t.Fatalf("event %d has no data", i)
		}
	}
}

func TestEventsHandlerError(t *testing.T) {
	hub := NewHub(4)
	mux := http.NewServeMux()
	mux.Handle(PathEvents, hub.Handler())
	ts := startTestServer(t, mux)
	c := NewClient(ts.sock)

	boom := errors.New("stop here")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- c.Events(ctx, func(Event) error {
			hub.Publish("after", nil)
			return boom
		})
	}()
	waitForSubscribers(t, hub, 1)
	hub.Publish("first", nil)
	select {
	case err := <-done:
		if !errors.Is(err, boom) {
			t.Fatalf("want handler error, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("handler error not returned")
	}
}

func TestEventsAuthErrorNoRetry(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(PathEvents, func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, http.StatusForbidden, CodeForbidden, "denied")
	})
	ts := startTestServer(t, mux)
	c := NewClient(ts.sock)

	start := time.Now()
	err := c.Events(context.Background(), func(Event) error { return nil })
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("want 403 APIError, got %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("403 was retried")
	}
}

func TestSlowSubscriberDoesNotBlock(t *testing.T) {
	hub := NewHub(1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, unsub := hub.Subscribe(ctx)
	defer unsub()

	start := time.Now()
	for i := 0; i < 100; i++ {
		hub.Publish("tick", i)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Publish blocked for %v", d)
	}
	if n := len(ch); n != 1 {
		t.Fatalf("buffered %d events, want 1", n)
	}
	hub.mu.Lock()
	lagged := false
	for sub := range hub.subs {
		lagged = sub.lagged
	}
	hub.mu.Unlock()
	if !lagged {
		t.Fatal("subscriber not marked lagged")
	}
}

func TestSubscribeUnsubscribe(t *testing.T) {
	hub := NewHub(2)
	ch, unsub := hub.Subscribe(context.Background())
	unsub()
	unsub()
	if _, ok := <-ch; ok {
		t.Fatal("channel not closed")
	}
	hub.mu.Lock()
	n := len(hub.subs)
	hub.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d subscribers left", n)
	}
}

func TestKeepalive(t *testing.T) {
	hub := NewHub(2)
	hub.keepalive = 50 * time.Millisecond
	mux := http.NewServeMux()
	mux.Handle(PathEvents, hub.Handler())
	ts := startTestServer(t, mux)
	c := NewClient(ts.sock)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, BaseURL+PathEvents, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	defer resp.Body.Close()
	br := bufio.NewReader(resp.Body)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if strings.HasPrefix(line, ":") && strings.Contains(line, "ping") {
			return
		}
	}
}

func TestListenReplacesDeadSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "dead.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sock); err != nil {
		t.Fatalf("stale socket missing: %v", err)
	}

	srv := NewServer(ServerOptions{SocketPath: sock}, http.NotFoundHandler())
	if err := srv.Listen(); err != nil {
		t.Fatalf("Listen over stale socket: %v", err)
	}
	defer srv.Close()
	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial replaced socket: %v", err)
	}
	_ = conn.Close()
}

func TestListenRejectsLiveSocket(t *testing.T) {
	ts := startTestServer(t, roundTripHandler())
	other := NewServer(ServerOptions{SocketPath: ts.sock}, http.NotFoundHandler())
	err := other.Listen()
	if err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("want socket already in use, got %v", err)
	}
}

func TestShutdownRemovesSocket(t *testing.T) {
	ts := startTestServer(t, roundTripHandler())
	if _, err := os.Stat(ts.sock); err != nil {
		t.Fatalf("socket missing: %v", err)
	}
	ts.stop()
	if ts.err != nil {
		t.Fatalf("Serve: %v", ts.err)
	}
	if _, err := os.Stat(ts.sock); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket still present: %v", err)
	}
}

func TestAllowPeerCredentials(t *testing.T) {
	s := NewServer(ServerOptions{AllowedUIDs: []int{1234}, AllowedGIDs: []int{4321}}, http.NotFoundHandler())
	euid := uint32(os.Geteuid())
	egid := uint32(os.Getegid())
	cases := []struct {
		cred *unix.Ucred
		want bool
	}{
		{&unix.Ucred{Uid: 0, Gid: 999}, true},
		{&unix.Ucred{Uid: euid, Gid: 999}, true},
		{&unix.Ucred{Uid: 1234, Gid: 999}, true},
		{&unix.Ucred{Uid: 555, Gid: egid}, true},
		{&unix.Ucred{Uid: 555, Gid: 4321}, true},
		{&unix.Ucred{Uid: 555, Gid: 777}, false},
	}
	for i, tc := range cases {
		if got := s.allow(tc.cred); got != tc.want {
			t.Fatalf("case %d: allow = %v, want %v", i, got, tc.want)
		}
	}
	// A member of an allowed group whose primary gid differs: SO_PEERCRED
	// reports the primary gid only, the membership lives in /proc/<pid>/status.
	// The test process itself is the peer, so it is in its own groups.
	own := peerGroups(os.Getpid())
	if len(own) == 0 {
		t.Skip("no supplementary groups in this environment")
	}
	sup := own[0]
	s2 := NewServer(ServerOptions{AllowedGIDs: []int{int(sup)}}, http.NotFoundHandler())
	if !s2.allow(&unix.Ucred{Pid: int32(os.Getpid()), Uid: 555, Gid: 777}) {
		t.Fatalf("peer in supplementary group %d was refused", sup)
	}
	// The same peer without the allowed group is refused.
	s3 := NewServer(ServerOptions{AllowedGIDs: []int{1}}, http.NotFoundHandler())
	if s3.allow(&unix.Ucred{Pid: int32(os.Getpid()), Uid: 555, Gid: 777}) {
		t.Fatal("peer outside the allowed group was accepted")
	}
}

func TestConcurrentClients(t *testing.T) {
	ts := startTestServer(t, roundTripHandler())
	const clients, calls = 10, 20

	var wg sync.WaitGroup
	errCh := make(chan error, clients)
	for i := 0; i < clients; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := NewClient(ts.sock)
			for j := 0; j < calls; j++ {
				st, err := Get[Status](context.Background(), c, PathStatus)
				if err != nil {
					errCh <- err
					return
				}
				if st.State != "running" {
					errCh <- errors.New("bad status")
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("client error: %v", err)
	}
}

func TestParseEventStream(t *testing.T) {
	stream := ": comment\n\nevent: state\nid: 7\ntime: 2026-12-06T01:02:03.5Z\ndata: {\"a\":1}\n\nevent: multi\ndata: line1\ndata: line2\n\n"
	var events []Event
	if err := parseEventStream(strings.NewReader(stream), func(ev Event) error {
		events = append(events, ev)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("got %d events", len(events))
	}
	if events[0].ID != 7 || events[0].Type != "state" || string(events[0].Data) != `{"a":1}` {
		t.Fatalf("bad first event: %+v", events[0])
	}
	if string(events[1].Data) != "line1\nline2" {
		t.Fatalf("multi-line data: %q", events[1].Data)
	}
	if events[0].Time.IsZero() || events[0].Time.Month() != 12 || events[1].Time.IsZero() {
		t.Fatalf("event times: %v / %v (first parsed, second defaulted)", events[0].Time, events[1].Time)
	}
}

func waitForSubscribers(t *testing.T, hub *Hub, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		hub.mu.Lock()
		got := len(hub.subs)
		hub.mu.Unlock()
		if got >= n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("hub did not get %d subscribers", n)
}

type recorder struct {
	header http.Header
	code   int
	body   strings.Builder
}

func newRecorder() *recorder { return &recorder{header: http.Header{}, code: 200} }

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) Write(b []byte) (int, error) { return r.body.Write(b) }
func (r *recorder) WriteHeader(code int)        { r.code = code }

var _ io.Writer = (*recorder)(nil)

// DoWith carries the extra headers to the server, for example If-Match.
func TestDoWithSendsHeaders(t *testing.T) {
	ts := startTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"if_match": r.Header.Get("If-Match")})
	}))
	var out map[string]string
	hdr := map[string]string{"If-Match": `"rev1"`}
	err := NewClient(ts.sock).DoWith(context.Background(), http.MethodGet, "/v1/x", hdr, nil, &out)
	if err != nil {
		t.Fatalf("DoWith: %v", err)
	}
	if out["if_match"] != `"rev1"` {
		t.Fatalf("If-Match on the server = %q, want %q", out["if_match"], `"rev1"`)
	}
}
