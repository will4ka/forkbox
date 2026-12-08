package daemon

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"forkbox/internal/api"
	"forkbox/internal/configgen"
	"forkbox/internal/paths"
	"forkbox/internal/profile"
	"forkbox/internal/routing"
	"forkbox/internal/subscription"
)

const testUUID = "11111111-1111-1111-1111-111111111111"

const testNodeURI = "vless://" + testUUID + "@example.com:443?encryption=none&security=tls&sni=example.com&type=ws&path=%2Fws#node1"

func newEnv(t *testing.T) *Daemon {
	t.Helper()
	dir := t.TempDir()
	ps := paths.Paths{
		ConfigDir: filepath.Join(dir, "etc"),
		DataDir:   filepath.Join(dir, "data"),
		RunDir:    filepath.Join(dir, "run"),
	}
	d, err := New(Options{Paths: ps, PollEvery: 50 * time.Millisecond})
	if err != nil {
		t.Fatalf("new daemon: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func fakeCoreScript(version string) string {
	return `#!/bin/sh
case "$1" in
  version) echo "sing-box version ` + version + `"; exit 0 ;;
  check) exit 0 ;;
  run)
    cfg=""
    for a in "$@"; do cfg="$a"; done
    echo "core-started"
    if grep -q CRASH "$cfg" 2>/dev/null; then exit 1; fi
    sleep 300 ;;
esac
exit 0
`
}

func makeArchive(t *testing.T, name, script string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name+".tar.gz")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	data := []byte(script)
	hdr := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(data))}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return file
}

func installFakeCore(t *testing.T, d *Daemon) {
	t.Helper()
	file := makeArchive(t, "sing-box", fakeCoreScript("1.2.3"))
	if _, err := d.inst.InstallFile(context.Background(), "sing-box-lx", file); err != nil {
		t.Fatalf("install fake core: %v", err)
	}
}

func listenPort(t *testing.T) (net.Listener, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln, ln.Addr().(*net.TCPAddr).Port
}

func testProfile(name string, port int) *profile.Profile {
	p := profile.Default(name)
	p.Engine.Mode = profile.ModeProxy
	p.Inbounds.TUN.Enabled = false
	p.Inbounds.Mixed.Enabled = true
	p.Inbounds.Mixed.Listen = "127.0.0.1"
	p.Inbounds.Mixed.Port = port
	p.Nodes = []profile.ManualNode{{Name: "n1", URI: testNodeURI}}
	p.Groups[0].Members = []string{"manual:n1"}
	return p
}

func writeActiveProfile(t *testing.T, d *Daemon, p *profile.Profile) {
	t.Helper()
	if err := profile.Save(d.paths.ProfileFile(p.Name), p); err != nil {
		t.Fatalf("save profile: %v", err)
	}
	d.mu.Lock()
	d.st.ActiveProfile = p.Name
	d.saveStateLocked()
	d.mu.Unlock()
}

func marshalProfile(t *testing.T, p *profile.Profile) []byte {
	t.Helper()
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func waitJob(t *testing.T, d *Daemon, id string) api.Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		j, err := d.Job(context.Background(), id)
		if err != nil {
			t.Fatalf("job: %v", err)
		}
		if j.State != api.JobRunning {
			return j
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s did not finish", id)
	return api.Job{}
}

func TestCreateProfileAndETag(t *testing.T) {
	d := newEnv(t)
	ctx := context.Background()
	doc, err := d.CreateProfile(ctx, api.CreateProfileRequest{Name: "fresh"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if doc.Name != "fresh" || doc.YAML == "" || doc.ETag == "" {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	if _, err := d.CreateProfile(ctx, api.CreateProfileRequest{Name: "fresh"}); api.CodeOf(err) != api.CodeConflict {
		t.Fatalf("duplicate create: %v", err)
	}
	p := testProfile("fresh", 1080)
	yamlText := marshalProfile(t, p)
	doc2, err := d.SaveProfile(ctx, "fresh", yamlText, doc.ETag)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if doc2.ETag == doc.ETag {
		t.Fatal("etag did not change")
	}
	if _, err := d.SaveProfile(ctx, "fresh", yamlText, doc.ETag); api.CodeOf(err) != api.CodeConflict {
		t.Fatalf("stale if-match: %v", err)
	}
	// The file is the identity: a document naming another profile is saved
	// under this name with the name field rewritten.
	other := testProfile("other", 1080)
	doc3, err := d.SaveProfile(ctx, "fresh", marshalProfile(t, other), doc2.ETag)
	if err != nil || doc3.Name != "fresh" {
		t.Fatalf("save with foreign name: %v %+v", err, doc3)
	}
	if doc3.YAML == "" || doc3.ETag == "" {
		t.Fatalf("unexpected doc: %+v", doc3)
	}
	loaded, err := d.Profile(ctx, "fresh")
	if err != nil || loaded.Name != "fresh" || !strings.Contains(loaded.YAML, "name: fresh") {
		t.Fatalf("loaded: %v %+v", err, loaded)
	}
}

func TestDeleteActiveProfileConflict(t *testing.T) {
	d := newEnv(t)
	ctx := context.Background()
	p := testProfile("keep", 1080)
	writeActiveProfile(t, d, p)
	if err := d.DeleteProfile(ctx, "keep"); api.CodeOf(err) != api.CodeConflict {
		t.Fatalf("delete active: %v", err)
	}
}

func TestApplyUpDown(t *testing.T) {
	d := newEnv(t)
	installFakeCore(t, d)
	ln, port := listenPort(t)
	defer ln.Close()
	p := testProfile("work", port)
	writeActiveProfile(t, d, p)
	ctx := context.Background()

	res, err := d.Apply(ctx)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !res.OK || res.RolledBack {
		t.Fatalf("apply result: %+v", res)
	}
	st, _ := d.Status(ctx)
	if st.State != "running" || st.Dirty {
		t.Fatalf("status: %+v", st)
	}
	d.mu.Lock()
	if !d.st.Running || d.st.AppliedRevision == "" {
		t.Fatalf("state not persisted: %+v", d.st)
	}
	d.mu.Unlock()

	if _, err := d.Down(ctx); err != nil {
		t.Fatalf("down: %v", err)
	}
	st, _ = d.Status(ctx)
	if st.State != "stopped" {
		t.Fatalf("after down: %+v", st)
	}

	configFile := d.configPath("sing-box-lx")
	before, err := os.Stat(configFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	st, _ = d.Status(ctx)
	if st.State != "running" {
		t.Fatalf("after up: %+v", st)
	}
	after, err := os.Stat(configFile)
	if err != nil {
		t.Fatal(err)
	}
	if !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("up rewrote config: %v != %v", before.ModTime(), after.ModTime())
	}
}

func TestApplyCrashRollback(t *testing.T) {
	d := newEnv(t)
	installFakeCore(t, d)
	ln, port := listenPort(t)
	defer ln.Close()
	p := testProfile("crash", port)
	writeActiveProfile(t, d, p)
	ctx := context.Background()
	if _, err := d.Apply(ctx); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	p.Nodes = append(p.Nodes, profile.ManualNode{
		Name: "CRASH", URI: "vless://22222222-2222-2222-2222-222222222222@example.com:443?encryption=none&security=tls#crash",
	})
	p.Groups[0].Members = append(p.Groups[0].Members, "manual:CRASH")
	if err := profile.Save(d.paths.ProfileFile(p.Name), p); err != nil {
		t.Fatal(err)
	}
	res, err := d.Apply(ctx)
	if err != nil {
		t.Fatalf("crash apply returned error: %v", err)
	}
	if !res.RolledBack {
		t.Fatalf("expected rollback: %+v", res)
	}
	st, _ := d.Status(ctx)
	if st.State != "degraded" {
		t.Fatalf("expected degraded, got %+v", st)
	}
}

func TestApplyMissingRuleSet(t *testing.T) {
	d := newEnv(t)
	installFakeCore(t, d)
	p := testProfile("missing", 1080)
	p.Routing.Rules = []routing.Rule{{ID: "r1", RuleSet: []string{"geoip-ru"}, Target: "proxy"}}
	writeActiveProfile(t, d, p)
	_, err := d.Apply(context.Background())
	if api.CodeOf(err) != api.CodeInvalid {
		t.Fatalf("expected invalid, got %v", err)
	}
	st, _ := d.Status(context.Background())
	if st.State != "stopped" {
		t.Fatalf("core was touched: %+v", st)
	}
}

func TestRestoreOnRun(t *testing.T) {
	d := newEnv(t)
	installFakeCore(t, d)
	ln, port := listenPort(t)
	defer ln.Close()
	writeActiveProfile(t, d, testProfile("restore", port))
	ctx := context.Background()
	if _, err := d.Apply(ctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	ps := d.paths
	d2, err := New(Options{Paths: ps, PollEvery: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d2.Close() }) // stop the restored core: the fake process would outlive the test
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = d2.Run(runCtx) }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st, _ := d2.Status(context.Background())
		if st.State == "running" {
			// The core was started from the saved config: the node list must
			// still describe it before any apply.
			nodes, err := d2.Nodes(context.Background())
			if err != nil || len(nodes) == 0 {
				logs, _ := d2.Logs(context.Background(), 30, nil)
				for _, l := range logs {
					t.Logf("daemon log: %s", l.Line)
				}
				t.Fatalf("nodes after restore = %v, %v", nodes, err)
			}
			groups, err := d2.Groups(context.Background())
			if err != nil || len(groups) == 0 || len(groups[0].Outbounds) == 0 {
				t.Fatalf("groups after restore = %+v, %v", groups, err)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	st, _ := d2.Status(context.Background())
	t.Fatalf("not restored: %+v", st)
}

// A profile edited while the daemon was down no longer describes the saved
// config: restore must still start the core and must not crash.
func TestRestoreAfterProfileEdit(t *testing.T) {
	d := newEnv(t)
	installFakeCore(t, d)
	ln, port := listenPort(t)
	defer ln.Close()
	writeActiveProfile(t, d, testProfile("edited", port))
	ctx := context.Background()
	if _, err := d.Apply(ctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	p, err := profile.Load(d.paths.ProfileFile("edited"))
	if err != nil {
		t.Fatal(err)
	}
	p.Inbounds.Mixed.Port++ // a different profile, the saved config stays as applied
	if err := profile.Save(d.paths.ProfileFile("edited"), p); err != nil {
		t.Fatal(err)
	}

	d2, err := New(Options{Paths: d.paths, PollEvery: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d2.Close() }) // stop the restored core: the fake process would outlive the test
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = d2.Run(runCtx) }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st, _ := d2.Status(context.Background())
		if st.State == "running" {
			nodes, _ := d2.Nodes(ctx)
			if len(nodes) != 0 {
				t.Fatalf("nodes of an unapplied profile leaked into the runtime view: %+v", nodes)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	st, _ := d2.Status(context.Background())
	t.Fatalf("not restored: %+v", st)
}

type clashMock struct {
	srv      *httptest.Server
	mu       sync.Mutex
	selected string
	closed   []string
}

func newClashMock(t *testing.T) *clashMock {
	t.Helper()
	m := &clashMock{selected: "n1"}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		switch {
		case path == "/proxies":
			m.mu.Lock()
			sel := m.selected
			m.mu.Unlock()
			payload := map[string]any{"proxies": map[string]any{
				"proxy": map[string]any{"name": "proxy", "type": "Selector", "now": sel, "all": []string{"proxy-auto", "n1"}},
				"n1": map[string]any{"name": "n1", "type": "VLESS", "history": []map[string]any{
					{"time": time.Now().UTC().Format(time.RFC3339), "delay": 120},
				}},
				"direct": map[string]any{"name": "direct", "type": "Direct"},
				"block":  map[string]any{"name": "block", "type": "Block"},
			}}
			_ = json.NewEncoder(w).Encode(payload)
		case path == "/connections":
			payload := map[string]any{
				"downloadTotal": 2048,
				"uploadTotal":   1024,
				"connections": []map[string]any{{
					"id": "c-1", "upload": 10, "download": 20,
					"start":  time.Now().UTC().Format(time.RFC3339),
					"chains": []string{"n1", "proxy"},
					"metadata": map[string]any{
						"network": "tcp", "type": "HTTP",
						"sourceIP": "127.0.0.1", "destinationIP": "93.184.216.34",
						"sourcePort": "5555", "destinationPort": "443",
						"host": "example.com",
					},
				}},
			}
			_ = json.NewEncoder(w).Encode(payload)
		case strings.HasPrefix(path, "/proxies/") && strings.HasSuffix(path, "/delay"):
			if strings.Contains(path, "/proxies/ghost/") {
				http.Error(w, "an error message", http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte(`{"delay":42}`))
		case strings.HasPrefix(path, "/proxies/"):
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m.mu.Lock()
			m.selected = body.Name
			m.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case strings.HasPrefix(path, "/connections/"):
			m.mu.Lock()
			m.closed = append(m.closed, strings.TrimPrefix(path, "/connections/"))
			m.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *clashMock) addr() string { return strings.TrimPrefix(m.srv.URL, "http://") }

func setupRuntime(t *testing.T) (*Daemon, *clashMock) {
	t.Helper()
	d := newEnv(t)
	installFakeCore(t, d)
	m := newClashMock(t)
	d.opts.ClashListen = m.addr()
	ln, port := listenPort(t)
	defer ln.Close()
	writeActiveProfile(t, d, testProfile("runtime", port))
	if _, err := d.Apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	return d, m
}

func TestNodesGroupsSelect(t *testing.T) {
	d, _ := setupRuntime(t)
	ctx := context.Background()
	nodes, err := d.Nodes(ctx)
	if err != nil {
		t.Fatalf("nodes: %v", err)
	}
	if len(nodes) != 1 || nodes[0].Delay != 120 || !nodes[0].Alive || !nodes[0].Selected {
		t.Fatalf("nodes: %+v", nodes)
	}
	groups, err := d.Groups(ctx)
	if err != nil {
		t.Fatalf("groups: %v", err)
	}
	// The balancing outbound leads the members and is a valid choice.
	if len(groups) != 1 || groups[0].Selected != "n1" || len(groups[0].Outbounds) != 2 ||
		groups[0].Outbounds[0] != "proxy-auto" || groups[0].Outbounds[1] != nodes[0].Tag {
		t.Fatalf("groups: %+v", groups)
	}
	if err := d.SelectNode(ctx, "proxy", "proxy-auto"); err != nil {
		t.Fatalf("select balancer: %v", err)
	}
	if err := d.SelectNode(ctx, "proxy", "nope"); api.CodeOf(err) != api.CodeInvalid {
		t.Fatalf("select invalid: %v", err)
	}
	if err := d.SelectNode(ctx, "nope", "n1"); api.CodeOf(err) != api.CodeNotFound {
		t.Fatalf("select missing group: %v", err)
	}
}

// TestTestAllNodesParallel: the helper records the delays of every tag and
// marks the failing ones; it must not touch the job machinery.
func TestTestAllNodesParallel(t *testing.T) {
	d, _ := setupRuntime(t)
	failed := d.testAllNodes([]string{"n1", "ghost"}, "https://www.gstatic.com/generate_204", nil)
	if failed != 1 {
		t.Fatalf("failed = %d, want 1 (ghost is unknown to the mock)", failed)
	}
	d.mu.Lock()
	errText, hasErr := d.rt.nodeErr["ghost"]
	hist := len(d.rt.proxies["n1"].History)
	d.mu.Unlock()
	if !hasErr || errText == "" {
		t.Fatalf("ghost is not in nodeErr: %v", d.rt.nodeErr)
	}
	if hist == 0 {
		t.Fatal("n1 history was not extended")
	}
}

func TestTestNodesJob(t *testing.T) {
	d, _ := setupRuntime(t)
	ctx := context.Background()
	ref, err := d.TestNodes(ctx, api.NodeTestRequest{})
	if err != nil {
		t.Fatalf("test nodes: %v", err)
	}
	j := waitJob(t, d, ref.JobID)
	if j.State != api.JobDone {
		t.Fatalf("job: %+v", j)
	}
	nodes, _ := d.Nodes(ctx)
	if len(nodes) != 1 || nodes[0].Delay != 42 {
		t.Fatalf("delay not updated: %+v", nodes)
	}
}

func TestConnectionsAndClose(t *testing.T) {
	d, m := setupRuntime(t)
	ctx := context.Background()
	conns, err := d.Connections(ctx)
	if err != nil {
		t.Fatalf("connections: %v", err)
	}
	if len(conns) != 1 || conns[0].Host != "example.com" || conns[0].Node != "n1" {
		t.Fatalf("connections: %+v", conns)
	}
	if err := d.CloseConnection(ctx, "c-1"); err != nil {
		t.Fatalf("close: %v", err)
	}
	m.mu.Lock()
	closed := append([]string(nil), m.closed...)
	m.mu.Unlock()
	if len(closed) != 1 || closed[0] != "c-1" {
		t.Fatalf("mock closed: %v", closed)
	}
	conns, _ = d.Connections(ctx)
	if len(conns) != 0 {
		t.Fatalf("connection not removed: %+v", conns)
	}
}

func TestSubscriptions(t *testing.T) {
	d := newEnv(t)
	ctx := context.Background()
	writeActiveProfile(t, d, testProfile("subs", 1080))
	body := base64.StdEncoding.EncodeToString([]byte(testNodeURI + "\n"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	info, err := d.AddSubscription(ctx, api.SubscriptionAdd{URL: srv.URL + "/sub/secret"})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if info.ID == "" || info.NodeCount == 0 {
		t.Fatalf("sub info: %+v", info)
	}
	if strings.Contains(info.URL, "secret") {
		t.Fatalf("url not redacted: %s", info.URL)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer failing.Close()
	p, _ := d.loadProfile("subs")
	p.Subscriptions[0].URL = failing.URL
	if err := profile.Save(d.paths.ProfileFile("subs"), p); err != nil {
		t.Fatal(err)
	}
	info2, err := d.UpdateSubscription(ctx, info.ID)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if info2.NodeCount == 0 {
		t.Fatalf("update lost cached nodes: %+v", info2)
	}
}

// TestDisabledSubscription: a switched-off subscription is listed with its
// flag, is neither read from the cache nor fetched, and group members that
// reference it stay valid.
func TestDisabledSubscription(t *testing.T) {
	d := newEnv(t)
	ctx := context.Background()
	writeActiveProfile(t, d, testProfile("dis", 1080))
	var hits atomic.Int32
	body := base64.StdEncoding.EncodeToString([]byte(testNodeURI + "\n"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	info, err := d.AddSubscription(ctx, api.SubscriptionAdd{URL: srv.URL})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	p, _ := d.loadProfile("dis")
	p.Subscriptions[0].Disabled = true
	if err := profile.Save(d.paths.ProfileFile("dis"), p); err != nil {
		t.Fatal(err)
	}
	list, err := d.Subscriptions(ctx)
	// The cache still holds the body fetched before, but it is not counted.
	if err != nil || len(list) != 1 || !list[0].Disabled || list[0].NodeCount != 0 || list[0].Stale {
		t.Fatalf("subscriptions = %+v, %v", list, err)
	}
	// No cache on disk: an enabled subscription would be fetched here.
	for _, f := range []string{d.bodyPath(info.ID), d.metaPath(info.ID)} {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	before := hits.Load()
	asm, err := d.assemble(ctx, p, true)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	if len(asm.bodies) != 0 || hits.Load() != before {
		t.Fatalf("disabled subscription was read or fetched: bodies=%d fetches=%d", len(asm.bodies), hits.Load()-before)
	}
	res, err := d.ValidateProfile(ctx, marshalProfile(t, p))
	if err != nil || !res.OK || len(res.Errors) > 0 {
		t.Fatalf("member reference to a disabled subscription must validate: %+v, %v", res, err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGeoDownloadAndDelete(t *testing.T) {
	d := newEnv(t)
	ctx := context.Background()
	d.geoDL.Base = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewReader([]byte("SRS0123456789"))),
			Header:     http.Header{"Content-Length": []string{"13"}},
			Request:    r,
		}, nil
	})}
	ref, err := d.GeoDownload(ctx, api.GeoDownloadRequest{Items: []api.GeoRef{{Code: "ru", Kinds: []string{"ips"}}}})
	if err != nil {
		t.Fatalf("geo download: %v", err)
	}
	j := waitJob(t, d, ref.JobID)
	if j.State != api.JobDone {
		t.Fatalf("job: %+v", j)
	}
	if _, err := os.Stat(filepath.Join(d.paths.RuleSetsDir(), "geoip-ru.srs")); err != nil {
		t.Fatalf("srs not installed: %v", err)
	}

	p := testProfile("user", 1080)
	p.Routing.Rules = []routing.Rule{{ID: "r1", RuleSet: []string{"geoip-ru"}, Target: "proxy"}}
	writeActiveProfile(t, d, p)
	if err := d.DeleteRuleSet(ctx, "geoip-ru"); api.CodeOf(err) != api.CodeConflict {
		t.Fatalf("delete used: %v", err)
	}
}

func TestInstallCoreDataAndJob(t *testing.T) {
	d := newEnv(t)
	ctx := context.Background()
	data, err := os.ReadFile(makeArchive(t, "sing-box", fakeCoreScript("9.9.9")))
	if err != nil {
		t.Fatal(err)
	}
	ref, err := d.InstallCore(ctx, "sing-box", api.InstallCoreRequest{Data: data})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	j := waitJob(t, d, ref.JobID)
	if j.State != api.JobDone {
		t.Fatalf("job: %+v", j)
	}
	list, err := d.Cores(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range list.Items {
		if c.Name == "sing-box" && c.Current == "9.9.9" {
			found = true
		}
	}
	if !found {
		t.Fatalf("core not current: %+v", list)
	}
}

func TestDebugSnapshotLogs(t *testing.T) {
	d, _ := setupRuntime(t)
	ctx := context.Background()
	raw, err := d.RuntimeConfig(ctx)
	if err != nil {
		t.Fatalf("runtime config: %v", err)
	}
	if strings.Contains(string(raw), testUUID) {
		t.Fatal("runtime config leaked a uuid")
	}
	raw, err = d.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if strings.Contains(string(raw), testUUID) {
		t.Fatal("snapshot leaked a uuid")
	}
	d.AddLog(api.SourceDaemon, "hello from test")
	logs, err := d.Logs(ctx, 0, []string{api.SourceDaemon, api.SourceCore})
	if err != nil {
		t.Fatal(err)
	}
	seenDaemon, seenCore := false, false
	for _, l := range logs {
		if l.Source == api.SourceDaemon && strings.Contains(l.Line, "hello from test") {
			seenDaemon = true
		}
		if l.Source == api.SourceCore && strings.Contains(l.Line, "core-started") {
			seenCore = true
		}
	}
	if !seenDaemon || !seenCore {
		t.Fatalf("logs daemon=%v core=%v: %+v", seenDaemon, seenCore, logs)
	}
}

var _ = fmt.Sprintf

// TestDeleteManualNode removes the node from the profile and from every group
// that referenced it, and reports a clear error for anything else.
func TestDeleteManualNode(t *testing.T) {
	d := newEnv(t)
	ctx := context.Background()
	p := testProfile("p", 1080)
	p.Nodes = append(p.Nodes, profile.ManualNode{Name: "n2", URI: testNodeURI})
	p.Groups[0].Members = []string{"manual:n1", "manual:n2"}
	p.Groups = append(p.Groups, profile.Group{
		Tag:      "second",
		Strategy: profile.Sticky,
		Members:  []string{"manual:n1"},
	})
	writeActiveProfile(t, d, p)

	if err := d.DeleteNode(ctx, "n1"); err != nil {
		t.Fatalf("delete n1: %v", err)
	}
	got, err := profile.Load(d.paths.ProfileFile("p"))
	if err != nil {
		t.Fatalf("reload profile: %v", err)
	}
	if len(got.Nodes) != 1 || got.Nodes[0].Name != "n2" {
		t.Fatalf("nodes = %+v, want only n2", got.Nodes)
	}
	for _, g := range got.Groups {
		for _, m := range g.Members {
			if m == "manual:n1" {
				t.Fatalf("group %s still references manual:n1", g.Tag)
			}
		}
	}
	if len(got.Groups[0].Members) != 1 || got.Groups[0].Members[0] != "manual:n2" {
		t.Fatalf("group members = %v, want [manual:n2]", got.Groups[0].Members)
	}
	if len(got.Groups[1].Members) != 0 {
		t.Fatalf("second group members = %v, want empty", got.Groups[1].Members)
	}
	if err := d.DeleteNode(ctx, "n1"); api.CodeOf(err) != api.CodeNotFound {
		t.Fatalf("second delete = %v, want not_found", err)
	}
}

// TestDeleteSubscriptionNodeRefused: a node that the applied build takes from a
// subscription is not a manual node and is refused with its source named.
func TestDeleteSubscriptionNodeRefused(t *testing.T) {
	d := newEnv(t)
	writeActiveProfile(t, d, testProfile("p", 1080))
	d.mu.Lock()
	d.lastBuild = &configgen.BuildResult{Nodes: []subscription.Node{{Tag: "s1", Name: "S1", Source: "sub:sub1"}}}
	d.mu.Unlock()
	err := d.DeleteNode(context.Background(), "s1")
	if api.CodeOf(err) != api.CodeConflict {
		t.Fatalf("delete subscription node = %v, want conflict", err)
	}
	if !strings.Contains(err.Error(), "subscription sub1") {
		t.Fatalf("message = %q, want the subscription named", err)
	}
}
