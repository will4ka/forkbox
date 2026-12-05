package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"

	"forklient/internal/api"
	"forklient/internal/configgen"
	"forklient/internal/profile"
	"forklient/internal/version"
)

// logLocked appends one line to the daemon ring; d.mu must be held.
func (d *Daemon) logLocked(source, format string, args ...any) {
	entry := api.LogEntry{Time: time.Now(), Source: source, Line: fmt.Sprintf(format, args...)}
	d.logs = append(d.logs, entry)
	if len(d.logs) > logRingSize {
		d.logs = d.logs[len(d.logs)-logRingSize:]
	}
}

// AddLog appends a line to the daemon log ring and publishes it.
func (d *Daemon) AddLog(source, format string, args ...any) {
	entry := api.LogEntry{Time: time.Now(), Source: source, Line: fmt.Sprintf(format, args...)}
	d.mu.Lock()
	d.logs = append(d.logs, entry)
	if len(d.logs) > logRingSize {
		d.logs = d.logs[len(d.logs)-logRingSize:]
	}
	d.mu.Unlock()
	d.hub.Publish(api.EventLog, entry)
}

// Logs merges the daemon, core and api rings, oldest first.
func (d *Daemon) Logs(ctx context.Context, n int, sources []string) ([]api.LogEntry, error) {
	if n <= 0 {
		n = 200
	}
	d.mu.Lock()
	entries := append([]api.LogEntry(nil), d.logs...)
	eng := d.eng
	d.mu.Unlock()
	if eng != nil {
		for _, l := range eng.Logs() {
			entries = append(entries, api.LogEntry{Time: l.Time, Source: api.SourceCore, Line: l.Line})
		}
	}
	allow := map[string]bool{}
	for _, s := range sources {
		allow[s] = true
	}
	filtered := entries[:0]
	for _, e := range entries {
		if len(allow) == 0 || allow[e.Source] {
			filtered = append(filtered, e)
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool { return filtered[i].Time.Before(filtered[j].Time) })
	if len(filtered) > n {
		filtered = filtered[len(filtered)-n:]
	}
	out := make([]api.LogEntry, len(filtered))
	copy(out, filtered)
	return out, nil
}

// RuntimeConfig returns the redacted config of the applied core.
func (d *Daemon) RuntimeConfig(ctx context.Context) (json.RawMessage, error) {
	d.mu.Lock()
	coreName := d.st.Core
	d.mu.Unlock()
	if coreName == "" {
		return nil, api.Fail(api.CodeNotFound, nil, "no runtime config")
	}
	data, err := os.ReadFile(d.configPath(coreName))
	if err != nil {
		return nil, api.Fail(api.CodeNotFound, err, "no runtime config")
	}
	redacted, err := configgen.RedactConfig(data)
	if err != nil {
		return nil, api.Fail(api.CodeInternal, err, "redact config")
	}
	return json.RawMessage(redacted), nil
}

// Snapshot bundles state for bug reports without secrets.
func (d *Daemon) Snapshot(ctx context.Context) (json.RawMessage, error) {
	status, _ := d.Status(ctx)
	subs, _ := d.Subscriptions(ctx)
	cores, _ := d.Cores(ctx)
	nodes, _ := d.Nodes(ctx)
	logs, _ := d.Logs(ctx, 200, nil)
	var profileDoc any
	if p, err := d.activeProfile(); err == nil {
		profileDoc = profile.Redacted(p)
	}
	var runtimeCfg any
	if raw, err := d.RuntimeConfig(ctx); err == nil {
		runtimeCfg = raw
	}
	simpleNodes := make([]map[string]string, 0, len(nodes))
	for _, n := range nodes {
		simpleNodes = append(simpleNodes, map[string]string{
			"tag": n.Tag, "name": n.Name, "source": n.Source, "protocol": n.Protocol,
		})
	}
	d.mu.Lock()
	stateSnap := map[string]any{
		"active_profile":   d.st.ActiveProfile,
		"applied_revision": d.st.AppliedRevision,
		"core":             d.st.Core,
		"core_version":     d.st.CoreVersion,
		"running":          d.st.Running,
		"default_core":     d.st.DefaultCore,
		"updated_at":       d.st.UpdatedAt,
	}
	d.mu.Unlock()
	snap := map[string]any{
		"version":        version.Version,
		"status":         status,
		"state":          stateSnap,
		"profile":        profileDoc,
		"subscriptions":  subs,
		"runtime_config": runtimeCfg,
		"cores":          cores,
		"nodes":          simpleNodes,
		"logs":           logs,
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return nil, api.Fail(api.CodeInternal, err, "marshal snapshot")
	}
	return json.RawMessage(data), nil
}
