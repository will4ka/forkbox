package singbox

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forkbox/internal/core"
	"forkbox/internal/profile"
	"forkbox/internal/routing"
	"forkbox/internal/subscription"
)

func vlessNode(tag, source string) subscription.Node {
	return subscription.Node{
		Tag: tag, Name: tag, Source: source, Protocol: "vless",
		Outbound: map[string]any{
			"type": "vless", "server": "192.0.2.1", "server_port": 443,
			"uuid": "00000000-0000-0000-0000-000000000001",
		},
	}
}

func baseProfile() *profile.Profile {
	p := profile.Default("t")
	p.Subscriptions = []profile.Subscription{{ID: "work", URL: "https://example.com/sub"}}
	p.Groups[0].Members = []string{"sub:work"}
	return p
}

// routedRule is the subset of a sing-box route rule the tests look at.
type routedRule struct {
	ProcessName      []string `json:"process_name"`
	ProcessPath      []string `json:"process_path"`
	ProcessPathRegex []string `json:"process_path_regex"`
	Outbound         string   `json:"outbound"`
}

// TestProcessRules: a process rule renders the three process matchers and
// turns find_process on; without such rules the search stays off.
func TestProcessRules(t *testing.T) {
	render := func(rules []routing.Rule) ([]map[string]any, bool, error) {
		p := baseProfile()
		p.Routing.Rules = rules
		cfg, _, err := adapterByName(t, CoreLX).Render(core.RenderInput{Profile: p, Nodes: []subscription.Node{vlessNode("x", "sub:work")}})
		if err != nil {
			return nil, false, err
		}
		var doc struct {
			Route struct {
				FindProcess bool         `json:"find_process"`
				Rules       []routedRule `json:"rules"`
			} `json:"route"`
		}
		if err := json.Unmarshal(cfg, &doc); err != nil {
			return nil, false, err
		}
		var hits []map[string]any
		for _, r := range doc.Route.Rules {
			if len(r.ProcessName)+len(r.ProcessPath)+len(r.ProcessPathRegex) > 0 {
				raw, _ := json.Marshal(r)
				var m map[string]any
				if json.Unmarshal(raw, &m) == nil {
					hits = append(hits, m)
				}
			}
		}
		return hits, doc.Route.FindProcess, nil
	}
	hits, find, err := render(nil)
	if err != nil {
		t.Fatal(err)
	}
	if find || hits != nil {
		t.Fatalf("no process rules expected, find_process = %v hits = %v", find, hits)
	}
	hits, find, err = render([]routing.Rule{{
		ID:      "apps",
		Process: []string{"curl", "/usr/bin/wget", "/usr/lib/firefox/"},
		Target:  routing.Direct,
	}})
	if err != nil {
		t.Fatal(err)
	}
	// One compiled rule per process kind, each pointing at the target; the
	// process search is on only because the rules need it.
	if !find {
		t.Fatal("find_process = false, want true")
	}
	if len(hits) != 3 {
		t.Fatalf("process rules = %d, want 3: %v", len(hits), hits)
	}
	want := []struct {
		key  string
		list []string
	}{
		{"process_name", []string{"curl"}},
		{"process_path", []string{"/usr/bin/wget"}},
		{"process_path_regex", []string{"^/usr/lib/firefox/"}},
	}
	for i, w := range want {
		got, _ := hits[i][w.key].([]any)
		if len(got) != 1 || got[0] != w.list[0] {
			t.Fatalf("rule %d %s = %v, want %v", i, w.key, hits[i][w.key], w.list)
		}
		if hits[i]["outbound"] != "direct" {
			t.Fatalf("rule %d outbound = %v", i, hits[i]["outbound"])
		}
	}
}

// TestRenderDisabledMembers: a switched-off subscription or manual node is
// dropped from every group, even when its nodes are still in the input.
func TestRenderDisabledMembers(t *testing.T) {
	link := "vless://33333333-3333-3333-3333-333333333333@example.com:443?security=tls#x"
	p := baseProfile()
	p.Subscriptions[0].Fold = "group"
	p.Subscriptions[0].Disabled = true
	p.Nodes = []profile.ManualNode{
		{Name: "home", URI: link, Disabled: true},
		{Name: "on", URI: link},
	}
	p.Groups[0].Members = []string{"sub:work", "manual:home", "manual:on"}
	nodes := []subscription.Node{vlessNode("home-x", "manual:home"), vlessNode("on-x", "manual:on")}
	cfg, _, err := adapterByName(t, CoreLX).Render(core.RenderInput{Profile: p, Nodes: nodes})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Outbounds []struct {
			Tag       string   `json:"tag"`
			Outbounds []string `json:"outbounds"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal(cfg, &doc); err != nil {
		t.Fatal(err)
	}
	var members []string
	for _, ob := range doc.Outbounds {
		if ob.Tag == "proxy" {
			members = ob.Outbounds
		}
	}
	if strings.Join(members, " ") != "proxy-auto on-x" {
		t.Fatalf("group members = %q, want only the balancing outbound and on-x", members)
	}
	p.Groups[0].Members = []string{"sub:work", "manual:home"}
	if _, _, err := adapterByName(t, CoreLX).Render(core.RenderInput{Profile: p, Nodes: nodes}); err == nil ||
		!strings.Contains(err.Error(), "has no members") {
		t.Fatalf("a group left without enabled members must error, got %v", err)
	}
}

func TestRenderErrors(t *testing.T) {
	tests := []struct {
		name    string
		core    string
		profile func(*profile.Profile)
		nodes   []subscription.Node
		in      func(*core.RenderInput)
		want    string
	}{
		{
			name:  "empty node tag",
			core:  CoreLX,
			nodes: []subscription.Node{vlessNode("", "sub:work")},
			want:  "empty tag",
		},
		{
			name:  "duplicate node tag",
			core:  CoreLX,
			nodes: []subscription.Node{vlessNode("a", "sub:work"), vlessNode("a", "sub:work")},
			want:  `duplicate outbound tag "a"`,
		},
		{
			name: "folded subscription without nodes",
			core: CoreLX,
			profile: func(p *profile.Profile) {
				p.Subscriptions[0].Fold = "group"
			},
			want: "subscription work has no nodes",
		},
		{
			name: "upstream round-robin",
			core: CoreUpstream,
			profile: func(p *profile.Profile) {
				p.Groups[0].Strategy = profile.RoundRobin
			},
			nodes: []subscription.Node{vlessNode("a", "sub:work")},
			want:  "strategy round-robin is not supported by core sing-box",
		},
		{
			name: "rule sets without directory",
			core: CoreLX,
			profile: func(p *profile.Profile) {
				p.Routing.Rules = []routing.Rule{{
					RuleSet: []string{"geosite-ads"}, Target: routing.Block,
				}}
			},
			nodes: []subscription.Node{vlessNode("a", "sub:work")},
			want:  "RuleSetDir is empty",
		},
		{
			name:  "clash listen without secret",
			core:  CoreLX,
			nodes: []subscription.Node{vlessNode("a", "sub:work")},
			in: func(in *core.RenderInput) {
				in.ClashListen = "127.0.0.1:2090"
				in.ClashSecret = ""
			},
			want: "secret is empty",
		},
		{
			name: "unknown member source",
			core: CoreLX,
			profile: func(p *profile.Profile) {
				p.Groups[0].Members = []string{"sub:nope"}
			},
			nodes: []subscription.Node{vlessNode("a", "sub:work")},
			want:  "unknown subscription",
		},
		{
			name: "unknown final target",
			core: CoreLX,
			profile: func(p *profile.Profile) {
				p.Routing.Final = "nope"
			},
			nodes: []subscription.Node{vlessNode("a", "sub:work")},
			want:  "unknown outbound",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := baseProfile()
			if tc.profile != nil {
				tc.profile(p)
			}
			in := core.RenderInput{Profile: p, Nodes: tc.nodes}
			if tc.in != nil {
				tc.in(&in)
			}
			_, _, err := adapterByName(t, tc.core).Render(in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

// TestGroupWithoutMembersTakesEveryNode: an omitted members list means every
// node of the profile, disabled ones excluded.
func TestGroupWithoutMembersTakesEveryNode(t *testing.T) {
	p := baseProfile()
	p.Groups[0].Members = nil
	link := "vless://33333333-3333-3333-3333-333333333333@example.com:443?security=tls#x"
	p.Nodes = []profile.ManualNode{
		{Name: "on", URI: link},
		{Name: "off", URI: link, Disabled: true},
	}
	nodes := []subscription.Node{
		vlessNode("sub-x", "sub:work"),
		vlessNode("on-x", "manual:on"),
		vlessNode("off-x", "manual:off"),
	}
	cfg, _, err := adapterByName(t, CoreLX).Render(core.RenderInput{Profile: p, Nodes: nodes})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Outbounds []struct {
			Tag       string   `json:"tag"`
			Outbounds []string `json:"outbounds"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal(cfg, &doc); err != nil {
		t.Fatal(err)
	}
	var members []string
	for _, ob := range doc.Outbounds {
		if ob.Tag == "proxy" {
			members = ob.Outbounds
		}
	}
	// The balancer row leads the list; every usable node follows, the
	// disabled one stays out.
	if strings.Join(members, " ") != "proxy-auto sub-x on-x" {
		t.Fatalf("implicit members = %q, want proxy-auto sub-x on-x", members)
	}
}

func TestTransportWarning(t *testing.T) {
	n := vlessNode("a", "sub:work")
	n.Outbound["transport"] = map[string]any{"type": "kcp"}
	_, warns, err := adapterByName(t, CoreLX).Render(core.RenderInput{Profile: baseProfile(), Nodes: []subscription.Node{n}})
	if err != nil {
		t.Fatal(err)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "transport kcp") {
		t.Fatalf("unexpected warnings: %v", warns)
	}

	// xhttp is an lx-only transport: lx takes it silently, upstream warns.
	n.Outbound["transport"] = map[string]any{"type": "xhttp"}
	if _, warns, err = adapterByName(t, CoreLX).Render(core.RenderInput{Profile: baseProfile(), Nodes: []subscription.Node{n}}); err != nil {
		t.Fatal(err)
	}
	if len(warns) != 0 {
		t.Fatalf("lx must accept xhttp, got %v", warns)
	}
	p := baseProfile()
	p.Core = CoreUpstream
	if _, warns, err = adapterByName(t, CoreUpstream).Render(core.RenderInput{Profile: p, Nodes: []subscription.Node{n}}); err != nil {
		t.Fatal(err)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "xhttp") {
		t.Fatalf("upstream must warn about xhttp, got %v", warns)
	}
}

func TestCapsMatrix(t *testing.T) {
	want := map[string]map[profile.Strategy]core.Support{
		CoreLX: {
			profile.Fastest: core.Exact, profile.RoundRobin: core.Exact,
			profile.Sticky: core.Exact, profile.Failover: core.Exact,
		},
		CoreUpstream: {
			profile.Fastest: core.Exact, profile.RoundRobin: core.Unsupported,
			profile.Sticky: core.Unsupported, profile.Failover: core.Unsupported,
		},
	}
	ads := Adapters()
	if len(ads) != 2 || ads[0].Name() != CoreLX {
		t.Fatalf("unexpected adapters: %v", ads)
	}
	for _, ad := range ads {
		caps := ad.Capabilities()
		if !caps.TUN || !caps.Mixed || caps.Stats != core.StatsClash || !caps.DelayTest || !caps.GeoSRS {
			t.Errorf("%s: unexpected caps %+v", ad.Name(), caps)
		}
		for s, support := range want[ad.Name()] {
			if got := caps.Supports(s); got != support {
				t.Errorf("%s/%s: got %v want %v", ad.Name(), s, got, support)
			}
		}
		if got := ad.Args("/tmp/c.json"); strings.Join(got, " ") != "run -c /tmp/c.json" {
			t.Errorf("%s args: %v", ad.Name(), got)
		}
		if got := ad.CheckArgs("/tmp/c.json"); strings.Join(got, " ") != "check -c /tmp/c.json" {
			t.Errorf("%s check args: %v", ad.Name(), got)
		}
	}
}

func TestCheckIncludesStderr(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-core")
	script := "#!/bin/sh\necho 'FATAL decode config: bad field' >&2\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ad := adapterByName(t, CoreLX)
	err := ad.Check(bin, filepath.Join(dir, "config.json"))
	if err == nil || !strings.Contains(err.Error(), "FATAL decode config: bad field") {
		t.Fatalf("want core stderr in the error, got %v", err)
	}

	ok := filepath.Join(dir, "ok-core")
	if err := os.WriteFile(ok, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ad.Check(ok, filepath.Join(dir, "config.json")); err != nil {
		t.Fatalf("check must pass: %v", err)
	}
}

// A wg-quick conf with a DNS line makes every proxy-detoured resolver go to
// that server over UDP through the proxy; two endpoints with different DNS
// lines leave the profile DNS alone.
func TestRenderNodeDNSOverride(t *testing.T) {
	wg := func(tag string, dns []string) subscription.Node {
		ob := map[string]any{
			"type": "wireguard", "address": []string{"10.0.0.2/32"}, "private_key": "x",
			"mtu":   1280,
			"peers": []any{map[string]any{"address": "192.0.2.10:51820", "public_key": "k", "allowed_ips": []string{"0.0.0.0/0"}}},
		}
		if dns != nil {
			ob[subscription.NodeDNSKey] = dns
		}
		return subscription.Node{Tag: tag, Name: tag, Source: "manual:" + tag, Protocol: "wireguard", Outbound: ob}
	}
	render := func(nodes []subscription.Node) map[string]any {
		p := baseProfile()
		members := make([]string, 0, len(nodes))
		for _, n := range nodes {
			members = append(members, n.Source)
		}
		p.Groups[0].Members = members
		buf, _, err := adapterByName(t, CoreLX).Render(core.RenderInput{Profile: p, Nodes: nodes})
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		if err := json.Unmarshal(buf, &cfg); err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	byTag := func(cfg map[string]any) map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, s := range cfg["dns"].(map[string]any)["servers"].([]any) {
			m := s.(map[string]any)
			out[m["tag"].(string)] = m
		}
		return out
	}

	cfg := render([]subscription.Node{wg("wg-a", []string{"172.29.172.254", "1.0.0.1"})})
	s := byTag(cfg)
	if s["proxy-dns"]["type"] != "udp" || s["proxy-dns"]["server"] != "172.29.172.254" || s["proxy-dns"]["server_port"] != float64(53) {
		t.Fatalf("proxy-dns = %v", s["proxy-dns"])
	}
	if s["direct-dns"]["server"] != "8.8.8.8" || s["direct-dns"]["type"] != "udp" {
		t.Fatalf("direct resolver must stay: %v", s["direct-dns"])
	}
	for _, e := range cfg["endpoints"].([]any) {
		if _, ok := e.(map[string]any)[subscription.NodeDNSKey]; ok {
			t.Fatal("node DNS must not reach the core")
		}
	}

	cfg = render([]subscription.Node{wg("wg-a", []string{"172.29.172.254"}), wg("wg-b", []string{"10.0.0.53"})})
	s = byTag(cfg)
	if s["proxy-dns"]["type"] == "udp" {
		t.Fatalf("mixed node DNS must not override: %v", s["proxy-dns"])
	}

	// A non-wireguard node may carry the proxy group, where the endpoint's
	// private resolver is unreachable: the profile DNS must survive.
	vless := subscription.Node{Tag: "nl", Name: "nl", Source: "manual:nl", Protocol: "vless",
		Outbound: map[string]any{"type": "vless", "server": "192.0.2.1", "server_port": 443, "uuid": "u", "tls": map[string]any{"enabled": true}}}
	cfg = render([]subscription.Node{wg("wg-a", []string{"172.29.172.254", "1.0.0.1"}), vless})
	s = byTag(cfg)
	if s["proxy-dns"]["type"] == "udp" {
		t.Fatalf("endpoint resolver must not override a mixed profile: %v", s["proxy-dns"])
	}
}

// The core must take over the system resolver in TUN mode: per-rule address
// families (ipv4_only for direct answers) only reach the apps when their
// queries flow through the core.
func TestRenderTUNTakesSystemDNS(t *testing.T) {
	p := baseProfile()
	p.Engine.Mode = "tun"
	nodes := []subscription.Node{vlessNode("a", "sub:work")}
	for _, name := range []string{CoreLX, CoreUpstream} {
		buf, _, err := adapterByName(t, name).Render(core.RenderInput{Profile: p, Nodes: nodes})
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(buf, []byte("dns_mode")) {
			t.Fatalf("%s: tun inbound still pins dns_mode:\n%s", name, buf)
		}
	}
}
