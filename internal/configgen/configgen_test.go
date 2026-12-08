package configgen

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"forkbox/internal/core"
	"forkbox/internal/profile"
	"forkbox/internal/routing"
	"forkbox/internal/subscription"
)

func node(name string) subscription.Node {
	return subscription.Node{
		Name:     name,
		Protocol: "vless",
		Outbound: map[string]any{"type": "vless", "server": "example.com", "server_port": 443},
	}
}

func tagsOf(nodes []subscription.Node) []string {
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.Tag
	}
	return out
}

func findNode(t *testing.T, nodes []subscription.Node, name, source string) subscription.Node {
	t.Helper()
	for _, n := range nodes {
		if n.Name == name && n.Source == source {
			return n
		}
	}
	t.Fatalf("node %q from %q not found in %v", name, source, tagsOf(nodes))
	return subscription.Node{}
}

func TestResolveNodesTags(t *testing.T) {
	p := &profile.Profile{
		Version: profile.SchemaVersion,
		Name:    "test",
		Core:    "sing-box",
		Subscriptions: []profile.Subscription{
			{ID: "a"},
			{ID: "b", Fold: "group"},
		},
		Nodes: []profile.ManualNode{
			{Name: "m1", URI: "vless://11111111-1111-1111-1111-111111111111@m1.example.com:443?security=tls#link-name"},
			{Name: "m2", URI: "vless://22222222-2222-2222-2222-222222222222@m2.example.com:443?security=tls#link-name"},
		},
		Groups: []profile.Group{
			{Tag: "proxy", Strategy: profile.Fastest, Members: []string{"sub:a", "sub:b"}},
		},
	}
	subNodes := map[string][]subscription.Node{
		"a": {node("x"), node("x"), node("y"), node("proxy")},
		"b": {node("x"), node("b"), node("b-auto")},
	}
	nodes, err := ResolveNodes(p, subNodes)
	if err != nil {
		t.Fatalf("ResolveNodes: %v", err)
	}
	if len(nodes) != 9 {
		t.Fatalf("got %d nodes, want 9", len(nodes))
	}
	seen := map[string]bool{}
	for _, n := range nodes {
		if n.Tag == "" {
			t.Fatalf("node %q has an empty tag", n.Name)
		}
		if seen[n.Tag] {
			t.Fatalf("duplicate tag %q", n.Tag)
		}
		seen[n.Tag] = true
		for _, r := range []string{"direct", "block", "proxy", "proxy-auto", "b", "b-auto"} {
			if n.Tag == r {
				t.Fatalf("node %q took reserved tag %q", n.Name, r)
			}
		}
	}

	// Collisions get a numeric suffix, manual names win over link remarks.
	if got := findNode(t, nodes, "x", "sub:a").Tag; got != "x" && got != "x (2)" {
		t.Fatalf("unexpected first x tag %q", got)
	}
	if got := findNode(t, nodes, "x", "sub:b").Tag; got == "x" {
		t.Fatalf("x from sub:b kept a duplicate tag")
	}
	if got := findNode(t, nodes, "proxy", "sub:a").Tag; got != "proxy (2)" {
		t.Fatalf("node colliding with group tag: got %q, want %q", got, "proxy (2)")
	}
	for _, name := range []string{"b", "b-auto"} {
		n := findNode(t, nodes, name, "sub:b")
		if n.Tag == name {
			t.Fatalf("fold subscription umbrella tag %q was not reserved: %q", name, n.Tag)
		}
	}
	if got := findNode(t, nodes, "m1", "manual:m1").Tag; got != "m1" {
		t.Fatalf("manual tag %q, want %q", got, "m1")
	}
	if got := findNode(t, nodes, "m2", "manual:m2").Name; got != "m2" {
		t.Fatalf("manual name %q, want %q", got, "m2")
	}
}

func TestResolveNodesIgnoresStaleCache(t *testing.T) {
	p := &profile.Profile{
		Subscriptions: []profile.Subscription{{ID: "a"}},
		Groups:        []profile.Group{{Tag: "g", Members: []string{"sub:a"}}},
	}
	subNodes := map[string][]subscription.Node{
		"a":       {},
		"deleted": {node("gone")},
	}
	// An empty cached body for a subscribed id is not an error unless members
	// can be expanded; check the error path separately below.
	if _, err := ResolveNodes(p, subNodes); err == nil {
		t.Fatal("expected an error for a subscription without nodes")
	}
	delete(subNodes, "a")
	nodes, err := ResolveNodes(p, subNodes)
	if err != nil {
		t.Fatalf("ResolveNodes with a missing cache entry: %v", err)
	}
	if len(nodes) != 0 {
		t.Fatalf("stale cache leaked %d nodes", len(nodes))
	}
}

func TestResolveNodesBadFilter(t *testing.T) {
	p := &profile.Profile{
		Subscriptions: []profile.Subscription{{ID: "a", Filter: profile.Filter{Include: []string{"("}}}},
	}
	_, err := ResolveNodes(p, map[string][]subscription.Node{"a": {node("x")}})
	if err == nil {
		t.Fatal("expected an error for an invalid include regexp")
	}
}

func TestResolveNodesBadManualLink(t *testing.T) {
	p := &profile.Profile{Nodes: []profile.ManualNode{{Name: "bad", URI: "not a link"}}}
	if _, err := ResolveNodes(p, nil); err == nil {
		t.Fatal("expected an error for an invalid share link")
	}
}

func TestRevision(t *testing.T) {
	p := &profile.Profile{Version: profile.SchemaVersion, Name: "test", Core: "sing-box"}
	bodies := map[string][]byte{"a": []byte("one"), "b": []byte("two")}
	base, err := Revision(p, bodies, "sing-box", "1.14.7")
	if err != nil {
		t.Fatalf("Revision: %v", err)
	}
	if len(base) != 64 {
		t.Fatalf("revision %q is not a full sha256 hex", base)
	}
	again, err := Revision(p, bodies, "sing-box", "1.14.7")
	if err != nil || again != base {
		t.Fatalf("revision is not deterministic: %q vs %q (%v)", base, again, err)
	}
	shuffled := map[string][]byte{"b": []byte("two"), "a": []byte("one")}
	if got, _ := Revision(p, shuffled, "sing-box", "1.14.7"); got != base {
		t.Fatal("revision depends on map iteration order")
	}
	if got, _ := Revision(p, map[string][]byte{"a": []byte("one"), "b": []byte("two!")}, "sing-box", "1.14.7"); got == base {
		t.Fatal("revision ignores a subscription body change")
	}
	if got, _ := Revision(p, bodies, "xray", "1.14.7"); got == base {
		t.Fatal("revision ignores the core name")
	}
	if got, _ := Revision(p, bodies, "sing-box", "1.14.8"); got == base {
		t.Fatal("revision ignores the core version")
	}
	other := &profile.Profile{Version: profile.SchemaVersion, Name: "test2", Core: "sing-box"}
	if got, _ := Revision(other, bodies, "sing-box", "1.14.7"); got == base {
		t.Fatal("revision ignores the profile")
	}
}

func TestRedactConfig(t *testing.T) {
	raw := []byte(`{
		"outbounds": [
			{"type": "vless", "tag": "n1", "uuid": "UUIDVAL", "server": "example.com",
			 "tls": {"server_name": "example.com", "reality": {"private_key": "PRIVKEY", "public_key": "pub"}},
			 "transport": {"type": "ws", "headers": {"Authorization": "keep", "token": "TOKVAL"}}},
			{"type": "wireguard", "peers": [{"public_key": "pub", "pre_shared_key": "PREKEY", "psk": "PSKVAL"}]}
		],
		"experimental": {"clash_api": {"secret": "APISECRET", "external_controller": "127.0.0.1:2090"}},
		"dns": {"servers": [{"type": "https", "tag": "dns-remote", "server": "https://user:pass@dns.example.com/dns-query", "password_hash": "HASHVAL"}]},
		"hosts": {"example.com": ["1.2.3.4"]},
		"probe": {"url": "https://example.com/generate_204", "port": 443}
	}`)
	out, err := RedactConfig(raw)
	if err != nil {
		t.Fatalf("RedactConfig: %v", err)
	}
	text := string(out)
	for _, leak := range []string{"UUIDVAL", "PRIVKEY", "TOKVAL", "PREKEY", "PSKVAL", "APISECRET", "user:pass", "HASHVAL"} {
		if strings.Contains(text, leak) {
			t.Fatalf("secret %q leaked into redacted config:\n%s", leak, text)
		}
	}
	if got := strings.Count(text, Redacted); got != 8 {
		t.Fatalf("expected 8 masks, got %d:\n%s", got, text)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("redacted config is not valid JSON: %v", err)
	}
	ob := doc["outbounds"].([]any)[0].(map[string]any)
	if ob["uuid"] != Redacted {
		t.Fatalf("uuid not masked: %v", ob["uuid"])
	}
	for _, k := range []string{"tag", "server"} {
		if ob[k] == Redacted {
			t.Fatalf("key %q must stay intact", k)
		}
	}
	if got := ob["tls"].(map[string]any)["reality"].(map[string]any)["public_key"]; got == Redacted {
		t.Fatal("public_key must not be masked")
	}
	dnsServer := doc["dns"].(map[string]any)["servers"].([]any)[0].(map[string]any)
	if got := dnsServer["server"]; got != "https://***REDACTED***@dns.example.com/dns-query" {
		t.Fatalf("userinfo not masked: %v", got)
	}
	if got := doc["probe"].(map[string]any)["url"]; got != "https://example.com/generate_204" {
		t.Fatalf("url without userinfo changed: %v", got)
	}
	if !json.Valid(out) || !strings.Contains(text, "\n  ") {
		t.Fatal("redacted config is not indented JSON")
	}
}

func TestRedactConfigInvalidJSON(t *testing.T) {
	if _, err := RedactConfig([]byte("{")); err == nil {
		t.Fatal("expected an error for invalid JSON")
	}
}

// fakeAdapter is a minimal core adapter for build tests.
type fakeAdapter struct {
	calls int
	err   error
}

func (f *fakeAdapter) Name() string               { return "fake" }
func (f *fakeAdapter) Capabilities() core.Caps    { return core.Caps{} }
func (f *fakeAdapter) Args(string) []string       { return nil }
func (f *fakeAdapter) CheckArgs(string) []string  { return nil }
func (f *fakeAdapter) Check(string, string) error { return nil }

func (f *fakeAdapter) Render(in core.RenderInput) ([]byte, []string, error) {
	f.calls++
	if f.err != nil {
		return nil, nil, f.err
	}
	cfg, err := json.Marshal(map[string]any{
		"profile": in.Profile.Name,
		"nodes":   tagsOf(in.Nodes),
		"clash":   in.ClashListen,
	})
	return cfg, []string{"fake"}, err
}

func buildProfile() *profile.Profile {
	p := profile.Default("test")
	p.Subscriptions = []profile.Subscription{{ID: "sub1", URL: "https://sub.example.com/a"}}
	p.Nodes = []profile.ManualNode{{Name: "m1", URI: "vless://33333333-3333-3333-3333-333333333333@m1.example.com:443?security=tls#m1"}}
	p.Groups = []profile.Group{{Tag: "proxy", Strategy: profile.Fastest, Members: []string{"sub:sub1", "manual:m1"}}}
	p.Routing.Final = "proxy"
	return p
}

// TestProcessWarnings: an exact path that is missing on this machine is a
// warning; in proxy mode every process matcher gets a scope warning.
func TestProcessWarnings(t *testing.T) {
	p := buildProfile()
	p.Engine.Mode = profile.ModeTUN
	p.Routing.Rules = []routing.Rule{{
		ID: "apps", Process: []string{"curl", "/usr/bin/env", "/usr/lib/firefox/"}, Target: routing.Direct,
	}}
	if w := processWarnings(p); len(w) != 0 {
		t.Fatalf("warnings = %v, want none", w)
	}
	p.Routing.Rules[0].Process = []string{"curl", "/no/such/binary"}
	p.Routing.Rules[0].Disabled = true
	if w := processWarnings(p); len(w) != 0 {
		t.Fatalf("disabled rules must not warn: %v", w)
	}
	p.Routing.Rules[0].Disabled = false
	w := processWarnings(p)
	if len(w) != 1 || !strings.Contains(w[0], "/no/such/binary") {
		t.Fatalf("warnings = %v, want the missing path", w)
	}
	p.Engine.Mode = profile.ModeProxy
	w = processWarnings(p)
	if len(w) != 2 || !strings.Contains(w[1], "local proxy") {
		t.Fatalf("warnings = %v, want the proxy-mode scope", w)
	}
}

func TestBuild(t *testing.T) {
	p := buildProfile()
	ad := &fakeAdapter{}
	b, err := Build(p, map[string][]subscription.Node{"sub1": {node("x")}}, Options{
		Adapter:     ad,
		ClashListen: "127.0.0.1:2090",
		RunDir:      "/run/forkbox/cores/sing-box",
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if ad.calls != 1 {
		t.Fatalf("adapter rendered %d times", ad.calls)
	}
	if len(b.Nodes) != 2 || len(b.Warnings) != 1 || b.Warnings[0] != "fake" {
		t.Fatalf("unexpected build result: %d nodes, warnings %v", len(b.Nodes), b.Warnings)
	}
	if !strings.Contains(string(b.Config), "127.0.0.1:2090") {
		t.Fatalf("render input not forwarded: %s", b.Config)
	}
}

func TestBuildSkipsDisabledEntries(t *testing.T) {
	p := buildProfile()
	p.Subscriptions[0].Disabled = true
	p.Nodes[0].Disabled = true
	p.Nodes[0].URI = "not a share link"
	subs := map[string][]subscription.Node{"sub1": {node("x")}}
	b, err := Build(p, subs, Options{Adapter: &fakeAdapter{}})
	if err != nil {
		t.Fatalf("disabled entries must not fail the build: %v", err)
	}
	if len(b.Nodes) != 0 {
		t.Fatalf("disabled entries leaked into the build: %+v", b.Nodes)
	}
	p.Subscriptions[0].Disabled = false
	p.Nodes[0].Disabled = false
	p.Nodes[0].URI = "vless://33333333-3333-3333-3333-333333333333@m1.example.com:443?security=tls#m1"
	b, err = Build(p, subs, Options{Adapter: &fakeAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Nodes) != 2 {
		t.Fatalf("enabled again: %d nodes, want 2", len(b.Nodes))
	}
}

func TestBuildInvalidProfile(t *testing.T) {
	p := buildProfile()
	p.Core = ""
	if _, err := Build(p, nil, Options{Adapter: &fakeAdapter{}}); err == nil {
		t.Fatal("expected profile validation error")
	}
}

func TestBuildRenderError(t *testing.T) {
	want := errors.New("boom")
	if _, err := Build(buildProfile(), nil, Options{Adapter: &fakeAdapter{err: want}}); !errors.Is(err, want) {
		t.Fatalf("render error not propagated: %v", err)
	}
}
