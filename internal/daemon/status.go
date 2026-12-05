package daemon

import (
	"context"
	"time"

	"forklient/internal/api"
	"forklient/internal/engine"
	"forklient/internal/profile"
)

// Status reports the daemon and core state.
func (d *Daemon) Status(ctx context.Context) (api.Status, error) {
	d.mu.Lock()
	st := *d.st
	eng := d.eng
	build := d.lastBuild
	upRate, downRate := d.rt.upRate, d.rt.downRate
	upTotal, downTotal := d.rt.upTotal, d.rt.downTotal
	fetched := d.rt.fetched
	d.mu.Unlock()

	out := api.Status{
		Core:            st.Core,
		CoreVersion:     st.CoreVersion,
		State:           string(engine.Stopped),
		ActiveProfile:   st.ActiveProfile,
		AppliedRevision: st.AppliedRevision,
		RestartCount:    0,
	}
	var es engine.Status
	if eng != nil {
		es = eng.Status()
		out.State = string(es.State)
		out.PID = es.PID
		out.RestartCount = es.Restarts
		out.LastError = es.LastError
		if es.CoreVersion != "" {
			out.CoreVersion = es.CoreVersion
		}
		if !es.StartedAt.IsZero() {
			t := es.StartedAt
			out.StartedAt = &t
			out.UptimeSeconds = int64(time.Since(t).Seconds())
		}
	}
	if build != nil {
		out.Warnings = append([]string(nil), build.Warnings...)
	}
	var p *profile.Profile
	if st.ActiveProfile != "" {
		if loaded, err := d.loadProfile(st.ActiveProfile); err == nil {
			p = loaded
		}
	}
	if p != nil {
		out.Mode = string(p.Engine.Mode)
		out.Revision = d.revision(p)
		out.Dirty = out.Revision != "" && out.Revision != st.AppliedRevision
		if out.Core == "" {
			out.Core = p.Core
		}
		out.Inbounds = inbounds(p)
	}
	if es.State == engine.Running && fetched {
		out.Traffic = &api.Traffic{
			Up:            upRate,
			Down:          downRate,
			UploadTotal:   upTotal,
			DownloadTotal: downTotal,
		}
	}
	return out, nil
}

// inbounds converts the profile listener settings to the status view.
func inbounds(p *profile.Profile) []api.InboundStatus {
	var out []api.InboundStatus
	tun := p.Inbounds.TUN
	if tun.Enabled {
		out = append(out, api.InboundStatus{
			Type:    "tun",
			Listen:  "",
			Port:    0,
			Address: append([]string(nil), tun.Address...),
		})
	}
	for _, in := range []struct {
		name string
		port profile.PortInbound
	}{
		{"mixed", p.Inbounds.Mixed},
		{"http", p.Inbounds.HTTP},
		{"socks", p.Inbounds.Socks},
	} {
		if !in.port.Enabled || in.port.Port <= 0 {
			continue
		}
		out = append(out, api.InboundStatus{
			Type:   in.name,
			Listen: in.port.Listen,
			Port:   in.port.Port,
		})
	}
	return out
}
