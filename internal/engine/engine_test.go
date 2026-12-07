package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"forkbox/internal/core"
	"forkbox/internal/paths"
	"forkbox/internal/profile"
)

type fakeAdapter struct{}

func (fakeAdapter) Name() string            { return "fake" }
func (fakeAdapter) Capabilities() core.Caps { return core.Caps{} }
func (fakeAdapter) Render(in core.RenderInput) ([]byte, []string, error) {
	marker := ""
	if in.Profile != nil {
		marker = in.Profile.Description
	}
	return []byte(fmt.Sprintf(`{"marker":%q}`, marker)), nil, nil
}
func (fakeAdapter) Args(cfg string) []string      { return []string{"run", cfg} }
func (fakeAdapter) CheckArgs(cfg string) []string { return []string{"check", cfg} }
func (fakeAdapter) Check(bin, cfg string) error {
	return exec.Command(bin, "check", cfg).Run()
}

const fakeBin = `#!/bin/sh
cmd="$1"; cfg="$2"
case "$cmd" in
  check)
    if grep -q FAIL "$cfg"; then exit 1; fi
    exit 0
    ;;
  run)
    echo "core run"
    if grep -q CRASH "$cfg"; then exit 1; fi
    if grep -q FLAP "$cfg"; then sleep 0.9; exit 1; fi
    exec sleep 30
    ;;
esac
exit 2
`

func writeFakeBin(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fake-core")
	if err := os.WriteFile(p, []byte(fakeBin), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

type collector struct {
	mu     sync.Mutex
	events []Event
}

func (c *collector) add(ev Event) {
	c.mu.Lock()
	c.events = append(c.events, ev)
	c.mu.Unlock()
}

func (c *collector) states() []State {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []State
	for _, ev := range c.events {
		if ev.Type == "state" {
			out = append(out, ev.State)
		}
	}
	return out
}

func hasState(states []State, s State) bool {
	for _, x := range states {
		if x == s {
			return true
		}
	}
	return false
}

func newTestEngine(t *testing.T) (*Engine, *string, *collector) {
	t.Helper()
	bin := writeFakeBin(t)
	dir := t.TempDir()
	marker := "good"
	col := &collector{}
	e := New(Options{
		Paths:        paths.Paths{ConfigDir: filepath.Join(dir, "etc"), DataDir: filepath.Join(dir, "lib"), RunDir: filepath.Join(dir, "run")},
		CoreName:     "fake",
		Adapter:      fakeAdapter{},
		Binary:       bin,
		Events:       col.add,
		ReadyTimeout: 2 * time.Second,
		StopTimeout:  time.Second,
		StableWindow: time.Second,
		MaxRestarts:  2,
		HealthEvery:  200 * time.Millisecond,
		Render: func() (core.RenderInput, error) {
			return core.RenderInput{Profile: &profile.Profile{Description: marker}}, nil
		},
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		e.Stop(ctx)
	})
	return e, &marker, col
}

func waitState(t *testing.T, e *Engine, want State, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if e.Status().State == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("state %s not reached, last %+v", want, e.Status())
}

func TestApplyCheckFailureKeepsRunning(t *testing.T) {
	e, marker, _ := newTestEngine(t)
	*marker = "good"
	res, err := e.Apply(context.Background(), "rev-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.RolledBack {
		t.Fatal("unexpected rollback")
	}
	st := e.Status()
	if st.State != Running || st.Revision != "rev-1" || st.PID <= 0 {
		t.Fatalf("status %+v", st)
	}
	pid := st.PID
	*marker = "FAIL"
	if _, err := e.Apply(context.Background(), "rev-2"); err == nil {
		t.Fatal("expected check failure")
	} else if !strings.Contains(err.Error(), "config.failed.json") {
		t.Fatalf("check error must name the kept config: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(e.cfgPath()), "config.new.json")); !os.IsNotExist(err) {
		t.Fatalf("config.new.json must not survive a failed check: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(filepath.Dir(e.cfgPath()), "config.failed.json")); err != nil || !strings.Contains(string(data), "FAIL") {
		t.Fatalf("rejected config must be kept for diagnosis: %v", err)
	}
	st = e.Status()
	if st.State != Running || st.PID != pid || st.Revision != "rev-1" {
		t.Fatalf("running core was disturbed: %+v", st)
	}
	if len(e.Logs()) == 0 {
		t.Fatal("no core logs captured")
	}
}

func TestApplyGoodRestartsAndUpdatesRevision(t *testing.T) {
	e, marker, col := newTestEngine(t)
	*marker = "first"
	if _, err := e.Apply(context.Background(), "rev-a"); err != nil {
		t.Fatal(err)
	}
	first := e.Status().PID
	*marker = "second"
	if _, err := e.Apply(context.Background(), "rev-b"); err != nil {
		t.Fatal(err)
	}
	st := e.Status()
	if st.State != Running || st.Revision != "rev-b" || st.PID == first || st.Restarts != 0 {
		t.Fatalf("status %+v (first pid %d)", st, first)
	}
	states := col.states()
	for _, want := range []State{Starting, Running, Stopping, Stopped} {
		if !hasState(states, want) {
			t.Fatalf("missing state %s in %v", want, states)
		}
	}
}

func TestApplyCrashedRunRollsBack(t *testing.T) {
	e, marker, _ := newTestEngine(t)
	*marker = "good"
	if _, err := e.Apply(context.Background(), "rev-good"); err != nil {
		t.Fatal(err)
	}
	*marker = "CRASH"
	res, err := e.Apply(context.Background(), "rev-bad")
	if err != nil {
		t.Fatalf("rollback should succeed: %v", err)
	}
	if !res.RolledBack {
		t.Fatal("expected rollback")
	}
	if len(res.Warnings) == 0 || !strings.Contains(strings.Join(res.Warnings, ","), "rolled back") {
		t.Fatalf("warnings %v", res.Warnings)
	}
	st := e.Status()
	if st.State != Degraded || !st.RolledBack || st.PID <= 0 {
		t.Fatalf("status %+v", st)
	}
	if st.Revision != "rev-good" {
		t.Fatalf("revision %q", st.Revision)
	}
}

func TestSupervisionStopsAfterMaxRestarts(t *testing.T) {
	e, _, col := newTestEngine(t)
	runDir := e.opts.Paths.CoreRunDir("fake")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "config.json"), []byte(`{"marker":"FLAP"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitState(t, e, Running, 2*time.Second)
	waitState(t, e, Degraded, 25*time.Second)
	st := e.Status()
	if !strings.Contains(st.LastError, "exited") {
		t.Fatalf("last error %q", st.LastError)
	}
	if st.Restarts < 1 {
		t.Fatalf("restarts %d", st.Restarts)
	}
	states := col.states()
	for _, want := range []State{Starting, Running, Degraded} {
		if !hasState(states, want) {
			t.Fatalf("missing state %s in %v", want, states)
		}
	}
}

func TestStartWithoutConfig(t *testing.T) {
	e, _, _ := newTestEngine(t)
	if err := e.Start(context.Background()); err == nil {
		t.Fatal("expected error")
	}
}

func TestReadyPorts(t *testing.T) {
	e, _, _ := newTestEngine(t)
	e.mu.Lock()
	e.in = &core.RenderInput{Profile: &profile.Profile{Inbounds: profile.Inbounds{
		Mixed: profile.PortInbound{Enabled: true, Port: 2080},
		HTTP:  profile.PortInbound{Enabled: true, Listen: "127.0.0.2", Port: 2081},
		Socks: profile.PortInbound{Enabled: false, Port: 2082},
	}}}
	e.mu.Unlock()
	ports := e.ReadyPorts()
	if len(ports) != 2 || ports[0] != "127.0.0.1:2080" || ports[1] != "127.0.0.2:2081" {
		t.Fatalf("ports %v", ports)
	}
}

// The startup error carries the core's own FATAL reason, stripped of the
// log-level prefix and the generic "start service" wrapper.
func TestExitReasonCarriesFatalLine(t *testing.T) {
	lines := []core.LogLine{
		{Line: "INFO[0000] inbound/tun[tun-in]: started at tun0"},
		{Line: "FATAL[0000] start service: start inbound: start inbound/mixed[mixed-in]: listen tcp 127.0.0.1:2080: bind: address already in use"},
	}
	err := exitReason(lines)
	want := "core exited during startup: start inbound/mixed[mixed-in]: listen tcp 127.0.0.1:2080: bind: address already in use (another program already listens on this port; see ss -ltnp)"
	if err == nil || err.Error() != want {
		t.Fatalf("exitReason = %v, want %q", err, want)
	}
	if err := exitReason([]core.LogLine{{Line: "INFO[0000] hello"}}); err == nil || err.Error() != "core exited during startup" {
		t.Fatalf("exitReason without FATAL = %v, want the generic message", err)
	}
}
