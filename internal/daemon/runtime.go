package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"forkbox/internal/api"
	"forkbox/internal/configgen"
	"forkbox/internal/core/clash"
	"forkbox/internal/engine"
	"forkbox/internal/profile"
)

// runtimeState is the clash API snapshot and derived traffic rates.
type runtimeState struct {
	proxies    map[string]clash.Proxy
	conns      []clash.Connection
	upTotal    int64
	downTotal  int64
	upRate     int64
	downRate   int64
	lastPoll   time.Time
	fetched    bool
	nodeErr    map[string]string
	nodesHash  [32]byte
	groupsHash [32]byte
	nodesSet   bool
	groupsSet  bool
}

// pollLoop refreshes the clash snapshot and publishes traffic.
func (d *Daemon) pollLoop(ctx context.Context) {
	defer d.wg.Done()
	ticker := time.NewTicker(d.opts.PollEvery)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if !d.coreRunning() {
			failures = 0
			continue
		}
		pollCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := d.refreshRuntime(pollCtx)
		cancel()
		if err != nil {
			failures++
			if failures <= 3 {
				d.AddLog(api.SourceDaemon, "clash poll: %v", err)
			}
			continue
		}
		failures = 0
		d.mu.Lock()
		traffic := api.Traffic{
			Up:            d.rt.upRate,
			Down:          d.rt.downRate,
			UploadTotal:   d.rt.upTotal,
			DownloadTotal: d.rt.downTotal,
		}
		d.mu.Unlock()
		d.hub.Publish(api.EventTraffic, traffic)
		d.publishRuntimeChanges()
	}
}

// refreshRuntime fetches proxies and connections and recomputes the rates.
func (d *Daemon) refreshRuntime(ctx context.Context) error {
	c := d.clashClient()
	proxies, err := c.Proxies(ctx)
	if err != nil {
		return err
	}
	info, err := c.Connections(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.rt.fetched {
		if elapsed := now.Sub(d.rt.lastPoll).Seconds(); elapsed > 0 {
			d.rt.upRate = rate(d.rt.upTotal, info.UploadTotal, elapsed)
			d.rt.downRate = rate(d.rt.downTotal, info.DownloadTotal, elapsed)
		}
	}
	d.rt.proxies = proxies
	if info != nil {
		d.rt.conns = append([]clash.Connection(nil), info.Connections...)
		d.rt.upTotal = info.UploadTotal
		d.rt.downTotal = info.DownloadTotal
	}
	d.rt.lastPoll = now
	d.rt.fetched = true
	return nil
}

func rate(prev, cur int64, seconds float64) int64 {
	delta := cur - prev
	if delta < 0 || seconds <= 0 {
		return 0
	}
	return int64(float64(delta) / seconds)
}

func copyProxies(in map[string]clash.Proxy) map[string]clash.Proxy {
	out := make(map[string]clash.Proxy, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func copyStrings(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (d *Daemon) clashClient() *clash.Client {
	return clash.New("http://"+d.opts.ClashListen, d.secret())
}

func (d *Daemon) coreRunning() bool {
	d.mu.Lock()
	eng := d.eng
	d.mu.Unlock()
	return eng != nil && eng.Status().State == engine.Running
}

// publishRuntimeChanges publishes nodes and groups when their JSON changed.
func (d *Daemon) publishRuntimeChanges() {
	nodes, _ := d.Nodes(context.Background())
	if raw, err := json.Marshal(nodes); err == nil {
		sum := sha256.Sum256(raw)
		d.mu.Lock()
		changed := !d.rt.nodesSet || d.rt.nodesHash != sum
		d.rt.nodesHash = sum
		d.rt.nodesSet = true
		d.mu.Unlock()
		if changed {
			d.hub.Publish(api.EventNodes, nodes)
		}
	}
	groups, _ := d.Groups(context.Background())
	if raw, err := json.Marshal(groups); err == nil {
		sum := sha256.Sum256(raw)
		d.mu.Lock()
		changed := !d.rt.groupsSet || d.rt.groupsHash != sum
		d.rt.groupsHash = sum
		d.rt.groupsSet = true
		d.mu.Unlock()
		if changed {
			d.hub.Publish(api.EventGroups, groups)
		}
	}
}

// Nodes returns the profile outbound nodes enriched with clash data.
func (d *Daemon) Nodes(ctx context.Context) ([]api.Node, error) {
	running := d.coreRunning()
	if running {
		d.mu.Lock()
		fetched := d.rt.fetched
		d.mu.Unlock()
		if !fetched {
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_ = d.refreshRuntime(pctx)
			cancel()
		}
	}
	d.mu.Lock()
	build := d.lastBuild
	proxies := copyProxies(d.rt.proxies)
	nodeErr := copyStrings(d.rt.nodeErr)
	d.mu.Unlock()
	var p *profile.Profile
	if loaded, err := d.activeProfile(); err == nil {
		p = loaded
	}
	if build == nil {
		return []api.Node{}, nil
	}
	selected := selectedTags(p, proxies)
	out := make([]api.Node, 0, len(build.Nodes))
	for _, n := range build.Nodes {
		proto, _ := n.Outbound["type"].(string)
		item := api.Node{
			Tag:      n.Tag,
			Name:     n.Name,
			Source:   n.Source,
			Protocol: proto,
			Group:    nodeGroup(p, n.Source),
			Selected: selected[n.Tag],
		}
		if running {
			if px, ok := proxies[n.Tag]; ok && len(px.History) > 0 {
				item.Delay = int(px.History[len(px.History)-1].Delay)
			}
			item.Alive = item.Delay > 0
			item.Error = nodeErr[n.Tag]
		}
		out = append(out, item)
	}
	return out, nil
}

func selectedTags(p *profile.Profile, proxies map[string]clash.Proxy) map[string]bool {
	out := map[string]bool{}
	if p == nil {
		return out
	}
	for _, g := range p.Groups {
		if px, ok := proxies[g.Tag]; ok && px.Now != "" {
			out[resolveSelected(px.Now, proxies)] = true
		}
	}
	for _, s := range p.Subscriptions {
		if s.Fold != "group" {
			continue
		}
		if px, ok := proxies[s.ID]; ok && px.Now != "" {
			out[resolveSelected(px.Now, proxies)] = true
		}
	}
	return out
}

func nodeGroup(p *profile.Profile, source string) string {
	if p == nil {
		return ""
	}
	if id, ok := strings.CutPrefix(source, "sub:"); ok {
		for _, s := range p.Subscriptions {
			if s.ID == id && s.Fold == "group" {
				return id
			}
		}
		for _, g := range p.Groups {
			for _, m := range g.Members {
				if m == source {
					return g.Tag
				}
			}
		}
		return ""
	}
	if strings.HasPrefix(source, "manual:") {
		for _, g := range p.Groups {
			for _, m := range g.Members {
				if m == source {
					return g.Tag
				}
			}
		}
	}
	return ""
}

// Groups returns the profile groups with their selection and health.
func (d *Daemon) Groups(ctx context.Context) ([]api.Group, error) {
	running := d.coreRunning()
	if running {
		d.mu.Lock()
		fetched := d.rt.fetched
		d.mu.Unlock()
		if !fetched {
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_ = d.refreshRuntime(pctx)
			cancel()
		}
	}
	d.mu.Lock()
	build := d.lastBuild
	proxies := copyProxies(d.rt.proxies)
	d.mu.Unlock()
	var p *profile.Profile
	if loaded, err := d.activeProfile(); err == nil {
		p = loaded
	}
	if p == nil {
		return []api.Group{}, nil
	}
	out := make([]api.Group, 0, len(p.Groups))
	for _, g := range p.Groups {
		group := api.Group{
			Tag:       g.Tag,
			Strategy:  string(g.Strategy),
			Outbounds: groupOutbounds(p, build, g.Members),
			Pool:      g.Balancer.Pool,
			TestURL:   g.Test.URL,
		}
		// The balancing outbound leads the list: it is a selectable member.
		group.Outbounds = append([]string{profile.BalancerTag(g.Tag)}, group.Outbounds...)
		if group.Pool == 0 {
			group.Pool = 3
		}
		if running {
			if px, ok := proxies[g.Tag]; ok {
				group.Selected = resolveSelected(px.Now, proxies)
				group.Balancer = px.Now == profile.BalancerTag(g.Tag)
			}
			group.Warnings = groupWarnings(group.Outbounds[1:], proxies)
		}
		out = append(out, group)
	}
	return out, nil
}

// resolveSelected follows the chain of Now pointers through the strategy
// outbounds (tag-auto for fastest and the like) to the node the core uses.
func resolveSelected(now string, proxies map[string]clash.Proxy) string {
	for i := 0; i < 4; i++ {
		px, ok := proxies[now]
		if !ok || px.Now == "" || px.Now == now {
			break
		}
		now = px.Now
	}
	return now
}

// groupOutbounds expands member references into outbound tags.
func groupOutbounds(p *profile.Profile, build *configgen.BuildResult, members []string) []string {
	var out []string
	// An omitted members list means every node of the profile: mirror the
	// renderer so the API shows what the core actually got.
	if len(members) == 0 && build != nil {
		for _, n := range build.Nodes {
			out = append(out, n.Tag)
		}
		return out
	}
	tagsBySource := map[string][]string{}
	if build != nil {
		for _, n := range build.Nodes {
			tagsBySource[n.Source] = append(tagsBySource[n.Source], n.Tag)
		}
	}
	for _, m := range members {
		if id, ok := strings.CutPrefix(m, "sub:"); ok {
			folded := false
			for _, s := range p.Subscriptions {
				if s.ID == id && s.Fold == "group" && !s.Disabled {
					out = append(out, id)
					folded = true
					break
				}
			}
			if !folded {
				out = append(out, tagsBySource[m]...)
			}
			continue
		}
		if strings.HasPrefix(m, "manual:") {
			out = append(out, tagsBySource[m]...)
			continue
		}
		out = append(out, m)
	}
	return out
}

func groupWarnings(outbounds []string, proxies map[string]clash.Proxy) []string {
	if len(outbounds) == 0 {
		return nil
	}
	empty, down := 0, 0
	for _, tag := range outbounds {
		px, ok := proxies[tag]
		if !ok || len(px.History) == 0 {
			empty++
			continue
		}
		if px.History[len(px.History)-1].Delay == 0 {
			down++
		}
	}
	var out []string
	if empty == len(outbounds) {
		out = append(out, "no delay data yet")
	}
	if down == len(outbounds) {
		out = append(out, "all nodes are down")
	}
	return out
}

// SelectNode selects tag inside group through the clash API.
func (d *Daemon) SelectNode(ctx context.Context, group, tag string) error {
	p, err := d.activeProfile()
	if err != nil {
		return err
	}
	var target *profile.Group
	for i := range p.Groups {
		if p.Groups[i].Tag == group {
			target = &p.Groups[i]
			break
		}
	}
	if target == nil {
		return api.Fail(api.CodeNotFound, nil, "group %q not found", group)
	}
	d.mu.Lock()
	build := d.lastBuild
	d.mu.Unlock()
	valid := false
	for _, t := range groupOutbounds(p, build, target.Members) {
		if t == tag {
			valid = true
			break
		}
	}
	// The balancing outbound is a selectable member too: it hands the
	// choice back to the group strategy.
	if tag == profile.BalancerTag(group) {
		valid = true
	}
	if !valid {
		return api.Fail(api.CodeInvalid, nil, "node %q is not in group %q", tag, group)
	}
	if !d.coreRunning() {
		return api.Fail(api.CodeUnavailable, nil, "core is not running")
	}
	if err := d.clashClient().Select(ctx, group, tag); err != nil {
		return api.Fail(api.CodeUnavailable, err, "select %s/%s", group, tag)
	}
	d.mu.Lock()
	d.rt.fetched = false
	d.mu.Unlock()
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	_ = d.refreshRuntime(pctx)
	cancel()
	groups, _ := d.Groups(ctx)
	d.hub.Publish(api.EventGroups, groups)
	return nil
}

// TestNodes starts a nodes-test job measuring delays through the clash API.
func (d *Daemon) TestNodes(ctx context.Context, req api.NodeTestRequest) (api.JobRef, error) {
	if !d.coreRunning() {
		return api.JobRef{}, api.Fail(api.CodeUnavailable, nil, "core is not running")
	}
	d.mu.Lock()
	stale := !d.rt.fetched
	d.mu.Unlock()
	if stale {
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = d.refreshRuntime(pctx)
		cancel()
	}
	d.mu.Lock()
	build := d.lastBuild
	d.mu.Unlock()
	tags := append([]string(nil), req.Tags...)
	if len(tags) == 0 && build != nil {
		for _, n := range build.Nodes {
			tags = append(tags, n.Tag)
		}
	}
	url := req.URL
	if url == "" {
		if p, err := d.activeProfile(); err == nil && len(p.Groups) > 0 && p.Groups[0].Test.URL != "" {
			url = p.Groups[0].Test.URL
		} else {
			url = "https://www.gstatic.com/generate_204"
		}
	}
	j := d.newJob(api.JobNodesTest)
	go func() {
		failed := d.testAllNodes(tags, url, func(tag string, delay int) {
			d.progress(j, api.Progress{ID: tag, Done: true, Downloaded: int64(delay)})
		})
		nodes, _ := d.Nodes(context.Background())
		if len(tags) > 0 && failed == len(tags) {
			d.fail(j, api.Fail(api.CodeUnavailable, nil, "all node tests failed"))
			return
		}
		d.done(j, nodes)
	}()
	return api.JobRef{JobID: j.ID}, nil
}

// testConcurrency is how many probes run at once; each is a plain HTTP GET
// through the core, so even 16 is light.
const testConcurrency = 16

// testAllNodes probes every tag in parallel and records the delays. onDone,
// when not nil, is called after each probe (the job progress of TestNodes).
func (d *Daemon) testAllNodes(tags []string, url string, onDone func(tag string, delay int)) int {
	sem := make(chan struct{}, testConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := 0
	for _, tag := range tags {
		wg.Add(1)
		go func(tag string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			delay, err := d.clashClient().Delay(context.Background(), tag, url, 5*time.Second)
			d.mu.Lock()
			if d.rt.nodeErr == nil {
				d.rt.nodeErr = map[string]string{}
			}
			if d.rt.proxies == nil {
				d.rt.proxies = map[string]clash.Proxy{}
			}
			if err != nil {
				d.rt.nodeErr[tag] = err.Error()
			} else {
				delete(d.rt.nodeErr, tag)
				px := d.rt.proxies[tag]
				px.History = append(px.History, clash.DelayHistory{Time: time.Now(), Delay: uint32(delay)})
				d.rt.proxies[tag] = px
			}
			d.mu.Unlock()
			if err != nil {
				mu.Lock()
				failed++
				mu.Unlock()
			}
			d.publishNodesOnly()
			if onDone != nil {
				onDone(tag, delay)
			}
		}(tag)
	}
	wg.Wait()
	return failed
}

// testLoop probes the nodes of the active profile in parallel on the group's
// test interval: the core's own urltest walks the outbounds one by one, which
// leaves the delays stale for minutes on big profiles.
func (d *Daemon) testLoop(ctx context.Context) {
	defer d.wg.Done()
	for {
		interval := time.Duration(0)
		tags, url := []string{}, ""
		if p, err := d.activeProfile(); err == nil && len(p.Groups) > 0 {
			interval = time.Duration(p.Groups[0].Test.Interval)
			if p.Groups[0].Test.URL != "" {
				url = p.Groups[0].Test.URL
			}
			if build := d.lastBuildSnapshot(); build != nil {
				for _, n := range build.Nodes {
					tags = append(tags, n.Tag)
				}
			}
		}
		if interval < 30*time.Second {
			interval = 30 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
		if !d.coreRunning() || len(tags) == 0 {
			continue
		}
		if url == "" {
			url = "https://www.gstatic.com/generate_204"
		}
		d.testAllNodes(tags, url, nil)
	}
}

// lastBuildSnapshot returns the applied build, or nil before the first apply.
func (d *Daemon) lastBuildSnapshot() *configgen.BuildResult {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.lastBuild
}

func (d *Daemon) publishNodesOnly() {
	nodes, _ := d.Nodes(context.Background())
	raw, err := json.Marshal(nodes)
	if err != nil {
		return
	}
	sum := sha256.Sum256(raw)
	d.mu.Lock()
	changed := !d.rt.nodesSet || d.rt.nodesHash != sum
	d.rt.nodesHash = sum
	d.rt.nodesSet = true
	d.mu.Unlock()
	if changed {
		d.hub.Publish(api.EventNodes, nodes)
	}
}

// Connections returns the active connections of the running core.
func (d *Daemon) Connections(ctx context.Context) ([]api.Connection, error) {
	if !d.coreRunning() {
		return nil, api.Fail(api.CodeUnavailable, nil, "core is not running")
	}
	d.mu.Lock()
	fetched := d.rt.fetched
	d.mu.Unlock()
	if !fetched {
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = d.refreshRuntime(pctx)
		cancel()
	}
	d.mu.Lock()
	conns := append([]clash.Connection(nil), d.rt.conns...)
	d.mu.Unlock()
	out := make([]api.Connection, 0, len(conns))
	for _, c := range conns {
		node := ""
		if len(c.Chains) > 0 {
			node = c.Chains[0]
		}
		host := c.Metadata.Host
		if host == "" {
			host = c.Metadata.DestinationIP
		}
		out = append(out, api.Connection{
			ID:       c.ID,
			Node:     node,
			Host:     host,
			Network:  c.Metadata.Network,
			Src:      net.JoinHostPort(c.Metadata.SourceIP, c.Metadata.SourcePort),
			Dst:      net.JoinHostPort(c.Metadata.DestinationIP, c.Metadata.DestinationPort),
			Upload:   c.Upload,
			Download: c.Download,
			Start:    c.Start,
		})
	}
	return out, nil
}

// CloseConnection closes one tracked connection.
func (d *Daemon) CloseConnection(ctx context.Context, id string) error {
	if !d.coreRunning() {
		return api.Fail(api.CodeUnavailable, nil, "core is not running")
	}
	if err := d.clashClient().CloseConnection(ctx, id); err != nil {
		return api.Fail(api.CodeUnavailable, err, "close connection")
	}
	d.mu.Lock()
	kept := d.rt.conns[:0]
	for _, c := range d.rt.conns {
		if c.ID != id {
			kept = append(kept, c)
		}
	}
	d.rt.conns = kept
	d.mu.Unlock()
	return nil
}

// sortedProxyTags is a helper for deterministic test output.
func sortedProxyTags(m map[string]clash.Proxy) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
