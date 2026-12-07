package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"forkbox/internal/api"
	"forkbox/internal/netdial"
	"forkbox/internal/profile"
	"forkbox/internal/subscription"
)

const defaultRefresh = 24 * time.Hour

type nodeCount struct {
	modTime time.Time
	size    int64
	count   int
}

type subMeta struct {
	FetchedAt time.Time              `json:"fetched_at"`
	UserInfo  *subscription.UserInfo `json:"userinfo,omitempty"`
}

// Subscriptions lists the subscriptions of the active profile.
func (d *Daemon) Subscriptions(ctx context.Context) ([]api.SubscriptionInfo, error) {
	p, err := d.activeProfile()
	if err != nil {
		return nil, err
	}
	out := make([]api.SubscriptionInfo, 0, len(p.Subscriptions))
	for i := range p.Subscriptions {
		out = append(out, d.subInfo(&p.Subscriptions[i]))
	}
	return out, nil
}

func (d *Daemon) subInfo(s *profile.Subscription) api.SubscriptionInfo {
	info := api.SubscriptionInfo{
		ID:            s.ID,
		URL:           subscription.RedactURL(s.URL),
		Refresh:       refreshString(s.Refresh),
		HWID:          s.HWID,
		Fold:          s.Fold,
		FilterInclude: append([]string(nil), s.Filter.Include...),
		FilterExclude: append([]string(nil), s.Filter.Exclude...),
		Disabled:      s.Disabled,
	}
	if !s.Disabled {
		info.NodeCount = d.nodeCount(s.ID)
	}
	if u, err := url.Parse(s.URL); err == nil {
		info.Host = u.Host
	}
	var meta subMeta
	hasCache := false
	if data, err := os.ReadFile(d.metaPath(s.ID)); err == nil {
		if json.Unmarshal(data, &meta) == nil {
			hasCache = !meta.FetchedAt.IsZero()
		}
	}
	if hasCache {
		t := meta.FetchedAt
		info.UpdatedAt = &t
	}
	refresh := time.Duration(s.Refresh)
	if refresh <= 0 {
		refresh = defaultRefresh
	}
	// A switched-off subscription is not refreshed, so it cannot be stale.
	info.Stale = !s.Disabled && (!hasCache || time.Since(meta.FetchedAt) > refresh)
	if meta.UserInfo != nil {
		ui := &api.SubscriptionUserInfo{
			Upload:   meta.UserInfo.Upload,
			Download: meta.UserInfo.Download,
			Total:    meta.UserInfo.Total,
		}
		if !meta.UserInfo.Expire.IsZero() {
			e := meta.UserInfo.Expire
			ui.Expire = &e
		}
		info.UserInfo = ui
	}
	d.mu.Lock()
	info.Error = d.subErr[s.ID]
	d.mu.Unlock()
	return info
}

func refreshString(d profile.Duration) string {
	if d <= 0 {
		return "24h"
	}
	return time.Duration(d).String()
}

// nodeCount parses the cached body, memoized by file mtime and size.
func (d *Daemon) nodeCount(id string) int {
	info, err := os.Stat(d.bodyPath(id))
	if err != nil {
		return 0
	}
	d.mu.Lock()
	cached, ok := d.counts[id]
	d.mu.Unlock()
	if ok && cached.modTime.Equal(info.ModTime()) && cached.size == info.Size() {
		return cached.count
	}
	body, err := os.ReadFile(d.bodyPath(id))
	if err != nil {
		return 0
	}
	nodes, _, err := subscription.ParseBody(body)
	if err != nil {
		return 0
	}
	d.mu.Lock()
	d.counts[id] = nodeCount{modTime: info.ModTime(), size: info.Size(), count: len(nodes)}
	d.mu.Unlock()
	return len(nodes)
}

// AddSubscription appends a subscription to the active profile, then fetches it.
func (d *Daemon) AddSubscription(ctx context.Context, req api.SubscriptionAdd) (api.SubscriptionInfo, error) {
	p, err := d.activeProfile()
	if err != nil {
		return api.SubscriptionInfo{}, err
	}
	id := req.ID
	if id == "" {
		id = d.freeSubID(p)
	}
	for _, s := range p.Subscriptions {
		if s.ID == id {
			return api.SubscriptionInfo{}, api.Fail(api.CodeConflict, nil, "subscription %q already exists", id)
		}
	}
	sub := profile.Subscription{
		ID:      id,
		URL:     req.URL,
		Refresh: profile.Duration(defaultRefresh),
		HWID:    "auto",
		Fold:    req.Fold,
		Filter: profile.Filter{
			Include: append([]string(nil), req.FilterInclude...),
			Exclude: append([]string(nil), req.FilterExclude...),
		},
	}
	if req.Refresh != "" {
		dur, perr := time.ParseDuration(req.Refresh)
		if perr != nil || dur <= 0 {
			return api.SubscriptionInfo{}, api.Fail(api.CodeInvalid, perr, "invalid refresh %q", req.Refresh)
		}
		sub.Refresh = profile.Duration(dur)
	}
	if req.HWID != "" {
		sub.HWID = req.HWID
	}
	p.Subscriptions = append(p.Subscriptions, sub)
	profile.AttachSource(p, "sub:"+id)
	if err := profile.Validate(p); err != nil {
		return api.SubscriptionInfo{}, api.Fail(api.CodeInvalid, err, "%v", err)
	}
	if err := profile.Save(d.paths.ProfileFile(p.Name), p); err != nil {
		return api.SubscriptionInfo{}, api.Fail(api.CodeInternal, err, "save profile")
	}
	if _, ferr := d.fetchSubscription(ctx, p, &p.Subscriptions[len(p.Subscriptions)-1]); ferr != nil {
		_ = ferr
	}
	return d.subInfo(&p.Subscriptions[len(p.Subscriptions)-1]), nil
}

func (d *Daemon) freeSubID(p *profile.Profile) string {
	used := map[string]bool{}
	for _, s := range p.Subscriptions {
		used[s.ID] = true
	}
	for i := 1; ; i++ {
		id := "sub" + strconv.Itoa(i)
		if !used[id] {
			return id
		}
	}
}

// UpdateSubscription refetches one subscription of the active profile.
func (d *Daemon) UpdateSubscription(ctx context.Context, id string) (api.SubscriptionInfo, error) {
	p, err := d.activeProfile()
	if err != nil {
		return api.SubscriptionInfo{}, err
	}
	sub := findSubscription(p, id)
	if sub == nil {
		return api.SubscriptionInfo{}, api.Fail(api.CodeNotFound, nil, "subscription %q not found", id)
	}
	_, ferr := d.fetchSubscription(ctx, p, sub)
	info := d.subInfo(sub)
	if ferr != nil {
		info.Error = d.subErr[id]
	}
	return info, nil
}

// DeleteSubscription removes a subscription from the active profile.
func (d *Daemon) DeleteSubscription(ctx context.Context, id string) error {
	p, err := d.activeProfile()
	if err != nil {
		return err
	}
	kept := p.Subscriptions[:0]
	found := false
	for _, s := range p.Subscriptions {
		if s.ID == id {
			found = true
			continue
		}
		kept = append(kept, s)
	}
	if !found {
		return api.Fail(api.CodeNotFound, nil, "subscription %q not found", id)
	}
	p.Subscriptions = kept
	if err := profile.Save(d.paths.ProfileFile(p.Name), p); err != nil {
		return api.Fail(api.CodeInternal, err, "save profile")
	}
	d.mu.Lock()
	delete(d.subErr, id)
	delete(d.counts, id)
	d.saveStateLocked()
	d.mu.Unlock()
	d.publishState()
	return nil
}

func findSubscription(p *profile.Profile, id string) *profile.Subscription {
	for i := range p.Subscriptions {
		if p.Subscriptions[i].ID == id {
			return &p.Subscriptions[i]
		}
	}
	return nil
}

// fetchSubscription downloads one subscription, using the running core as a
// fallback proxy for connection failures.
func (d *Daemon) fetchSubscription(ctx context.Context, p *profile.Profile, s *profile.Subscription) (*subscription.Result, error) {
	f := *d.fetcher
	if d.coreRunning() {
		if client := d.proxyFallback(p); client != nil {
			f.Fallback = client
		}
	}
	res, err := f.Fetch(ctx, s.ID, s.URL, s.HWID, s.Filter.Include, s.Filter.Exclude)
	host := ""
	if u, perr := url.Parse(s.URL); perr == nil {
		host = u.Host
	}
	if err != nil {
		msg := fmt.Sprintf("fetch failed (%s): %v", host, err)
		d.mu.Lock()
		d.subErr[s.ID] = msg
		d.mu.Unlock()
		d.AddLog(api.SourceDaemon, "subscription %s: %s", s.ID, msg)
		return nil, err
	}
	d.mu.Lock()
	delete(d.subErr, s.ID)
	delete(d.counts, s.ID)
	d.mu.Unlock()
	d.publishState()
	return res, nil
}

func (d *Daemon) proxyFallback(p *profile.Profile) *http.Client {
	var raw string
	listen := func(in profile.PortInbound) string {
		host := in.Listen
		if host == "" {
			host = "127.0.0.1"
		}
		return net.JoinHostPort(host, strconv.Itoa(in.Port))
	}
	switch {
	case p.Inbounds.Mixed.Enabled && p.Inbounds.Mixed.Port > 0:
		raw = "socks5://" + listen(p.Inbounds.Mixed)
	case p.Inbounds.Socks.Enabled && p.Inbounds.Socks.Port > 0:
		raw = "socks5://" + listen(p.Inbounds.Socks)
	case p.Inbounds.HTTP.Enabled && p.Inbounds.HTTP.Port > 0:
		raw = "http://" + listen(p.Inbounds.HTTP)
	default:
		return nil
	}
	client, err := netdial.ProxyClient(raw, defaultTimeout)
	if err != nil {
		return nil
	}
	return client
}

// refreshLoop refreshes stale subscriptions of the active profile once a minute.
func (d *Daemon) refreshLoop(ctx context.Context) {
	defer d.wg.Done()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		p, err := d.activeProfile()
		if err != nil {
			continue
		}
		for i := range p.Subscriptions {
			s := &p.Subscriptions[i]
			if s.Disabled {
				continue
			}
			if _, err := os.Stat(d.bodyPath(s.ID)); err != nil {
				continue
			}
			info := d.subInfo(s)
			if !info.Stale {
				continue
			}
			_, _ = d.fetchSubscription(ctx, p, s)
		}
	}
}
