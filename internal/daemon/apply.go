package daemon

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"time"

	"forkbox/internal/api"
	"forkbox/internal/core"
	"forkbox/internal/engine"
	"forkbox/internal/profile"
)

// engineFor returns an engine for the named core, replacing one for another
// core or creating it on first use.
func (d *Daemon) engineFor(coreName string, ad core.Adapter) (*engine.Engine, error) {
	d.mu.Lock()
	if d.eng != nil && d.engCore == coreName {
		eng := d.eng
		d.mu.Unlock()
		// Re-resolve the binary: installing a newer core version over an
		// active profile must take effect without a daemon restart.
		binary, version, err := d.coreBinary(coreName)
		if err != nil || eng.Binary() == binary {
			return eng, nil // keep the working engine if resolution fails
		}
		_ = eng.Stop(context.Background())
		d.mu.Lock()
		d.eng = nil
		d.versions[coreName] = version
		d.mu.Unlock()
		return d.engineFor(coreName, ad)
	}
	old := d.eng
	d.mu.Unlock()
	if old != nil {
		_ = old.Stop(context.Background())
	}
	binary, version, err := d.coreBinary(coreName) // resolves manifest and custom cores
	if err != nil {
		return nil, api.Fail(api.CodeUnavailable, err, "core %s is not installed", coreName)
	}
	d.mu.Lock()
	d.versions[coreName] = version
	secret := d.st.ClashSecret
	d.mu.Unlock()
	eng := engine.New(engine.Options{
		Paths:        d.paths,
		CoreName:     coreName,
		Adapter:      ad,
		Binary:       binary,
		ClashListen:  d.opts.ClashListen,
		ClashSecret:  secret,
		ReadyTimeout: 15 * time.Second,
		StopTimeout:  5 * time.Second,
		StableWindow: 180 * time.Second,
		MaxRestarts:  3,
		HealthEvery:  10 * time.Second,
		Events: func(ev engine.Event) {
			switch ev.Type {
			case "state":
				if ev.Err != "" {
					d.AddLog(api.SourceDaemon, "core state %s: %s", ev.State, ev.Err)
				} else {
					d.AddLog(api.SourceDaemon, "core state %s", ev.State)
				}
				d.publishState()
			case "exit":
				d.AddLog(api.SourceDaemon, "core exited: %s", ev.Err)
			}
		},
		LogLine: func(l core.LogLine) {
			d.hub.Publish(api.EventLog, api.LogEntry{Time: l.Time, Source: api.SourceCore, Line: l.Line})
		},
		Render: func() (core.RenderInput, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			if d.lastInput.Profile == nil {
				return core.RenderInput{}, errors.New("daemon: no render input")
			}
			return d.lastInput, nil
		},
	})
	d.mu.Lock()
	d.eng = eng
	d.engCore = coreName
	d.mu.Unlock()
	return eng, nil
}

// applyLocked renders, checks and applies the profile. The caller holds applyMu.
func (d *Daemon) applyLocked(ctx context.Context, p *profile.Profile) (api.ApplyResult, error) {
	a, err := d.assemble(ctx, p, true)
	if err != nil {
		d.publishState()
		return api.ApplyResult{Error: err.Error()}, err
	}
	if len(a.missing) > 0 {
		err := api.Fail(api.CodeInvalid, nil,
			"missing rule sets: %s — download them first", strings.Join(a.missing, ", "))
		d.publishState()
		return api.ApplyResult{Error: err.Error()}, err
	}
	ad, ok := d.adapterFor(p.Core)
	if !ok {
		err := api.Fail(api.CodeUnsupported, nil, "unsupported core %s has no adapter yet", p.Core)
		return api.ApplyResult{Error: err.Error()}, err
	}
	d.mu.Lock()
	d.lastInput = a.input
	d.mu.Unlock()
	eng, err := d.engineFor(p.Core, ad)
	if err != nil {
		d.publishState()
		return api.ApplyResult{Error: err.Error()}, err
	}
	res, err := eng.Apply(ctx, a.revision)
	if err != nil {
		d.publishState()
		return api.ApplyResult{OK: false, Revision: a.revision, Error: err.Error()}, err
	}
	warnings := res.Warnings
	if w := dnsResilienceWarning(p); w != "" {
		warnings = append(append([]string(nil), warnings...), w)
	}
	version := d.coreVersion(p.Core)
	d.mu.Lock()
	if !res.RolledBack {
		d.st.AppliedRevision = a.revision
	}
	d.st.Core = p.Core
	d.st.CoreVersion = version
	d.st.Running = true
	d.saveStateLocked()
	d.lastBuild = a.build
	d.mu.Unlock()
	d.publishState()
	return api.ApplyResult{
		OK:         !res.RolledBack,
		Revision:   a.revision,
		Warnings:   warnings,
		RolledBack: res.RolledBack,
	}, nil
}

// Apply renders, checks and restarts the core with the active profile.
func (d *Daemon) Apply(ctx context.Context) (api.ApplyResult, error) {
	d.applyMu.Lock()
	defer d.applyMu.Unlock()
	p, err := d.activeProfile()
	if err != nil {
		return api.ApplyResult{}, err
	}
	return d.applyLocked(ctx, p)
}

// Up starts the applied config, or applies when there is none or it is dirty.
func (d *Daemon) Up(ctx context.Context) (api.ApplyResult, error) {
	d.applyMu.Lock()
	defer d.applyMu.Unlock()
	d.mu.Lock()
	applied := d.st.AppliedRevision
	coreName := d.st.Core
	eng := d.eng
	d.mu.Unlock()
	if eng != nil && eng.Status().State == engine.Running {
		return api.ApplyResult{OK: true, Revision: applied}, nil
	}
	p, err := d.activeProfile()
	if err != nil {
		return api.ApplyResult{}, err
	}
	rev := d.revision(p)
	if coreName != "" && rev != "" && rev == applied {
		if _, err := os.Stat(d.configPath(coreName)); err == nil {
			ad, ok := d.adapterFor(coreName)
			if !ok {
				return api.ApplyResult{}, api.Fail(api.CodeUnsupported, nil,
					"unsupported core %s has no adapter yet", coreName)
			}
			eng, err := d.engineFor(coreName, ad)
			if err != nil {
				return api.ApplyResult{}, err
			}
			if err := eng.Start(ctx); err != nil {
				d.publishState()
				return api.ApplyResult{}, api.Fail(api.CodeUnavailable, err, "start core")
			}
			d.mu.Lock()
			d.st.Running = true
			d.saveStateLocked()
			d.mu.Unlock()
			d.publishState()
			return api.ApplyResult{OK: true, Revision: applied}, nil
		}
	}
	return d.applyLocked(ctx, p)
}

// Down stops the core and keeps the applied revision.
func (d *Daemon) Down(ctx context.Context) (api.Status, error) {
	d.applyMu.Lock()
	defer d.applyMu.Unlock()
	d.mu.Lock()
	eng := d.eng
	d.mu.Unlock()
	if eng != nil {
		if err := eng.Stop(ctx); err != nil {
			st, _ := d.Status(ctx)
			return st, api.Fail(api.CodeInternal, err, "stop core")
		}
	}
	d.mu.Lock()
	d.st.Running = false
	d.saveStateLocked()
	d.mu.Unlock()
	d.publishState()
	return d.Status(ctx)
}

// Restart restarts the applied config, or applies when there is none.
func (d *Daemon) Restart(ctx context.Context) (api.ApplyResult, error) {
	d.applyMu.Lock()
	defer d.applyMu.Unlock()
	d.mu.Lock()
	coreName := d.st.Core
	applied := d.st.AppliedRevision
	d.mu.Unlock()
	if coreName != "" {
		if _, err := os.Stat(d.configPath(coreName)); err == nil {
			ad, ok := d.adapterFor(coreName)
			if !ok {
				return api.ApplyResult{}, api.Fail(api.CodeUnsupported, nil,
					"unsupported core %s has no adapter yet", coreName)
			}
			eng, err := d.engineFor(coreName, ad)
			if err != nil {
				return api.ApplyResult{}, err
			}
			if err := eng.Restart(ctx, applied); err != nil {
				d.publishState()
				return api.ApplyResult{}, api.Fail(api.CodeUnavailable, err, "restart core")
			}
			d.mu.Lock()
			d.st.Running = true
			d.saveStateLocked()
			d.mu.Unlock()
			d.publishState()
			return api.ApplyResult{OK: true, Revision: applied}, nil
		}
	}
	p, err := d.activeProfile()
	if err != nil {
		return api.ApplyResult{}, err
	}
	return d.applyLocked(ctx, p)
}

// dnsResilienceWarning returns a warning when the profile's DNS has no direct
// plain-IP resolver: every nameserver then depends on the proxy (or on internet
// DNS behind it) being healthy, which breaks name resolution on isolated setups.
func dnsResilienceWarning(p *profile.Profile) string {
	for _, srv := range p.DNS.Servers {
		if srv.Detour == "" && net.ParseIP(srv.Server) != nil {
			return ""
		}
	}
	if len(p.DNS.Servers) == 0 {
		return ""
	}
	return "dns: no direct plain-IP resolver configured, name resolution depends on the proxy being healthy"
}
