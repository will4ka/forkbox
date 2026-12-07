package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"forkbox/internal/api"
	"forkbox/internal/profile"
)

var update = flag.Bool("update", false, "update golden files")

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden %s: %v (run with -update)", name, err)
	}
	if got != string(want) {
		t.Errorf("%s mismatch\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func TestRenderStatus(t *testing.T) {
	started := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	st := api.Status{
		Core: "sing-box-lx", CoreVersion: "1.12.0-lx1", State: "running",
		ActiveProfile: "work", Revision: "0123456789abcdef0123", AppliedRevision: "0123456789abcdef0123",
		Mode: "tun", PID: 4242, StartedAt: &started, UptimeSeconds: 3661,
		Inbounds: []api.InboundStatus{{Type: "tun", Port: 0}, {Type: "mixed", Port: 2080}},
		Warnings: []string{"группа proxy: стратегия приблизительна"},
	}
	checkGolden(t, "status.txt", renderStatus(st))

	st.Dirty = true
	st.LastError = "core exited: signal: killed"
	checkGolden(t, "status_error.txt", renderStatus(st))
}

func TestRenderNodes(t *testing.T) {
	nodes := []api.Node{
		{Tag: "nl-1", Name: "Amsterdam", Protocol: "vless", Group: "proxy", Delay: 84, Alive: true, Selected: true},
		{Tag: "de-1", Name: "Berlin", Protocol: "hysteria2", Group: "proxy", Alive: false, Error: "timeout"},
		{Tag: "direct", Name: "Direct", Protocol: "direct", Group: "direct", Alive: true},
	}
	checkGolden(t, "nodes.txt", renderNodes(nodes))
}

func TestRenderGroups(t *testing.T) {
	groups := []api.Group{
		{Tag: "proxy", Strategy: "fastest", Selected: "nl-1", Pool: 3, Outbounds: []string{"nl-1", "de-1", "fr-1"}},
		{Tag: "auto", Strategy: "round-robin", Pool: 2, Outbounds: []string{"a", "b"}, Warnings: []string{"пул урезан"}},
	}
	checkGolden(t, "groups.txt", renderGroups(groups))
}

func TestRenderProfiles(t *testing.T) {
	list := api.ProfilesList{Active: "work", Items: []api.ProfileSummary{
		{Name: "work", Description: "Рабочий", Core: "sing-box-lx", Revision: "0123456789abcdef0123", Active: true},
		{Name: "home", Description: "Дом", Core: "sing-box", Revision: "fedcba9876543210", Dirty: true},
	}}
	checkGolden(t, "profiles.txt", renderProfiles(list))
}

func TestRenderCores(t *testing.T) {
	list := api.CoresList{Recommended: "sing-box-lx", Items: []api.CoreInfo{
		{Name: "sing-box-lx", Title: "sing-box LX", Version: "1.12.0-lx1", Installed: []string{"1.12.0-lx1", "1.11.0-lx1"}, Current: "1.12.0-lx1", Recommended: true},
		{Name: "sing-box", Title: "sing-box upstream", Version: "1.12.0", Installed: []string{"1.12.0"}, Current: "1.12.0", UpdateAvailable: true},
		{Name: "Xray-core", Title: "Xray", Version: "25.9.11", Experimental: true},
		{Name: "mybox", Title: "My Box", Version: "2.3.4", Installed: []string{"2.3.4"}, Custom: true, Renderer: "sing-box", Source: "path", Path: "/usr/local/bin/mybox"},
	}}
	checkGolden(t, "cores.txt", renderCores(list))
}

// TestMain pins the local zone the golden files were written in: the
// renderers print times in time.Local, so a UTC runner would otherwise fail.
func TestMain(m *testing.M) {
	time.Local = time.FixedZone("MSK", 3*60*60)
	os.Exit(m.Run())
}

func TestRenderSubs(t *testing.T) {
	updated := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
	subs := []api.SubscriptionInfo{
		{ID: "work", Host: "sub.example.com", NodeCount: 12, UpdatedAt: &updated,
			UserInfo: &api.SubscriptionUserInfo{Upload: 1 << 30, Download: 4 << 30, Total: 100 << 30}},
		{ID: "old", Host: "x.example.net", NodeCount: 0, Stale: true, Error: "HTTP 403"},
		{ID: "off", Host: "off.example.org", NodeCount: 3, Disabled: true, Stale: true},
	}
	checkGolden(t, "subs.txt", renderSubs(subs))
}

func TestParseCSV(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"a,b", []string{"a", "b"}},
		{" a , b ,, a ", []string{"a", "b"}},
		{"single", []string{"single"}},
	}
	for _, c := range cases {
		got := parseCSV(c.in)
		if len(got) != len(c.want) {
			t.Fatalf("parseCSV(%q) = %v, want %v", c.in, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("parseCSV(%q) = %v, want %v", c.in, got, c.want)
			}
		}
	}
}

// startMockServer runs an api.Server on a temp socket and returns its path.
func startMockServer(t *testing.T, h http.Handler) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "control.sock")
	srv := api.NewServer(api.ServerOptions{SocketPath: sock}, h)
	if err := srv.Listen(); err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = srv.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		_ = srv.Close()
	})
	return sock
}

// testCmd builds a command carrying a context and discardable output.
func testCmd(t *testing.T) (*cobra.Command, *bytes.Buffer) {
	t.Helper()
	var errBuf bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(io.Discard)
	cmd.SetErr(&errBuf)
	cmd.SetContext(context.Background())
	return cmd, &errBuf
}

func TestWaitJob(t *testing.T) {
	old := jobPollInterval
	jobPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { jobPollInterval = old })

	var calls int32
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/jobs/j1", func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		job := api.Job{ID: "j1", Kind: api.JobCoreInstall, State: api.JobRunning,
			Progress: &api.Progress{ID: "sing-box-lx", Stage: "download", Downloaded: int64(n), Total: 2}}
		if n >= 2 {
			job.State = api.JobDone
			job.Result = json.RawMessage(`[]`)
		}
		_ = json.NewEncoder(w).Encode(job)
	})
	sock := startMockServer(t, mux)
	cmd, errBuf := testCmd(t)

	job, err := waitJob(cmd, api.NewClient(sock), api.JobRef{JobID: "j1"})
	if err != nil {
		t.Fatalf("waitJob: %v", err)
	}
	if job.State != api.JobDone {
		t.Fatalf("state = %q", job.State)
	}
	if atomic.LoadInt32(&calls) < 2 {
		t.Fatalf("calls = %d", calls)
	}
	if !strings.Contains(errBuf.String(), "скачано") {
		t.Errorf("progress not printed: %q", errBuf.String())
	}
}

func TestProgressLine(t *testing.T) {
	if got := progressLine(api.JobNodesTest, &api.Progress{ID: "nl-1", Downloaded: 42}); got != "тест нод: nl-1 — 42 мс" {
		t.Errorf("node test line = %q", got)
	}
	if got := progressLine(api.JobCoreInstall, &api.Progress{Stage: "switch"}); got != "переключение" {
		t.Errorf("switch line = %q", got)
	}
	if got := progressLine(api.JobCoreInstall, &api.Progress{Stage: "download", Downloaded: 5, Total: 10}); got != "скачивание: скачано 5 из 10" {
		t.Errorf("download line = %q", got)
	}
}

func TestWaitJobError(t *testing.T) {
	old := jobPollInterval
	jobPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { jobPollInterval = old })

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/jobs/j2", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.Job{ID: "j2", State: api.JobError, Error: "нет сети"})
	})
	sock := startMockServer(t, mux)
	cmd, _ := testCmd(t)

	_, err := waitJob(cmd, api.NewClient(sock), api.JobRef{JobID: "j2"})
	if err == nil || !strings.Contains(err.Error(), "нет сети") {
		t.Fatalf("err = %v", err)
	}
}

// runCLI executes the root command with args and returns stdout and stderr.
func runCLI(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var outBuf, errBuf bytes.Buffer
	rootCmd.SetOut(&outBuf)
	rootCmd.SetErr(&errBuf)
	rootCmd.SetArgs(args)
	err := rootCmd.Execute()
	return outBuf.String(), errBuf.String(), err
}

const testProfileYAML = `version: 1
name: work
core: sing-box-lx
groups:
  - tag: proxy
    strategy: fastest
    members: []
routing:
  final: proxy
  rules: []
`

func TestRoutingAddPreset(t *testing.T) {
	var gotIfMatch, gotType string
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/profile", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(api.ProfileDoc{
				Name: "work", YAML: testProfileYAML, ETag: "etag1", Active: true,
			})
		case http.MethodPut:
			gotIfMatch = r.Header.Get("If-Match")
			gotType = r.Header.Get("Content-Type")
			body, _ := io.ReadAll(r.Body)
			p, err := profile.Parse(body, "work", "request")
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if len(p.Routing.Rules) != 1 {
				http.Error(w, "expected one rule", http.StatusBadRequest)
				return
			}
			rule := p.Routing.Rules[0]
			if rule.Preset != "ads" || string(rule.Target) != "block" || rule.ID == "" {
				http.Error(w, "unexpected rule", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(api.ProfileDoc{
				Name: "work", Revision: "newrev", ETag: "etag2", Active: true,
			})
		}
	})
	sock := startMockServer(t, mux)

	out, _, err := runCLI(t, "routing", "add", "preset", "ads", "--target", "block", "--socket", sock)
	if err != nil {
		t.Fatalf("routing add: %v", err)
	}
	if !strings.Contains(out, "добавлено") {
		t.Errorf("output = %q", out)
	}
	if gotIfMatch != "etag1" {
		t.Errorf("If-Match = %q", gotIfMatch)
	}
	if !strings.Contains(gotType, "yaml") {
		t.Errorf("Content-Type = %q", gotType)
	}
}

func TestConfigGen(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "work.yaml")
	yaml := `version: 1
name: work
core: sing-box-lx
groups:
  - tag: proxy
    strategy: fastest
    members: ["manual:home"]
nodes:
  - name: home
    uri: "vless://11111111-1111-1111-1111-111111111111@example.com:443?security=tls&type=ws&path=%2Fws#home"
routing:
  final: proxy
  rules: []
`
	if err := os.WriteFile(file, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}

	out, errOut, err := runCLI(t, "config", "gen", "--file", file, "--core", "sing-box-lx")
	if err != nil {
		t.Fatalf("config gen: %v\n%s", err, errOut)
	}
	if !strings.Contains(errOut, "секреты") {
		t.Errorf("secret warning missing: %q", errOut)
	}
	var cfg struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal([]byte(out), &cfg); err != nil {
		t.Fatalf("config is not JSON: %v\n%s", err, out)
	}
	found := false
	for _, ob := range cfg.Outbounds {
		if ob["tag"] == "home" {
			found = true
			if ob["type"] != "vless" {
				t.Errorf("outbound type = %v", ob["type"])
			}
		}
	}
	if !found {
		t.Errorf("outbound with tag home not found")
	}
}
