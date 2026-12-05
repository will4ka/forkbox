package routing

import (
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	known := func(id string) bool { return id == "geosite-known" }
	opts := ValidateOptions{GroupTags: []string{"proxy"}, KnownRuleSets: known}
	base := func() Rule { return Rule{ID: "r-1", Target: Direct, DomainSuffix: []string{"example.com"}} }
	cases := []struct {
		name  string
		rules []Rule
		want  string
	}{
		{"ok", []Rule{base()}, ""},
		{"empty id", []Rule{{Target: Direct, IPIsPrivate: true}}, "empty id"},
		{"duplicate id", []Rule{base(), base()}, "duplicate id"},
		{"no matchers", []Rule{{ID: "r-1", Target: Direct}}, "no matchers"},
		{"bad target", []Rule{{ID: "r-1", Target: "nope", IPIsPrivate: true}}, "unknown target"},
		{"empty target", []Rule{{ID: "r-1", IPIsPrivate: true}}, "target is empty"},
		{"group target", []Rule{{ID: "r-1", Target: "proxy", IPIsPrivate: true}}, ""},
		{"block target", []Rule{{ID: "r-1", Target: Block, IPIsPrivate: true}}, ""},
		{"bad cidr", []Rule{{ID: "r-1", Target: Direct, IPCIDR: []string{"10.0.0.0/33"}}}, "ip_cidr"},
		{"bad regex", []Rule{{ID: "r-1", Target: Direct, DomainRegex: []string{"("}}}, "domain_regex"},
		{"unknown rule set", []Rule{{ID: "r-1", Target: Direct, RuleSet: []string{"geosite-nope"}}}, "unknown rule_set"},
		{"known rule set", []Rule{{ID: "r-1", Target: Direct, RuleSet: []string{"geosite-known"}}}, ""},
		{"bad geo kind", []Rule{{ID: "r-1", Target: Direct, Geo: &Geo{Code: "ru", Kinds: []string{"asn"}}}}, "unknown geo kind"},
		{"empty geo code", []Rule{{ID: "r-1", Target: Direct, Geo: &Geo{Kinds: []string{"ips"}}}}, "geo code is empty"},
		{"empty geo kinds", []Rule{{ID: "r-1", Target: Direct, Geo: &Geo{Code: "ru"}}}, "geo kinds are empty"},
		{"protocol free", []Rule{{ID: "r-1", Target: Block, Protocol: []string{"quic"}}}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.rules, opts)
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("unexpected error: %v", err)
			case tc.want != "" && err == nil:
				t.Errorf("expected error containing %q", tc.want)
			case tc.want != "" && err != nil:
				if !strings.Contains(err.Error(), tc.want) {
					t.Errorf("error %q does not contain %q", err, tc.want)
				}
			}
		})
	}
}
