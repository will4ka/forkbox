package profile_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forkbox/internal/profile"
	"forkbox/internal/state"
)

func canonical(t *testing.T, p *profile.Profile) []byte {
	t.Helper()
	b, err := profile.Canonical(p)
	if err != nil {
		t.Fatalf("canonical: %v", err)
	}
	return b
}

func TestLoadNameIsFileStem(t *testing.T) {
	file := filepath.Join(t.TempDir(), "copy.yaml")
	if err := os.WriteFile(file, []byte("version: 1\nname: original\ngroups: [{name: proxy}]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := profile.Load(file)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.Name != "copy" {
		t.Fatalf("name: got %q, want the file stem", got.Name)
	}
}

func TestDefaultRoundTrip(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "home.yaml")
	p := profile.Default("home")
	if err := profile.Validate(p); err != nil {
		t.Fatalf("default must validate: %v", err)
	}
	if err := profile.Save(file, p); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := profile.Load(file)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !bytes.Equal(canonical(t, p), canonical(t, got)) {
		t.Fatalf("round trip mismatch:\n%s\n%s", canonical(t, p), canonical(t, got))
	}
	if got.Name != "home" {
		t.Fatalf("name: got %q", got.Name)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("perm: got %v", info.Mode().Perm())
	}
}

func TestDefaultValues(t *testing.T) {
	p := profile.Default("work")
	if p.Version != profile.SchemaVersion || p.Name != "work" || p.Core != "sing-box-lx" {
		t.Fatalf("header: %+v", p)
	}
	if p.Engine.Mode != profile.ModeTUN || p.Engine.LogLevel != "info" {
		t.Fatalf("engine: %+v", p.Engine)
	}
	if len(p.Inbounds.TUN.Address) != 2 || p.Inbounds.TUN.MTU != 9000 ||
		p.Inbounds.TUN.Stack != "mixed" || !p.Inbounds.TUN.AutoRoute || !p.Inbounds.TUN.StrictRoute {
		t.Fatalf("tun: %+v", p.Inbounds.TUN)
	}
	if p.Inbounds.Mixed.Port != 2080 || !p.Inbounds.HTTP.Enabled || p.Inbounds.HTTP.Port != 4277 ||
		p.Inbounds.HTTP.Listen != "127.0.0.1" || p.Inbounds.Socks.Enabled {
		t.Fatalf("port inbounds: %+v", p.Inbounds)
	}
	if len(p.DNS.Servers) != 2 || p.DNS.Servers[0].Tag != "proxy-dns" ||
		p.DNS.Servers[1].Tag != "direct-dns" {
		t.Fatalf("dns: %+v", p.DNS)
	}
	if p.Balancing.Strategy != profile.Fastest || p.Balancing.Test.Interval.D() == 0 ||
		p.Balancing.Balancer.Pool != 3 || p.Balancing.Test.Tolerance != 50 {
		t.Fatalf("balancing: %+v", p.Balancing)
	}
	if string(p.Routing.Final) != "proxy" {
		t.Fatalf("final: %q", p.Routing.Final)
	}
	for name, slice := range map[string]bool{
		"balancer.sticky_hash": p.Balancing.Balancer.StickyHash != nil,
		"rules":                p.Routing.Rules != nil,
		"subs":                 p.Subscriptions != nil,
		"nodes":                p.Nodes != nil,
		"rulesets":             p.RuleSets != nil,
		"dns.rules":            p.DNS.Rules != nil,
	} {
		if !slice {
			t.Fatalf("%s must be an empty non-nil slice", name)
		}
	}
}

func TestLoadOverlay(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "over.yaml")
	src := `
inbounds:
  mixed: {port: 1080}
balancing:
  strategy: round-robin
  test: {url: "http://probe.local/204", interval: 5m, tolerance: 30}
nodes:
  - name: home
    uri: "vless://11111111-2222-3333-4444-555555555555@127.0.0.1:443"
`
	if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := profile.Load(file)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if p.Inbounds.Mixed.Port != 1080 {
		t.Fatalf("mixed port: %d", p.Inbounds.Mixed.Port)
	}
	if !p.Inbounds.TUN.Enabled || p.Inbounds.TUN.MTU != 9000 {
		t.Fatalf("tun defaults lost: %+v", p.Inbounds.TUN)
	}
	if p.Version != profile.SchemaVersion || p.Core != "sing-box-lx" {
		t.Fatalf("header defaults lost: %+v", p)
	}
	if p.Engine.Mode != profile.ModeTUN || p.DNS.Strategy != "prefer_ipv4" {
		t.Fatalf("engine/dns defaults lost: %+v", p)
	}
	if len(p.DNS.Servers) != 2 {
		t.Fatalf("dns servers lost: %+v", p.DNS)
	}
	if p.Balancing.Strategy != profile.RoundRobin || p.Balancing.Test.URL != "http://probe.local/204" ||
		p.Balancing.Test.Interval.D() != 5*time.Minute || p.Balancing.Test.Tolerance != 30 {
		t.Fatalf("balancing overlay lost: %+v", p.Balancing)
	}
	if err := profile.Validate(p); err != nil {
		t.Fatalf("overlay must validate: %v", err)
	}
}

func TestLoadWithoutVersion(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "bare.yaml")
	if err := os.WriteFile(file, []byte("description: bare\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := profile.Load(file)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if p.Version != profile.SchemaVersion {
		t.Fatalf("version: %d", p.Version)
	}
	if p.Name != "bare" {
		t.Fatalf("name from stem: %q", p.Name)
	}
}

func TestLoadBadYAML(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(file, []byte("groups: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := profile.Load(file); err == nil {
		t.Fatal("expected parse error")
	} else if !strings.Contains(err.Error(), "bad.yaml") {
		t.Fatalf("error must name the file: %v", err)
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := profile.Load(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Fatal("expected error")
	}
}

func TestSaveLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "t.yaml")
	if err := profile.Save(file, profile.Default("t")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
	if len(entries) != 1 || entries[0].Name() != "t.yaml" {
		t.Fatalf("unexpected dir content: %v", entries)
	}
}

func TestSaveInvalidWritesNothing(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "bad.yaml")
	p := profile.Default("bad")
	p.Core = ""
	if err := profile.Save(file, p); err == nil {
		t.Fatal("expected validation error")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("invalid profile must not be written: %v", err)
	}
}

func TestSaveKeepsOldFileOnInvalid(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "keep.yaml")
	if err := profile.Save(file, profile.Default("keep")); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	p := profile.Default("keep")
	p.Engine.Mode = profile.ModeProxy
	p.Inbounds.TUN.Enabled = true
	if err := profile.Save(file, p); err == nil {
		t.Fatal("expected validation error")
	}
	after, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("old file must stay intact")
	}
}

func TestCanonicalStable(t *testing.T) {
	p := profile.Default("stable")
	p.DNS.Servers[0].Headers = map[string]string{"b": "2", "a": "1", "c": "3"}
	first := canonical(t, p)
	second := canonical(t, p)
	if !bytes.Equal(first, second) {
		t.Fatal("canonical bytes must be stable")
	}
	if i, j := bytes.Index(first, []byte(`"a":"1"`)), bytes.Index(first, []byte(`"b":"2"`)); i < 0 || j < 0 || i > j {
		t.Fatalf("map keys must be sorted: %s", first)
	}
}

func TestNormalizeEmptySlices(t *testing.T) {
	p := &profile.Profile{Name: "x"}
	profile.Normalize(p)
	if p.Version != profile.SchemaVersion || p.Engine.Mode != profile.ModeTUN ||
		p.Engine.LogLevel != "info" || p.Inbounds.TUN.MTU != 9000 ||
		p.Inbounds.TUN.Stack != "mixed" || len(p.Inbounds.TUN.Address) == 0 ||
		p.Inbounds.Mixed.Listen != "127.0.0.1" || p.DNS.Strategy != "prefer_ipv4" {
		t.Fatalf("defaults: %+v", p)
	}
	if p.Balancing.Strategy != profile.Fastest || p.Balancing.Test.Tolerance != 0 {
		t.Fatalf("balancing: %+v", p.Balancing)
	}
	if p.Subscriptions == nil || p.Nodes == nil || p.RuleSets == nil ||
		p.Routing.Rules == nil || p.DNS.Rules == nil || p.DNS.Servers == nil {
		t.Fatal("nil slices must become empty")
	}
	if p.Name != "x" {
		t.Fatalf("name must not change: %q", p.Name)
	}
}

func TestNormalizeBalancingDefaults(t *testing.T) {
	p := &profile.Profile{
		Name: "x",
		Core: "sing-box-lx",
		Balancing: profile.Balancing{
			Test:     profile.TestOptions{Interval: -1},
			Balancer: profile.BalancerOptions{Pool: -1},
		},
	}
	profile.Normalize(p)
	b := p.Balancing
	if b.Strategy != profile.Fastest || b.Test.URL == "" || b.Test.Interval.D() == 0 ||
		b.Balancer.Pool != 3 || b.Balancer.StickyHash == nil {
		t.Fatalf("balancing defaults: %+v", b)
	}
}

func TestLoadMigratesLegacyGroups(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "old.yaml")
	src := `
groups:
  - tag: pool
    strategy: round-robin
    test: {url: "http://legacy.local/204", interval: 7m}
  - tag: fast
    strategy: fastest
    test: {url: "http://legacy-fast.local/204", interval: 2m, tolerance: 15}
    balancer: {pool: 5}
nodes:
  - name: home
    uri: "vless://11111111-2222-3333-4444-555555555555@127.0.0.1:443"
`
	if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := profile.Load(file)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	// The fastest group wins even though it is not the first one; members
	// are dropped: every node participates in the single implicit group.
	if p.Balancing.Strategy != profile.Fastest ||
		p.Balancing.Test.URL != "http://legacy-fast.local/204" ||
		p.Balancing.Test.Interval.D() != 2*time.Minute ||
		p.Balancing.Test.Tolerance != 15 ||
		p.Balancing.Balancer.Pool != 5 {
		t.Fatalf("legacy migration: %+v", p.Balancing)
	}
	if err := profile.Validate(p); err != nil {
		t.Fatalf("migrated profile must validate: %v", err)
	}
}

func TestRedacted(t *testing.T) {
	const uuid = "11111111-2222-3333-4444-555555555555"
	p := profile.Default("secret")
	p.Nodes = []profile.ManualNode{{
		Name: "home",
		URI:  "vless://" + uuid + "@example.com:443?security=tls&pbk=abc#home",
	}}
	p.Subscriptions = []profile.Subscription{{
		ID: "work", URL: "https://sub.example.org/abcdef?token=abc", Fold: "group",
		Filter: profile.Filter{Include: []string{}, Exclude: []string{}},
	}}
	p.DNS.Servers[0].Headers = map[string]string{
		"Authorization": "Bearer topsecret",
		"X-Api-Key":     "keyvalue",
		"User-Agent":    "forkbox",
	}
	out, err := json.Marshal(profile.Redacted(p))
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, bad := range []string{uuid, "?token=abc", "abcdef", "topsecret", "keyvalue", "pbk=abc"} {
		if strings.Contains(s, bad) {
			t.Fatalf("redacted output leaks %q: %s", bad, s)
		}
	}
	if !strings.Contains(s, "https://sub.example.org/") {
		t.Fatalf("subscription host must remain: %s", s)
	}
	if !strings.Contains(s, "vless://example.com:443/") {
		t.Fatalf("node host must remain: %s", s)
	}
	if !strings.Contains(s, `"User-Agent":"forkbox"`) {
		t.Fatalf("benign header must remain: %s", s)
	}
	if p.Nodes[0].URI == "" || !strings.Contains(p.Nodes[0].URI, uuid) {
		t.Fatal("Redacted must not modify the input")
	}
}

func TestStateRoundTripAndDirty(t *testing.T) {
	file := filepath.Join(t.TempDir(), "nested", "state.yaml")
	st, err := state.Load(file)
	if err != nil {
		t.Fatalf("missing file must not error: %v", err)
	}
	if st.ActiveProfile != "" || st.AppliedRevision != "" {
		t.Fatalf("empty state: %+v", st)
	}
	want := &state.State{ActiveProfile: "work", AppliedRevision: "rev1", Core: "sing-box-lx", CoreVersion: "1.14.7"}
	if err := state.Save(file, want); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := state.Load(file)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.ActiveProfile != want.ActiveProfile || got.AppliedRevision != want.AppliedRevision ||
		got.Core != want.Core || got.CoreVersion != want.CoreVersion {
		t.Fatalf("round trip: %+v", got)
	}
	if got.UpdatedAt.IsZero() {
		t.Fatalf("updated_at must be set: %v", got.UpdatedAt)
	}
	if d := time.Since(got.UpdatedAt); d < 0 || d > time.Minute {
		t.Fatalf("updated_at must be now: %v", got.UpdatedAt)
	}
	if got.Dirty("rev1") {
		t.Fatal("same revision must not be dirty")
	}
	if !got.Dirty("rev2") {
		t.Fatal("other revision must be dirty")
	}
	if !st.Dirty("rev2") {
		t.Fatal("an applied revision that differs from the saved one is dirty")
	}
}
