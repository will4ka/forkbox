package routing

import (
	"errors"
	"reflect"
	"testing"

	"forkbox/internal/geo"
)

func testCatalog(t *testing.T) *geo.Catalog {
	t.Helper()
	c, err := geo.Load()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCompileProcessMatchers(t *testing.T) {
	rules := []Rule{{
		ID:      "apps",
		Process: []string{"curl", "/usr/bin/wget", "/usr/lib/firefox/", "", "  "},
		Target:  Direct,
	}}
	res, err := Compile(rules, CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// One rule per process kind, all pointing at the target.
	if len(res.RouteRules) != 3 {
		t.Fatalf("rules = %d, want 3: %v", len(res.RouteRules), res.RouteRules)
	}
	want := []map[string]any{
		{"process_name": []string{"curl"}},
		{"process_path": []string{"/usr/bin/wget"}},
		{"process_path_regex": []string{"^/usr/lib/firefox/"}},
	}
	for i, w := range want {
		got := res.RouteRules[i]
		for key, list := range w {
			if gotList, _ := got[key].([]string); len(gotList) != 1 || gotList[0] != list.([]string)[0] {
				t.Fatalf("rule %d %s = %v, want %v", i, key, got[key], list)
			}
		}
		if got["outbound"] != string(Direct) {
			t.Fatalf("rule %d outbound = %v", i, got["outbound"])
		}
	}
	// A process rule has no domain matchers: no DNS rule and no resolve.
	if len(res.DNSRules) != 0 {
		t.Fatalf("dns rules = %v, want none", res.DNSRules)
	}
	// Process kinds are alternatives: with domain matchers every copy keeps
	// them, so "domain AND any of the processes" keeps its meaning.
	res, err = Compile([]Rule{{
		ID: "mixed", DomainSuffix: []string{"example.com"},
		Process: []string{"curl", "/usr/bin/wget/"}, Target: Block,
	}}, CompileOptions{DNSTag: func(Rule) (string, error) { return "dns", nil }})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.RouteRules) != 2 {
		t.Fatalf("mixed rules = %d, want 2: %v", len(res.RouteRules), res.RouteRules)
	}
	for _, r := range res.RouteRules {
		ds, _ := r["domain_suffix"].([]string)
		if len(ds) != 1 || ds[0] != "example.com" || r["action"] != "reject" {
			t.Fatalf("mixed rule lost its domain or target: %v", r)
		}
	}
	// A quoted prefix survives regex metacharacters.
	res, err = Compile([]Rule{{ID: "fp", Process: []string{"/var/lib/flatpak/app/org.mozilla.firefox/"}, Target: Direct}}, CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	re, _ := res.RouteRules[0]["process_path_regex"].([]string)
	if len(re) != 1 || re[0] != `^/var/lib/flatpak/app/org\.mozilla\.firefox/` {
		t.Fatalf("process_path_regex = %v", re)
	}
}

func TestCompileBasics(t *testing.T) {
	rules := []Rule{
		{ID: "a", Target: Direct, IPIsPrivate: true},
		{ID: "b", Target: Block, RuleSet: []string{"geosite-category-ads-all"}},
		{ID: "c", Disabled: true, Target: Direct, DomainSuffix: []string{"skip.example"}},
		{ID: "d", Target: "proxy", DomainSuffix: []string{"example.com"}},
	}
	c, err := Compile(rules, CompileOptions{
		DNSTag: func(r Rule) (string, error) {
			if r.Target == Direct {
				return "direct-dns", nil
			}
			return "proxy-dns", nil
		},
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	// resolve, private, reject, suffix
	if len(c.RouteRules) != 4 || c.RouteRules[0]["action"] != "resolve" {
		t.Fatalf("route rules = %v", c.RouteRules)
	}
	if c.RouteRules[1]["ip_is_private"] != true || c.RouteRules[1]["outbound"] != "direct" {
		t.Errorf("private rule = %v", c.RouteRules[1])
	}
	if c.RouteRules[2]["action"] != "reject" {
		t.Errorf("block rule must use action reject: %v", c.RouteRules[2])
	}
	if _, ok := c.RouteRules[2]["outbound"]; ok {
		t.Error("block rule must not carry outbound")
	}
	if got := c.RouteRules[3]["domain_suffix"]; !reflect.DeepEqual(got, []string{"example.com"}) {
		t.Errorf("suffix = %v", got)
	}
	if got := c.RouteRules[3]["outbound"]; got != "proxy" {
		t.Errorf("outbound = %v", got)
	}
	if len(c.DNSRules) != 2 {
		t.Fatalf("dns rules = %d, want 2 (suffix rule + ads rule_set): %v", len(c.DNSRules), c.DNSRules)
	}
	if c.DNSRules[0]["server"] != "proxy-dns" {
		t.Errorf("dns server = %v", c.DNSRules[0]["server"])
	}
	if got := c.RuleSets; !reflect.DeepEqual(got, []string{"geosite-category-ads-all"}) {
		t.Errorf("rule sets = %v", got)
	}
}

func TestCompileOrderAndDedup(t *testing.T) {
	rules := []Rule{
		{ID: "1", Target: Block, RuleSet: []string{"geosite-b", "geosite-a"}},
		{ID: "2", Target: Direct, RuleSet: []string{"geosite-a"}},
		{ID: "3", Target: Direct, DomainSuffix: []string{"x.test"}},
	}
	c, err := Compile(rules, CompileOptions{DNSTag: func(Rule) (string, error) { return "dns", nil }})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.RuleSets; !reflect.DeepEqual(got, []string{"geosite-a", "geosite-b"}) {
		t.Errorf("rule sets not sorted/unique: %v", got)
	}
	if c.RouteRules[0]["domain_suffix"] != nil {
		t.Error("unexpected domain_suffix")
	}
	if c.RouteRules[2]["outbound"] != "direct" {
		t.Errorf("order lost: %v", c.RouteRules)
	}
}

func TestCompileGeo(t *testing.T) {
	cat := testCatalog(t)
	dnsCalls := 0
	c, err := Compile([]Rule{
		{ID: "ru", Target: Direct, Geo: &Geo{Code: "RU", Kinds: []string{"domains", "ips"}}},
		{ID: "fr", Target: "proxy", Geo: &Geo{Code: "fr", Kinds: []string{"domains"}}},
	}, CompileOptions{
		Catalog: cat,
		DNSTag: func(Rule) (string, error) {
			dnsCalls++
			return "direct-dns", nil
		},
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	// The ips kind needs the destination resolved before the rule.
	if len(c.RouteRules) != 3 || c.RouteRules[0]["action"] != "resolve" {
		t.Fatalf("route rules = %v", c.RouteRules)
	}
	ru := c.RouteRules[1]
	if got := ru["rule_set"]; !reflect.DeepEqual(got, []string{"geosite-category-ru", "geoip-ru"}) {
		t.Errorf("ru rule_set = %v", got)
	}
	fr := c.RouteRules[2]
	if got := fr["domain_suffix"]; !reflect.DeepEqual(got, []string{".fr"}) {
		t.Errorf("fr tld suffix = %v", got)
	}
	if _, ok := fr["rule_set"]; ok {
		t.Errorf("fr must not use a rule_set: %v", fr)
	}
	if got := c.RuleSets; !reflect.DeepEqual(got, []string{"geoip-ru", "geosite-category-ru"}) {
		t.Errorf("rule sets = %v", got)
	}
	if len(c.DNSRules) != 2 {
		t.Fatalf("dns rules = %v", c.DNSRules)
	}
	if got := c.DNSRules[0]["rule_set"]; !reflect.DeepEqual(got, []string{"geosite-category-ru"}) {
		t.Errorf("dns rule_set must exclude geoip: %v", got)
	}
	if got := c.DNSRules[0]["rule_suffix"]; got != nil {
		t.Errorf("unexpected key: %v", got)
	}
	// The ips kind resolves the country TLD through the rule's resolver.
	if got := c.DNSRules[0]["domain_suffix"]; !reflect.DeepEqual(got, []string{".ru"}) {
		t.Errorf("dns domain_suffix = %v, want .ru", got)
	}
	if dnsCalls != 2 {
		t.Errorf("DNSTag calls = %d, want 2", dnsCalls)
	}
}

func TestCompileIPRuleSetResolvesCountryTLD(t *testing.T) {
	c, err := Compile([]Rule{
		{ID: "ru", Target: Direct, RuleSet: []string{"geoip-ru"}},
		{ID: "cn", Target: Block, RuleSet: []string{"geosite-category-ads-all"}},
	}, CompileOptions{
		Catalog: testCatalog(t),
		DNSTag:  func(Rule) (string, error) { return "direct-dns", nil },
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if len(c.DNSRules) != 2 {
		t.Fatalf("dns rules = %v", c.DNSRules)
	}
	if got := c.DNSRules[0]; !reflect.DeepEqual(got["domain_suffix"], []string{".ru"}) || got["server"] != "direct-dns" {
		t.Errorf("geoip-ru dns rule = %v", got)
	}
	if len(c.RouteRules) != 3 || c.RouteRules[0]["action"] != "resolve" ||
		!reflect.DeepEqual(c.RouteRules[1]["rule_set"], []string{"geoip-ru"}) || c.RouteRules[1]["domain_suffix"] != nil {
		t.Errorf("route rules = %v", c.RouteRules)
	}
	if got := c.DNSRules[1]; got["domain_suffix"] != nil || !reflect.DeepEqual(got["rule_set"], []string{"geosite-category-ads-all"}) {
		t.Errorf("ads dns rule = %v", got)
	}
	if _, ok := c.RouteRules[1]["domain_suffix"]; ok {
		t.Errorf("the TLD is for DNS only: %v", c.RouteRules[1])
	}
}

func TestCompileGeoNeedsCatalog(t *testing.T) {
	_, err := Compile([]Rule{{ID: "ru", Target: Direct, Geo: &Geo{Code: "ru", Kinds: []string{"ips"}}}}, CompileOptions{})
	if err == nil {
		t.Error("geo rule without catalog must fail")
	}
	_, err = Compile([]Rule{{ID: "zz", Target: Direct, Geo: &Geo{Code: "zz", Kinds: []string{"ips"}}}}, CompileOptions{Catalog: testCatalog(t)})
	if err == nil {
		t.Error("unknown country must fail")
	}
}

func TestCompileDNSError(t *testing.T) {
	boom := errors.New("boom")
	_, err := Compile([]Rule{{ID: "a", Target: Direct, DomainKeyword: []string{"ads"}}},
		CompileOptions{DNSTag: func(Rule) (string, error) { return "", boom }})
	if !errors.Is(err, boom) {
		t.Errorf("Compile err = %v, want boom", err)
	}
}

func TestCompileLocalRuleSets(t *testing.T) {
	c, err := Compile([]Rule{
		{ID: "a", Target: Direct, RuleSet: []string{"local-1", "remote"}},
	}, CompileOptions{
		RuleSetPath: func(id string) string {
			if id == "local-1" {
				return "/rule-sets/local-1.srs"
			}
			return ""
		},
		DNSTag: func(Rule) (string, error) { return "dns", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.RuleSets, []string{"local-1"}) {
		t.Errorf("rule sets = %v", c.RuleSets)
	}
}
