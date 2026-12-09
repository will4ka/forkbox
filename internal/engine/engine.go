// Package engine manages the core process lifecycle: apply with rollback,
// supervision with backoff, readiness and health.
package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"forkbox/internal/core"
	"forkbox/internal/paths"
	"forkbox/internal/profile"
)

// State is the lifecycle state of the core.
type State string

// Lifecycle states.
const (
	Stopped  State = "stopped"
	Starting State = "starting"
	Running  State = "running"
	Degraded State = "degraded"
	Stopping State = "stopping"
	Error    State = "error"
)

// Status is a snapshot of the engine state.
type Status struct {
	State       State
	PID         int
	StartedAt   time.Time
	Restarts    int
	LastError   string
	Warnings    []string
	Revision    string
	Binary      string
	ConfigPath  string
	CoreVersion string
	RolledBack  bool
}

// Event is one supervisor event: state change, log line or process exit.
type Event struct {
	Type    string // "state", "log", "exit"
	State   State
	LogLine core.LogLine
	Err     string
}

// Options configures an Engine.
type Options struct {
	Paths        paths.Paths
	CoreName     string
	Adapter      core.Adapter
	Binary       string
	ClashListen  string
	ClashSecret  string
	Events       func(Event)
	ReadyTimeout time.Duration
	StopTimeout  time.Duration
	StableWindow time.Duration
	MaxRestarts  int
	HealthEvery  time.Duration
	LogLine      func(core.LogLine)
	Render       func() (core.RenderInput, error)
}

// ApplyResult reports the outcome of Apply.
type ApplyResult struct {
	Warnings   []string
	RolledBack bool
}

type lastGood struct {
	Core     string    `json:"core"`
	Binary   string    `json:"binary"`
	Config   []byte    `json:"config"`
	Revision string    `json:"revision"`
	SavedAt  time.Time `json:"saved_at"`
}

const (
	logRingSize     = 2000
	defaultReady    = 15 * time.Second
	defaultStop     = 5 * time.Second
	defaultStable   = 180 * time.Second
	defaultHealth   = 10 * time.Second
	defaultRestarts = 3
)

// Engine supervises one core process.
type Engine struct {
	opts Options

	mu       sync.Mutex
	st       Status
	runner   *core.Runner
	logs     []core.LogLine
	in       *core.RenderInput
	gen      int
	attempts int
	stopping bool
	stopCh   chan struct{}
}

// New builds an engine with defaults applied.
func New(opts Options) *Engine {
	if opts.ReadyTimeout <= 0 {
		opts.ReadyTimeout = defaultReady
	}
	if opts.StopTimeout <= 0 {
		opts.StopTimeout = defaultStop
	}
	if opts.StableWindow <= 0 {
		opts.StableWindow = defaultStable
	}
	if opts.MaxRestarts <= 0 {
		opts.MaxRestarts = defaultRestarts
	}
	if opts.HealthEvery <= 0 {
		opts.HealthEvery = defaultHealth
	}
	e := &Engine{opts: opts, stopCh: make(chan struct{})}
	e.st.State = Stopped
	return e
}

func (e *Engine) emit(ev Event) {
	if e.opts.Events != nil {
		e.opts.Events(ev)
	}
}

func (e *Engine) setState(s State, errStr string) {
	e.mu.Lock()
	e.st.State = s
	if errStr != "" {
		e.st.LastError = errStr
		e.st.RolledBack = false
	}
	ev := Event{Type: "state", State: s, Err: errStr}
	e.mu.Unlock()
	e.emit(ev)
}

// Status returns the current snapshot.
func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.st
	s.Warnings = append([]string(nil), e.st.Warnings...)
	return s
}

func (e *Engine) cfgPath() string {
	return filepath.Join(e.opts.Paths.CoreRunDir(e.opts.CoreName), "config.json")
}

// Binary is the core binary path this engine was built with.
func (e *Engine) Binary() string {
	return e.opts.Binary
}

// Apply renders and swaps the config, restarting the core with rollback.
func (e *Engine) Apply(ctx context.Context, revision string) (ApplyResult, error) {
	if e.opts.Render == nil {
		return ApplyResult{}, errors.New("engine: no render function")
	}
	if e.opts.Adapter == nil {
		return ApplyResult{}, errors.New("engine: no adapter")
	}
	in, err := e.opts.Render()
	if err != nil {
		return ApplyResult{}, err
	}
	cfg, warnings, err := e.opts.Adapter.Render(in)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("render: %w", err)
	}
	runDir := e.opts.Paths.CoreRunDir(e.opts.CoreName)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return ApplyResult{}, err
	}
	newPath := filepath.Join(runDir, "config.new.json")
	if err := os.WriteFile(newPath, cfg, 0o600); err != nil {
		return ApplyResult{}, err
	}
	e.mu.Lock()
	e.in = &in
	e.mu.Unlock()
	if err := e.opts.Adapter.Check(e.opts.Binary, newPath); err != nil {
		// The rejected config stays next to the running one for diagnosis: the
		// core owns the config semantics and may print nothing useful.
		failedPath := filepath.Join(runDir, "config.failed.json")
		if err2 := os.Rename(newPath, failedPath); err2 != nil {
			os.Remove(newPath)
			return ApplyResult{}, fmt.Errorf("core check (%s): %w", e.opts.Binary, err)
		}
		return ApplyResult{}, fmt.Errorf("core check (%s): %w (config kept at %s)", e.opts.Binary, err, failedPath)
	}
	e.saveLastGood(revision)
	e.mu.Lock()
	e.st.RolledBack = false
	e.st.LastError = ""
	e.mu.Unlock()
	if err := e.stop(ctx); err != nil {
		os.Remove(newPath)
		return ApplyResult{}, err
	}
	if err := os.Rename(newPath, e.cfgPath()); err != nil {
		os.Remove(newPath)
		return ApplyResult{}, err
	}
	res := ApplyResult{Warnings: warnings}
	if err := e.start(ctx); err != nil {
		if ok, rbErr := e.rollback(ctx, err.Error()); ok {
			res.RolledBack = true
			res.Warnings = append(res.Warnings, "rolled back to saved config: "+err.Error())
			return res, nil
		} else if rbErr != nil {
			if rbErr.Error() == err.Error() {
				// The same cause kills the old config too; say it once.
				return res, fmt.Errorf("%w (the previous config fails the same way, nothing is running)", err)
			}
			return res, fmt.Errorf("%v; rollback failed: %w", err, rbErr)
		}
		return res, err
	}
	e.mu.Lock()
	e.st.Revision = revision
	e.st.Warnings = append([]string(nil), warnings...)
	e.mu.Unlock()
	return res, nil
}

func (e *Engine) saveLastGood(revision string) {
	cfg, err := os.ReadFile(e.cfgPath())
	state := e.Status()
	if err != nil && state.State != Running {
		return
	}
	lg := lastGood{
		Core:     e.opts.CoreName,
		Binary:   e.opts.Binary,
		Config:   cfg,
		Revision: state.Revision,
		SavedAt:  time.Now(),
	}
	if err != nil {
		return
	}
	file := e.opts.Paths.LastGood()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return
	}
	data, err := json.Marshal(lg)
	if err != nil {
		return
	}
	tmp := fmt.Sprintf("%s.tmp-%d", file, time.Now().UnixNano())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, file)
}

func readLastGood(file string) (lastGood, error) {
	var lg lastGood
	data, err := os.ReadFile(file)
	if err != nil {
		return lg, err
	}
	err = json.Unmarshal(data, &lg)
	return lg, err
}

// rollback restores the saved config and binary, reporting whether it came
// up; cause is why the new config failed and stays visible in the state.
func (e *Engine) rollback(ctx context.Context, cause string) (bool, error) {
	lg, err := readLastGood(e.opts.Paths.LastGood())
	if err != nil {
		return false, err
	}
	if _, err := os.Stat(lg.Binary); err != nil {
		return false, err
	}
	runDir := e.opts.Paths.CoreRunDir(e.opts.CoreName)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return false, err
	}
	if err := os.WriteFile(e.cfgPath(), lg.Config, 0o600); err != nil {
		return false, err
	}
	if err := e.startWith(ctx, lg.Binary); err != nil {
		return false, err
	}
	e.mu.Lock()
	e.st.State = Degraded
	e.st.LastError = "rolled back to saved config: " + cause
	e.st.RolledBack = true
	e.mu.Unlock()
	e.emit(Event{Type: "state", State: Degraded, Err: e.st.LastError})
	return true, nil
}

// Start runs the current config.json.
func (e *Engine) Start(ctx context.Context) (err error) {
	if e.Status().State == Running {
		return nil
	}
	if _, statErr := os.Stat(e.cfgPath()); statErr != nil {
		return fmt.Errorf("engine: no config: %w", statErr)
	}
	return e.startWith(ctx, e.opts.Binary)
}

func (e *Engine) start(ctx context.Context) error { return e.startWith(ctx, e.opts.Binary) }

func (e *Engine) startWith(ctx context.Context, bin string) error {
	if bin == "" {
		return errors.New("engine: no core binary")
	}
	if e.opts.Adapter == nil {
		return errors.New("engine: no adapter")
	}
	e.mu.Lock()
	if e.stopping {
		e.mu.Unlock()
		return errors.New("engine: stopping")
	}
	e.gen++
	gen := e.gen
	stop := make(chan struct{})
	e.stopCh = stop
	e.runner = nil
	e.attempts = 0
	e.st.Restarts = 0
	e.mu.Unlock()
	if _, err := e.launch(gen, stop, bin, e.cfgPath()); err != nil {
		return err
	}
	return nil
}

// launch starts one process, waits for readiness and arms supervision.
func (e *Engine) launch(gen int, stop chan struct{}, bin, cfg string) (*core.Runner, error) {
	e.setState(Starting, "")
	r := &core.Runner{
		Bin:  bin,
		Args: e.opts.Adapter.Args(cfg),
		Dir:  filepath.Dir(cfg),
		OnLine: func(l core.LogLine) {
			e.mu.Lock()
			e.logs = append(e.logs, l)
			if len(e.logs) > logRingSize {
				e.logs = e.logs[len(e.logs)-logRingSize:]
			}
			cb := e.opts.LogLine
			e.mu.Unlock()
			if cb != nil {
				cb(l)
			}
			e.emit(Event{Type: "log", LogLine: l})
		},
	}
	if err := r.Start(context.Background()); err != nil {
		e.setState(Error, err.Error())
		return r, err
	}
	now := time.Now()
	e.mu.Lock()
	e.runner = r
	e.st.PID = r.PID()
	e.st.Binary = bin
	e.st.ConfigPath = cfg
	e.st.StartedAt = now
	e.st.State = Starting
	e.mu.Unlock()
	if err := e.waitReady(r); err != nil {
		stopRunner(r)
		e.setState(Error, err.Error())
		return r, err
	}
	e.mu.Lock()
	e.st.State = Running
	e.st.LastError = ""
	e.mu.Unlock()
	e.emit(Event{Type: "state", State: Running})
	e.armHealth(gen, stop, r)
	go e.supervise(gen, stop, bin, cfg, r)
	return r, nil
}

// coreExitError names why the core died on startup: its last FATAL line,
// with the boilerplate prefix removed, is the reason the user needs.
func coreExitError(r *core.Runner) error {
	return exitReason(r.Lines())
}

// exitReason is coreExitError over captured core lines.
func exitReason(lines []core.LogLine) error {
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i].Line)
		if i := strings.Index(line, "FATAL"); i >= 0 {
			line = line[i:]
			line = strings.TrimSpace(strings.TrimPrefix(line, "FATAL[0000]"))
			for _, wrap := range []string{"start service: ", "start inbound: ", "post-start inbound: "} {
				line = strings.TrimPrefix(line, wrap)
			}
			return fmt.Errorf("core exited during startup: %s%s", line, exitHint(line))
		}
	}
	return errors.New("core exited during startup")
}

// exitHint says what the common startup failures usually mean: another
// proxy client on the same machine holds the port or the routes.
func exitHint(fatal string) string {
	switch {
	case strings.Contains(fatal, "address already in use"):
		return " (another program already listens on this port; see ss -ltnp)"
	case strings.Contains(fatal, "set routes"):
		return " (another VPN client is running; disconnect it first)"
	}
	return ""
}

// waitReady waits for the first inbound port or a short liveness window.
func (e *Engine) waitReady(r *core.Runner) error {
	timeout := time.After(e.opts.ReadyTimeout)
	ports := e.ReadyPorts()
	if len(ports) == 0 {
		t := time.NewTimer(700 * time.Millisecond)
		defer t.Stop()
		select {
		case <-r.Done():
			return coreExitError(r)
		case <-t.C:
			return nil
		case <-timeout:
			return errors.New("core did not stay up")
		}
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-r.Done():
			return coreExitError(r)
		case <-timeout:
			return errors.New("core did not become ready in time")
		case <-tick.C:
			conn, err := net.DialTimeout("tcp", ports[0], 200*time.Millisecond)
			if err == nil {
				conn.Close()
				return nil
			}
		}
	}
}

func stopRunner(r *core.Runner) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = r.Stop(ctx)
}

// supervise restarts the core after unplanned exits with exponential backoff.
func (e *Engine) supervise(gen int, stop chan struct{}, bin, cfg string, r *core.Runner) {
	for {
		select {
		case <-stop:
			return
		case <-r.Done():
		}
		err := r.Wait()
		errStr := ""
		if err != nil {
			errStr = err.Error()
		}
		e.emit(Event{Type: "exit", Err: errStr})
		e.mu.Lock()
		if e.gen != gen || e.stopping || e.st.State == Stopping || e.st.State == Stopped {
			e.mu.Unlock()
			return
		}
		uptime := time.Since(e.st.StartedAt)
		if uptime > e.opts.StableWindow {
			e.attempts = 1
		} else {
			e.attempts++
		}
		e.st.Restarts++
		attempts := e.attempts
		e.mu.Unlock()
		if attempts > e.opts.MaxRestarts {
			e.setState(Degraded, fmt.Sprintf("core exited %d times", attempts))
			return
		}
		e.setState(Starting, "")
		backoff := time.Second << attempts
		if backoff > 8*time.Second {
			backoff = 8 * time.Second
		}
		t := time.NewTimer(backoff)
		select {
		case <-stop:
			t.Stop()
			return
		case <-t.C:
		}
		e.mu.Lock()
		alive := e.gen == gen && !e.stopping
		e.mu.Unlock()
		if !alive {
			return
		}
		nr, lerr := e.launch(gen, stop, bin, cfg)
		if lerr != nil && nr == nil {
			return
		}
		r = nr
	}
}

// armHealth dials the inbound ports and kills a wedged core after 3 misses.
func (e *Engine) armHealth(gen int, stop chan struct{}, r *core.Runner) {
	if e.opts.HealthEvery <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(e.opts.HealthEvery)
		defer ticker.Stop()
		misses := 0
		for {
			select {
			case <-stop:
				return
			case <-r.Done():
				return
			case <-ticker.C:
			}
			e.mu.Lock()
			running := e.st.State == Running
			ports := e.portsLocked()
			e.mu.Unlock()
			if !running || len(ports) == 0 {
				continue
			}
			conn, err := net.DialTimeout("tcp", ports[0], time.Second)
			if err != nil {
				misses++
				if misses >= 3 {
					_ = syscall.Kill(-r.PID(), syscall.SIGKILL)
					return
				}
				continue
			}
			conn.Close()
			misses = 0
		}
	}()
}

// Stop terminates the core in an orderly way.
func (e *Engine) Stop(ctx context.Context) error { return e.stop(ctx) }

func (e *Engine) stop(ctx context.Context) error {
	e.mu.Lock()
	if e.runner == nil && e.st.State == Stopped {
		e.mu.Unlock()
		return nil
	}
	e.stopping = true
	e.gen++
	close(e.stopCh)
	r := e.runner
	e.mu.Unlock()
	e.setState(Stopping, "")
	stopCtx, cancel := context.WithTimeout(ctx, e.opts.StopTimeout)
	defer cancel()
	if r != nil {
		_ = r.Stop(stopCtx)
	}
	e.mu.Lock()
	e.runner = nil
	e.st.PID = 0
	e.st.State = Stopped
	e.stopping = false
	e.mu.Unlock()
	e.emit(Event{Type: "state", State: Stopped})
	return nil
}

// Restart stops and starts the core without re-rendering the config.
func (e *Engine) Restart(ctx context.Context, revision string) error {
	if err := e.stop(ctx); err != nil {
		return err
	}
	if err := e.Start(ctx); err != nil {
		return err
	}
	e.mu.Lock()
	e.st.Revision = revision
	e.mu.Unlock()
	return nil
}

// Logs returns the captured core output ring.
func (e *Engine) Logs() []core.LogLine {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]core.LogLine, len(e.logs))
	copy(out, e.logs)
	return out
}

func (e *Engine) portsLocked() []string {
	if e.in == nil || e.in.Profile == nil {
		return nil
	}
	var ports []string
	add := func(p profile.PortInbound) {
		if !p.Enabled || p.Port <= 0 {
			return
		}
		host := p.Listen
		if host == "" {
			host = "127.0.0.1"
		}
		ports = append(ports, net.JoinHostPort(host, strconv.Itoa(p.Port)))
	}
	add(e.in.Profile.Inbounds.Mixed)
	add(e.in.Profile.Inbounds.HTTP)
	add(e.in.Profile.Inbounds.Socks)
	return ports
}

// ReadyPorts lists host:port of the enabled inbound listeners.
func (e *Engine) ReadyPorts() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.portsLocked()
}
