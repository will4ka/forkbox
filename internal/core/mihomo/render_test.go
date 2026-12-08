package mihomo

import (
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"forkbox/internal/core"
	"forkbox/internal/profile"
	"forkbox/internal/routing"
	"forkbox/internal/subscription"
)

func TestCaps(t *testing.T) {
	ad := Adapters()[0]
	if ad.Name() != Core {
		t.Fatalf("name = %q", ad.Name())
	}
	caps := ad.Capabilities()
	if !caps.TUN || !caps.Mixed || !caps.DelayTest {
		t.Fatalf("caps: %+v", caps)
	}
	if caps.Stats != core.StatsClash {
		t.Fatalf("stats = %q", caps.Stats)
	}
	if caps.GeoSRS {
		t.Fatal("mihomo reads .dat geodata, not SRS files")
	}
	for _, s := range []profile.Strategy{profile.Fastest, profile.Failover, profile.RoundRobin, profile.Sticky} {
		if got := caps.Supports(s); got != core.Exact {
			t.Fatalf("strategy %s = %v", s, got)
		}
	}
}

func TestArgs(t *testing.T) {
	ad := Adapters()[0]
	run := strings.Join(ad.Args("/run/forkbox/cores/mihomo/config.json"), " ")
	if run != "-d /run/forkbox/cores/mihomo -f /run/forkbox/cores/mihomo/config.json" {
		t.Fatalf("args = %q", run)
	}
	check := strings.Join(ad.CheckArgs("/run/forkbox/cores/mihomo/config.json"), " ")
	if check != "-t -d /run/forkbox/cores/mihomo -f /run/forkbox/cores/mihomo/config.json" {
		t.Fatalf("check args = %q", check)
	}
}

// TestGroups maps every strategy to its proxy-group type.
func TestGroups(t *testing.T) {
	cases := []struct {
		name     string
		typ      string
		strategy string
		lazy     bool
		interval int
	}{
		{"fastest", "url-test", "", false, 300},
		{"failover", "fallback", "", false, 180},
		{"round-robin", "load-balance", "round-robin", true, 180},
		{"sticky", "load-balance", "consistent-hashing", true, 180},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, _ := renderCase(t, c.name)
			var doc config
			if err := yaml.Unmarshal(cfg, &doc); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if len(doc.ProxyGroups) != 2 {
				t.Fatalf("groups = %+v", doc.ProxyGroups)
			}
			sel, auto := doc.ProxyGroups[0], doc.ProxyGroups[1]
			if sel.Type != "select" || sel.Name != "proxy" || sel.Proxies[0] != "proxy-auto" {
				t.Fatalf("select group = %+v", sel)
			}
			if auto.Name != "proxy-auto" || auto.Type != c.typ || auto.Strategy != c.strategy || auto.Lazy != c.lazy {
				t.Fatalf("auto group = %+v", auto)
			}
			// case-fastest sets test.interval: 5m, the others keep the default 3m.
			if auto.Interval != c.interval || auto.URL != "https://www.gstatic.com/generate_204" {
				t.Fatalf("auto test = %+v", auto)
			}
			// Every member must exist as a proxy.
			names := map[string]bool{}
			for _, p := range doc.Proxies {
				names[p["name"].(string)] = true
			}
			for _, m := range auto.Proxies {
				if !names[m] {
					t.Fatalf("group member %q has no proxy", m)
				}
			}
		})
	}
}

// TestTunAndPorts checks the TUN capture and the local listeners.
func TestTunAndPorts(t *testing.T) {
	cfg, _ := renderCase(t, "default")
	var doc config
	if err := yaml.Unmarshal(cfg, &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if doc.MixedPort != 7890 || doc.Port != 7891 || doc.SocksPort != 7892 {
		t.Fatalf("ports: mixed=%d http=%d socks=%d", doc.MixedPort, doc.Port, doc.SocksPort)
	}
	if doc.ExternalController != testClash || doc.Secret != testSecret {
		t.Fatalf("clash api: %q %q", doc.ExternalController, doc.Secret)
	}
	tun := doc.TUN
	if tun == nil || !tun.Enable || tun.Stack != "mixed" || !tun.AutoRoute || !tun.AutoDetectInterface || !tun.StrictRoute {
		t.Fatalf("tun = %+v", tun)
	}
	if len(tun.DNSHijack) != 1 || tun.DNSHijack[0] != "any:53" {
		t.Fatalf("dns-hijack = %v", tun.DNSHijack)
	}
	dns := doc.DNS
	if dns == nil || !dns.Enable || dns.EnhancedMode != "redir-host" {
		t.Fatalf("dns = %+v", dns)
	}
	joined := strings.Join(dns.NameServer, " ")
	if !strings.Contains(joined, "https://1.1.1.1:443#proxy") || !strings.Contains(joined, "8.8.8.8") {
		t.Fatalf("nameserver = %v", dns.NameServer)
	}
	if len(dns.DefaultNameServer) != 1 || dns.DefaultNameServer[0] != "8.8.8.8" {
		t.Fatalf("default-nameserver = %v", dns.DefaultNameServer)
	}
	if got := strings.Join(dns.NameServerPolicy["+.corp.example"], " "); got != "8.8.8.8" {
		t.Fatalf("nameserver-policy = %v", dns.NameServerPolicy)
	}
}

func TestProxyModeHasNoTun(t *testing.T) {
	p, err := profile.Load(casePath("default"))
	if err != nil {
		t.Fatal(err)
	}
	p.Engine.Mode = "proxy"
	p.Inbounds.TUN.Enabled = false
	cfg, _, err := Adapters()[0].Render(core.RenderInput{Profile: p, Nodes: loadNodes(t, casePath("default"))})
	if err != nil {
		t.Fatal(err)
	}
	var doc config
	if err := yaml.Unmarshal(cfg, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.TUN != nil {
		t.Fatalf("proxy mode rendered a tun block: %+v", doc.TUN)
	}
	if doc.MixedPort != 7890 {
		t.Fatalf("mixed-port = %d", doc.MixedPort)
	}
}

// TestProtocols covers the node conversion matrix.
func TestProtocols(t *testing.T) {
	cfg, _ := renderCase(t, "protocols")
	var doc config
	if err := yaml.Unmarshal(cfg, &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	byName := map[string]map[string]any{}
	for _, p := range doc.Proxies {
		byName[p["name"].(string)] = p
	}
	if len(byName) != 7 {
		t.Fatalf("proxies = %d", len(byName))
	}
	reality := byName["reality"]
	if reality["type"] != "vless" || reality["flow"] != "xtls-rprx-vision" || reality["tls"] != true {
		t.Fatalf("reality = %+v", reality)
	}
	ro, _ := reality["reality-opts"].(map[string]any)
	if ro["public-key"] != "PUBLICKEYPUBLICKEYPUBLICKEYPUBLICKEYPUB" || ro["short-id"] != "0123abcd" {
		t.Fatalf("reality-opts = %+v", ro)
	}
	if reality["client-fingerprint"] != "chrome" || reality["network"] != "tcp" {
		t.Fatalf("reality extras = %+v", reality)
	}
	vm := byName["vmess-ws"]
	if vm["type"] != "vmess" || vm["cipher"] != "auto" || vm["alterId"] != 2 || vm["network"] != "ws" {
		t.Fatalf("vmess = %+v", vm)
	}
	ws, _ := vm["ws-opts"].(map[string]any)
	if ws["path"] != "/vm" {
		t.Fatalf("ws-opts = %+v", ws)
	}
	tj := byName["trojan-grpc"]
	if tj["type"] != "trojan" || tj["network"] != "grpc" || tj["skip-cert-verify"] != true {
		t.Fatalf("trojan = %+v", tj)
	}
	if gr, _ := tj["grpc-opts"].(map[string]any); gr["grpc-service-name"] != "gs" {
		t.Fatalf("grpc-opts = %+v", tj["grpc-opts"])
	}
	if ss := byName["ss"]; ss["type"] != "ss" || ss["cipher"] != "chacha20-ietf-poly1305" {
		t.Fatalf("ss = %+v", ss)
	}
	hy := byName["hy2"]
	if hy["type"] != "hysteria2" || hy["obfs"] != "salamander" || hy["obfs-password"] != "obfs-pass" || hy["up"] != 100 || hy["down"] != 200 {
		t.Fatalf("hysteria2 = %+v", hy)
	}
	tu := byName["tuic"]
	if tu["type"] != "tuic" || tu["congestion-controller"] != "bbr" || tu["udp-relay-mode"] != "native" {
		t.Fatalf("tuic = %+v", tu)
	}
	wg := byName["wg"]
	if wg["type"] != "wireguard" || wg["server"] != "192.0.2.26" || wg["port"] != 51820 || wg["private-key"] == "" {
		t.Fatalf("wireguard = %+v", wg)
	}
	if wg["ip"] != "10.0.0.2/32" {
		t.Fatalf("wireguard ip = %+v", wg["ip"])
	}
}

// TestUnsupportedNodeSkipped keeps unsupported nodes out of proxies and
// groups, with a warning instead of silent loss.
func TestUnsupportedNodeSkipped(t *testing.T) {
	cfg, warns := renderCase(t, "unsupported")
	var doc config
	if err := yaml.Unmarshal(cfg, &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	names := map[string]map[string]any{}
	for _, p := range doc.Proxies {
		names[p["name"].(string)] = p
	}
	if _, ok := names["mieru"]; ok {
		t.Fatal("unsupported node type must be dropped")
	}
	for _, g := range doc.ProxyGroups {
		for _, m := range g.Proxies {
			if m == "mieru" {
				t.Fatalf("group %s references a dropped node", g.Name)
			}
		}
	}
	awg := names["awg"]
	if awg == nil || awg["type"] != "wireguard" {
		t.Fatalf("AmneziaWG node must render as wireguard with amnezia-wg-option: %+v", awg)
	}
	if _, ok := awg["amnezia-wg-option"]; !ok {
		t.Fatalf("AmneziaWG node lost its amnezia-wg-option: %+v", awg)
	}
	var mieruWarn bool
	for _, w := range warns {
		if strings.Contains(w, "AmneziaWG") {
			t.Fatalf("AmneziaWG must not warn anymore: %v", warns)
		}
		if strings.Contains(w, "mieru") {
			mieruWarn = true
		}
	}
	if !mieruWarn {
		t.Fatalf("warnings = %v", warns)
	}
}

// TestRules covers ordering, geo mapping and the final rule.
func TestRules(t *testing.T) {
	cfg, _ := renderCase(t, "final-block")
	var doc config
	if err := yaml.Unmarshal(cfg, &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := []string{
		"OR,((DOMAIN-SUFFIX,ads.example),(DOMAIN-SUFFIX,tracker.example)),REJECT",
		"GEOIP,LAN,DIRECT",
		"IP-CIDR,203.0.113.0/24,proxy",
		"MATCH,REJECT",
	}
	if strings.Join(doc.Rules, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rules:\n%s", strings.Join(doc.Rules, "\n"))
	}

	geo, warns := renderCase(t, "geo")
	if err := yaml.Unmarshal(geo, &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	joined := strings.Join(doc.Rules, "\n")
	for _, frag := range []string{"GEOSITE,category-ru", "GEOIP,RU", "GEOIP,DE", "MATCH,proxy"} {
		if !strings.Contains(joined, frag) {
			t.Fatalf("geo rules missing %q:\n%s", frag, joined)
		}
	}
	if !doc.GeodataMode || !doc.GeoAutoUpdate {
		t.Fatal("GEOSITE/GEOIP need geodata-mode and geo-auto-update")
	}
	var tldWarn bool
	for _, w := range warns {
		if strings.Contains(w, "tld-zw") {
			tldWarn = true
		}
	}
	if !tldWarn {
		t.Fatalf("no tld warning in %v", warns)
	}
}

// TestNoClashSecret rejects an API listen without a secret.
func TestNoClashSecret(t *testing.T) {
	p, err := profile.Load(casePath("default"))
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = Adapters()[0].Render(core.RenderInput{Profile: p, ClashListen: "127.0.0.1:2090"})
	if err == nil {
		t.Fatal("expected an error without a secret")
	}
}

// TestEmptyGroupError reports a group whose every member was dropped.
// TestDisabledMembers: a switched-off subscription or manual node is dropped
// from every group, even when its nodes are still in the input.
func TestDisabledMembers(t *testing.T) {
	p := profile.Default("t")
	p.Subscriptions = []profile.Subscription{{ID: "work", URL: "https://example.com/sub", Fold: "group", Disabled: true}}
	p.Nodes = []profile.ManualNode{{Name: "home", URI: "vless://x", Disabled: true}, {Name: "on", URI: "vless://x"}}
	p.Groups[0].Members = []string{"sub:work", "manual:home", "manual:on"}
	vless := func(tag, source string) subscription.Node {
		return subscription.Node{Tag: tag, Name: tag, Source: source, Protocol: "vless", Outbound: map[string]any{
			"type": "vless", "server": "192.0.2.1", "server_port": 443,
			"uuid": "00000000-0000-0000-0000-000000000001",
		}}
	}
	nodes := []subscription.Node{vless("home-x", "manual:home"), vless("on-x", "manual:on")}
	cfg, _, err := Adapters()[0].Render(core.RenderInput{Profile: p, Nodes: nodes})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Groups []struct {
			Name    string   `yaml:"name"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(cfg, &doc); err != nil {
		t.Fatal(err)
	}
	var select_, umbrella string
	for _, g := range doc.Groups {
		switch g.Name {
		case p.Groups[0].Tag:
			select_ = strings.Join(g.Proxies, " ")
		case "work":
			umbrella = g.Name
		}
	}
	if select_ != p.Groups[0].Tag+"-auto on-x" || umbrella != "" {
		t.Fatalf("group members = %q, umbrella = %q; want only the balancing group and on-x, no umbrella", select_, umbrella)
	}
	p.Groups[0].Members = []string{"sub:work", "manual:home"}
	if _, _, err := Adapters()[0].Render(core.RenderInput{Profile: p, Nodes: nodes}); err == nil ||
		!strings.Contains(err.Error(), "has no supported members") {
		t.Fatalf("a group left without enabled members must error, got %v", err)
	}
}

// TestProcessRules: a process rule renders as PROCESS-NAME, PROCESS-PATH and
// PROCESS-PATH-REGEX lines; values of one field are ORed.
func TestProcessRules(t *testing.T) {
	p := profile.Default("t")
	p.Groups[0].Members = []string{"manual:home"}
	p.Routing.Rules = []routing.Rule{{
		ID:      "apps",
		Process: []string{"curl", "/usr/bin/wget", "/usr/lib/firefox/"},
		Target:  routing.Direct,
	}}
	nodes := []subscription.Node{{Tag: "home-x", Name: "home", Source: "manual:home", Protocol: "vless", Outbound: map[string]any{
		"type": "vless", "server": "192.0.2.1", "server_port": 443,
		"uuid": "00000000-0000-0000-0000-000000000001",
	}}}
	cfg, warnings, err := Adapters()[0].Render(core.RenderInput{Profile: p, Nodes: nodes})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Rules []string `yaml:"rules"`
	}
	if err := yaml.Unmarshal(cfg, &doc); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"PROCESS-NAME,curl,DIRECT":                     true,
		"PROCESS-PATH,/usr/bin/wget,DIRECT":            true,
		"PROCESS-PATH-REGEX,^/usr/lib/firefox/,DIRECT": true,
	}
	var got int
	for _, line := range doc.Rules {
		if want[line] {
			got++
		}
	}
	if got != len(want) {
		t.Fatalf("process rules = %v (want %d):\n%s", doc.Rules, len(want), cfg)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
}

// TestGroupIntervalFollowsProfile: the probe interval of the auto group is
// the one from the profile, the default only when it is unset.
func TestGroupIntervalFollowsProfile(t *testing.T) {
	for _, tc := range []struct {
		interval profile.Duration
		want     int
	}{
		{0, groupTestInterval},
		{profile.Duration(2 * time.Minute), 120},
		{profile.Duration(45 * time.Second), 45},
	} {
		p := profile.Default("t")
		p.Groups[0].Test.Interval = tc.interval
		p.Groups[0].Members = []string{"manual:home"}
		nodes := []subscription.Node{{Tag: "home-x", Name: "home", Source: "manual:home", Protocol: "vless", Outbound: map[string]any{
			"type": "vless", "server": "192.0.2.1", "server_port": 443,
			"uuid": "00000000-0000-0000-0000-000000000001",
		}}}
		cfg, _, err := Adapters()[0].Render(core.RenderInput{Profile: p, Nodes: nodes})
		if err != nil {
			t.Fatalf("interval %v: %v", tc.interval, err)
		}
		var doc struct {
			Groups []struct {
				Name     string `yaml:"name"`
				Interval int    `yaml:"interval"`
			} `yaml:"proxy-groups"`
		}
		if err := yaml.Unmarshal(cfg, &doc); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, g := range doc.Groups {
			if g.Name != p.Groups[0].Tag+"-auto" {
				continue
			}
			found = true
			if g.Interval != tc.want {
				t.Fatalf("interval %v: group interval = %d, want %d", tc.interval, g.Interval, tc.want)
			}
		}
		if !found {
			t.Fatalf("interval %v: auto group is missing:\n%s", tc.interval, cfg)
		}
	}
}

func TestEmptyGroupError(t *testing.T) {
	p, err := profile.Load(casePath("unsupported"))
	if err != nil {
		t.Fatal(err)
	}
	nodes := loadNodes(t, casePath("unsupported"))
	// Keep only the unsupported node: the group loses every member.
	p.Groups[0].Members = []string{"manual:mieru"}
	filtered := nodes[:0]
	for _, n := range nodes {
		if n.Tag == "mieru" {
			filtered = append(filtered, n)
		}
	}
	if _, _, err := Adapters()[0].Render(core.RenderInput{Profile: p, Nodes: filtered}); err == nil {
		t.Fatal("expected an error for a group with no supported members")
	}
}
