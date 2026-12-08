// Package daemon is the forkboxd service: profiles, subscriptions, rule sets,
// cores, the engine lifecycle and the business logic behind the Control API.
//
// daemon.go is the fixed skeleton of the package: the constructor and the
// process-level methods keep their signatures because cmd/forkboxd is written
// against them in parallel. Implementation files add fields and methods.
package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"forkbox/internal/api"
	"forkbox/internal/configgen"
	"forkbox/internal/core"
	"forkbox/internal/core/mihomo"
	"forkbox/internal/core/singbox"
	"forkbox/internal/engine"
	"forkbox/internal/geo"
	"forkbox/internal/netdial"
	"forkbox/internal/paths"
	"forkbox/internal/state"
	"forkbox/internal/subscription"
)

const (
	defaultClashListen = "127.0.0.1:2090"
	defaultPollEvery   = 2 * time.Second
	defaultTimeout     = 30 * time.Second
	logRingSize        = 2000
	jobRetention       = 10 * time.Minute
)

// Options configures the daemon. Zero values select the defaults.
type Options struct {
	Paths       paths.Paths   // roots; zero value means paths.Default()
	ClashListen string        // host:port of the core clash API, default 127.0.0.1:2090
	PollEvery   time.Duration // clash API polling interval, default 2s
	Group       string        // group allowed to reach the control socket, optional
	GroupRW     bool          // make the control socket group-accessible
}

// Daemon implements api.Service.
type Daemon struct {
	opts  Options
	paths paths.Paths

	mu      sync.Mutex
	applyMu sync.Mutex

	st   *state.State
	hub  *api.Hub
	inst *core.Installer

	manifest *core.Manifest
	adapters map[string]core.Adapter
	catalog  *geo.Catalog
	geoDL    *geo.Downloader
	fetcher  *subscription.Fetcher

	// customMu serializes custom-cores.yaml reads and writes; customHTTP is
	// the client of custom core downloads (overridable in tests).
	customMu   sync.Mutex
	customHTTP *http.Client

	eng       *engine.Engine
	engCore   string
	lastInput core.RenderInput
	lastBuild *configgen.BuildResult
	rt        runtimeState
	jobs      map[string]*job
	logs      []api.LogEntry
	subErr    map[string]string
	versions  map[string]string
	counts    map[string]nodeCount
	wg        sync.WaitGroup
}

// New builds the daemon, loads persisted state and prepares directories. It
// does not start the core.
func New(opts Options) (*Daemon, error) {
	if opts.Paths == (paths.Paths{}) {
		opts.Paths = paths.Default()
	}
	if opts.ClashListen == "" {
		opts.ClashListen = defaultClashListen
	}
	if opts.PollEvery <= 0 {
		opts.PollEvery = defaultPollEvery
	}
	d := &Daemon{
		opts:     opts,
		paths:    opts.Paths,
		hub:      api.NewHub(256),
		adapters: map[string]core.Adapter{},
		jobs:     map[string]*job{},
		subErr:   map[string]string{},
		versions: map[string]string{},
		counts:   map[string]nodeCount{},
	}
	d.rt.nodeErr = map[string]string{}
	for _, dir := range []string{
		d.paths.ProfilesDir(), d.paths.DataDir, d.paths.CacheDir(),
		d.paths.RuleSetsDir(), d.paths.CoresDir(), d.paths.RunDir,
	} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("daemon: create %s: %w", dir, err)
		}
	}
	st, err := state.Load(d.paths.StateFile())
	if err != nil {
		return nil, err
	}
	d.st = st
	if d.st.ClashSecret == "" {
		secret, err := randomHex(16)
		if err != nil {
			return nil, err
		}
		d.st.ClashSecret = secret
		if err := state.Save(d.paths.StateFile(), d.st); err != nil {
			return nil, err
		}
	}
	manifest, err := core.LoadManifest()
	if err != nil {
		return nil, fmt.Errorf("daemon: %w", err)
	}
	d.manifest = manifest
	for _, ad := range singbox.Adapters() {
		d.adapters[ad.Name()] = ad
	}
	for _, ad := range mihomo.Adapters() {
		d.adapters[ad.Name()] = ad
	}
	catalog, err := geo.Load()
	if err != nil {
		return nil, fmt.Errorf("daemon: %w", err)
	}
	d.catalog = catalog
	httpClient := netdial.NewClient(netdial.Options{Timeout: defaultTimeout})
	d.inst = &core.Installer{
		CoresDir: d.paths.CoresDir(),
		Client:   httpClient,
		Manifest: manifest,
	}
	d.customHTTP = httpClient
	d.geoDL = &geo.Downloader{
		Base:    httpClient,
		Dir:     d.paths.RuleSetsDir(),
		Catalog: catalog,
		CustomURL: func(id string) (string, bool) {
			p, err := d.activeProfile()
			if err != nil {
				return "", false
			}
			for _, rs := range p.RuleSets {
				if rs.ID == id {
					return rs.URL, true
				}
			}
			return "", false
		},
	}
	d.fetcher = &subscription.Fetcher{
		Client:   httpClient,
		CacheDir: d.paths.CacheDir(),
		HWIDFile: filepath.Join(d.paths.DataDir, "hwid"),
	}
	return d, nil
}

// Run restores the persisted runtime state, starts the background loops and
// blocks until ctx is cancelled.
func (d *Daemon) Run(ctx context.Context) error {
	d.restore(ctx)
	d.wg.Add(3)
	go d.pollLoop(ctx)
	go d.refreshLoop(ctx)
	go d.testLoop(ctx)
	<-ctx.Done()
	d.wg.Wait()
	return nil
}

// Events is the SSE hub exposed at /v1/events and used by the log follow stream.
func (d *Daemon) Events() *api.Hub {
	return d.hub
}

// Close stops the core if it is running and persists state.
func (d *Daemon) Close() error {
	d.applyMu.Lock()
	defer d.applyMu.Unlock()
	d.mu.Lock()
	eng := d.eng
	d.mu.Unlock()
	if eng == nil {
		return nil
	}
	if eng.Status().State == engine.Stopped {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return eng.Stop(ctx)
}

// restore brings the core up from the last applied config without rendering.
func (d *Daemon) restore(ctx context.Context) {
	d.applyMu.Lock()
	defer d.applyMu.Unlock()
	d.mu.Lock()
	running := d.st.Running
	coreName := d.st.Core
	applied := d.st.AppliedRevision
	d.mu.Unlock()
	if !running || coreName == "" {
		return
	}
	if _, err := os.Stat(d.configPath(coreName)); err != nil {
		return
	}
	ad, ok := d.adapterFor(coreName)
	if !ok {
		d.AddLog(api.SourceDaemon, "restore: core %s has no adapter", coreName)
		return
	}
	eng, err := d.engineFor(coreName, ad)
	if err != nil {
		d.AddLog(api.SourceDaemon, "restore: %v", err)
		d.publishState()
		return
	}
	// Render before the start: the API may be polled the moment the core
	// reports running, and the node list must describe it by then.
	derived := d.derivedFor(ctx, applied)
	if err := eng.Start(ctx); err != nil {
		d.AddLog(api.SourceDaemon, "restore: %v", err)
		d.publishState()
		return
	}
	d.mu.Lock()
	if derived != nil {
		d.lastBuild, d.lastInput = derived.build, derived.input
	}
	d.mu.Unlock()
	d.publishState()
}

// derivedFor renders the active profile without side effects and returns the
// result only while it still hashes to the applied revision: the saved config
// cannot be described by a profile that changed after it was applied.
func (d *Daemon) derivedFor(ctx context.Context, applied string) *assembled {
	p, err := d.activeProfile()
	if err != nil {
		return nil
	}
	a, err := d.assemble(ctx, p, false)
	if err != nil {
		return nil
	}
	if a.revision != applied {
		d.AddLog(api.SourceDaemon, "restore: profile %s changed since the applied revision; apply to refresh nodes", p.Name)
		return nil
	}
	return a
}

func (d *Daemon) configPath(coreName string) string {
	return filepath.Join(d.paths.CoreRunDir(coreName), "config.json")
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("daemon: random: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// saveStateLocked persists the state; d.mu must be held.
func (d *Daemon) saveStateLocked() {
	if err := state.Save(d.paths.StateFile(), d.st); err != nil {
		// Persisting is best effort: the in-memory state stays authoritative.
		d.logLocked(api.SourceDaemon, "state save failed: %v", err)
	}
}

func (d *Daemon) publishState() {
	st, _ := d.Status(context.Background())
	d.hub.Publish(api.EventState, st)
}

// coreVersion returns the installed version of a core, or "" when absent.
func (d *Daemon) coreVersion(name string) string {
	if name == "" {
		return ""
	}
	d.mu.Lock()
	if v, ok := d.versions[name]; ok {
		d.mu.Unlock()
		return v
	}
	d.mu.Unlock()
	_, v, err := d.coreBinary(name)
	if err != nil {
		return ""
	}
	d.mu.Lock()
	d.versions[name] = v
	d.mu.Unlock()
	return v
}
