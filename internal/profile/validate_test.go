package profile_test

import (
	"strings"
	"testing"

	"forklient/internal/profile"
	"forklient/internal/routing"
)

func TestValidateTable(t *testing.T) {
	type tc struct {
		name    string
		mutate  func(*profile.Profile)
		wantErr string
	}
	cases := []tc{
		{name: "valid default", mutate: nil},
		{
			name:    "bad version",
			mutate:  func(p *profile.Profile) { p.Version = 2 },
			wantErr: "unsupported profile version 2",
		},
		{
			name:    "bad name",
			mutate:  func(p *profile.Profile) { p.Name = "-x" },
			wantErr: "name:",
		},
		{
			name:    "empty core",
			mutate:  func(p *profile.Profile) { p.Core = "" },
			wantErr: "core: must not be empty",
		},
		{
			name:    "bad mode",
			mutate:  func(p *profile.Profile) { p.Engine.Mode = "bogus" },
			wantErr: `unknown mode "bogus"`,
		},
		{
			name:    "bad log level",
			mutate:  func(p *profile.Profile) { p.Engine.LogLevel = "loud" },
			wantErr: `unknown level "loud"`,
		},
		{
			name:    "tun mode without tun inbound",
			mutate:  func(p *profile.Profile) { p.Inbounds.TUN.Enabled = false },
			wantErr: "tun mode requires the tun inbound",
		},
		{
			name: "proxy mode with tun inbound",
			mutate: func(p *profile.Profile) {
				p.Engine.Mode = profile.ModeProxy
			},
			wantErr: "proxy mode must not enable tun",
		},
		{
			name: "proxy mode without port inbound",
			mutate: func(p *profile.Profile) {
				p.Engine.Mode = profile.ModeProxy
				p.Inbounds.TUN.Enabled = false
				p.Inbounds.Mixed.Enabled = false
				p.Inbounds.HTTP.Enabled = false
			},
			wantErr: "requires one of mixed, http, socks",
		},
		{
			name: "valid proxy mode",
			mutate: func(p *profile.Profile) {
				p.Engine.Mode = profile.ModeProxy
				p.Inbounds.TUN.Enabled = false
			},
		},
		{
			name:    "port zero",
			mutate:  func(p *profile.Profile) { p.Inbounds.Mixed.Port = 0 },
			wantErr: "inbounds.mixed.port: 0 out of range",
		},
		{
			name:    "port too large",
			mutate:  func(p *profile.Profile) { p.Inbounds.Mixed.Port = 70000 },
			wantErr: "out of range",
		},
		{
			name: "duplicate ports",
			mutate: func(p *profile.Profile) {
				p.Inbounds.HTTP = profile.PortInbound{Enabled: true, Listen: "127.0.0.1", Port: 2080}
			},
			wantErr: "inbounds.http.port: 2080 already used by inbounds.mixed",
		},
		{
			name: "distinct ports ok",
			mutate: func(p *profile.Profile) {
				p.Inbounds.HTTP = profile.PortInbound{Enabled: true, Listen: "127.0.0.1", Port: 2081}
				p.Inbounds.Socks = profile.PortInbound{Enabled: true, Listen: "127.0.0.1", Port: 2082}
			},
		},
		{
			name:    "bad tun address",
			mutate:  func(p *profile.Profile) { p.Inbounds.TUN.Address = []string{"172.19.0.1"} },
			wantErr: "inbounds.tun.address[0]",
		},
		{
			name:    "empty dns tag",
			mutate:  func(p *profile.Profile) { p.DNS.Servers[0].Tag = "" },
			wantErr: "dns.servers[0].tag: must not be empty",
		},
		{
			name:    "duplicate dns tag",
			mutate:  func(p *profile.Profile) { p.DNS.Servers[1].Tag = "proxy-dns" },
			wantErr: "dns.servers[1].tag: duplicate tag",
		},
		{
			name:    "bad dns type",
			mutate:  func(p *profile.Profile) { p.DNS.Servers[0].Type = "smoke" },
			wantErr: `unknown type "smoke"`,
		},
		{
			name:    "empty dns server",
			mutate:  func(p *profile.Profile) { p.DNS.Servers[0].Server = "" },
			wantErr: "dns.servers[0].server: must not be empty",
		},
		{
			name: "local dns without server",
			mutate: func(p *profile.Profile) {
				p.DNS.Servers = append(p.DNS.Servers, profile.DNSServer{Type: "local", Tag: "local"})
			},
		},
		{
			name:    "unknown dns detour",
			mutate:  func(p *profile.Profile) { p.DNS.Servers[0].Detour = "ghost" },
			wantErr: `dns.servers[0].detour: unknown outbound "ghost"`,
		},
		{
			name:    "direct dns detour ok",
			mutate:  func(p *profile.Profile) { p.DNS.Servers[0].Detour = "direct" },
			wantErr: "",
		},
		{
			name:    "unknown domain resolver",
			mutate:  func(p *profile.Profile) { p.DNS.Servers[0].DomainResolver = "ghost" },
			wantErr: `dns.servers[0].domain_resolver: unknown dns server "ghost"`,
		},
		{
			name: "dns rule unknown server",
			mutate: func(p *profile.Profile) {
				p.DNS.Rules = append(p.DNS.Rules, profile.DNSRule{Server: "ghost", DomainSuffix: []string{"x"}})
			},
			wantErr: `dns.rules[0].server: unknown dns server "ghost"`,
		},
		{
			name: "dns rule ok",
			mutate: func(p *profile.Profile) {
				p.DNS.Rules = append(p.DNS.Rules, profile.DNSRule{Server: "direct-dns", DomainSuffix: []string{"x"}})
			},
		},
		{
			name:    "empty group tag",
			mutate:  func(p *profile.Profile) { p.Groups[0].Tag = "" },
			wantErr: "groups[0].tag: must not be empty",
		},
		{
			name: "duplicate group tag",
			mutate: func(p *profile.Profile) {
				p.Groups = append(p.Groups, profile.Group{Tag: "proxy", Strategy: profile.Fastest})
			},
			wantErr: `groups[1].tag: duplicate tag "proxy"`,
		},
		{
			name:    "reserved group tag",
			mutate:  func(p *profile.Profile) { p.Groups[0].Tag = "direct" },
			wantErr: `"direct" is reserved`,
		},
		{
			name:    "group tag collides with dns tag",
			mutate:  func(p *profile.Profile) { p.Groups[0].Tag = "proxy-dns" },
			wantErr: "collides with a dns server tag",
		},
		{
			name:    "bad strategy",
			mutate:  func(p *profile.Profile) { p.Groups[0].Strategy = "chaos" },
			wantErr: `groups[0].strategy: unknown strategy "chaos"`,
		},
		{
			name: "member unknown subscription",
			mutate: func(p *profile.Profile) {
				p.Groups[0].Members = []string{"sub:nope"}
			},
			wantErr: `groups[0].members[0]: unknown subscription "nope"`,
		},
		{
			name: "member unknown node",
			mutate: func(p *profile.Profile) {
				p.Groups[0].Members = []string{"manual:nope"}
			},
			wantErr: `groups[0].members[0]: unknown node "nope"`,
		},
		{
			name: "member unknown group",
			mutate: func(p *profile.Profile) {
				p.Groups[0].Members = []string{"nope"}
			},
			wantErr: `groups[0].members[0]: unknown group "nope"`,
		},
		{
			name: "self reference",
			mutate: func(p *profile.Profile) {
				p.Groups[0].Members = []string{"proxy"}
			},
			wantErr: `group "proxy" references itself`,
		},
		{
			name: "member cycle",
			mutate: func(p *profile.Profile) {
				p.Groups[0].Members = []string{"inner"}
				p.Groups = append(p.Groups, profile.Group{Tag: "inner", Strategy: profile.Fastest, Members: []string{"proxy"}})
			},
			wantErr: "cycle through group",
		},
		{
			name: "nested group without cycle ok",
			mutate: func(p *profile.Profile) {
				p.Groups[0].Members = []string{"inner"}
				p.Groups = append(p.Groups, profile.Group{Tag: "inner", Strategy: profile.Fastest, Members: []string{}})
			},
		},
		{
			name: "subscription ok",
			mutate: func(p *profile.Profile) {
				p.Subscriptions = []profile.Subscription{{
					ID: "work", URL: "https://example.com/sub?x=1", Fold: "group",
				}}
				p.Groups[0].Members = []string{"sub:work"}
			},
		},
		{
			name: "empty subscription id",
			mutate: func(p *profile.Profile) {
				p.Subscriptions = []profile.Subscription{{URL: "https://example.com/sub"}}
			},
			wantErr: "subscriptions[0].id: must not be empty",
		},
		{
			name: "invalid subscription id",
			mutate: func(p *profile.Profile) {
				p.Subscriptions = []profile.Subscription{{ID: "bad id", URL: "https://example.com/sub"}}
			},
			wantErr: "subscriptions[0].id:",
		},
		{
			name: "duplicate subscription id",
			mutate: func(p *profile.Profile) {
				p.Subscriptions = []profile.Subscription{
					{ID: "work", URL: "https://example.com/a"},
					{ID: "work", URL: "https://example.com/b"},
				}
			},
			wantErr: `subscriptions[1].id: duplicate id "work"`,
		},
		{
			name: "bad fold",
			mutate: func(p *profile.Profile) {
				p.Subscriptions = []profile.Subscription{{ID: "work", URL: "https://example.com/a", Fold: "yes"}}
			},
			wantErr: "subscriptions[0].fold",
		},
		{
			name: "subscription url scheme",
			mutate: func(p *profile.Profile) {
				p.Subscriptions = []profile.Subscription{{ID: "work", URL: "ftp://example.com/a"}}
			},
			wantErr: "scheme must be http or https",
		},
		{
			name: "subscription url without host",
			mutate: func(p *profile.Profile) {
				p.Subscriptions = []profile.Subscription{{ID: "work", URL: "https:///a"}}
			},
			wantErr: "host must not be empty",
		},
		{
			name: "bad filter regex",
			mutate: func(p *profile.Profile) {
				p.Subscriptions = []profile.Subscription{{
					ID: "work", URL: "https://example.com/a",
					Filter: profile.Filter{Exclude: []string{"("}},
				}}
			},
			wantErr: "subscriptions[0].filter.exclude[0]",
		},
		{
			name: "fold group collides with group tag",
			mutate: func(p *profile.Profile) {
				p.Subscriptions = []profile.Subscription{{ID: "proxy", URL: "https://example.com/a", Fold: "group"}}
			},
			wantErr: "collides with a group tag",
		},
		{
			name: "empty node name",
			mutate: func(p *profile.Profile) {
				p.Nodes = []profile.ManualNode{{URI: "vless://x@127.0.0.1:443"}}
			},
			wantErr: "nodes[0].name: must not be empty",
		},
		{
			name: "duplicate node name",
			mutate: func(p *profile.Profile) {
				p.Nodes = []profile.ManualNode{
					{Name: "home", URI: "vless://x@127.0.0.1:443"},
					{Name: "home", URI: "vless://y@127.0.0.1:443"},
				}
			},
			wantErr: `nodes[1].name: duplicate name "home"`,
		},
		{
			name:    "unknown final target",
			mutate:  func(p *profile.Profile) { p.Routing.Final = routing.Target("ghost") },
			wantErr: `routing.final: unknown target "ghost"`,
		},
		{
			name: "final direct ok",
			mutate: func(p *profile.Profile) {
				p.Routing.Final = routing.Direct
			},
		},
		{
			name: "rule without id",
			mutate: func(p *profile.Profile) {
				p.Routing.Rules = []routing.Rule{{Target: "proxy"}}
			},
			wantErr: "routing.rules[0].id: must not be empty",
		},
		{
			name: "duplicate rule ids",
			mutate: func(p *profile.Profile) {
				p.Routing.Rules = []routing.Rule{
					{ID: "r1", Target: "proxy"},
					{ID: "r1", Target: "direct"},
				}
			},
			wantErr: `routing.rules[1].id: duplicate id "r1"`,
		},
		{
			name: "rule unknown target",
			mutate: func(p *profile.Profile) {
				p.Routing.Rules = []routing.Rule{{ID: "r1", Target: "ghost"}}
			},
			wantErr: `routing.rules[0].target: unknown target "ghost"`,
		},
		{
			name: "geo without code",
			mutate: func(p *profile.Profile) {
				p.Routing.Rules = []routing.Rule{{ID: "r1", Target: "direct", Geo: &routing.Geo{Kinds: []string{"ips"}}}}
			},
			wantErr: "geo.code: must not be empty",
		},
		{
			name: "geo without kinds",
			mutate: func(p *profile.Profile) {
				p.Routing.Rules = []routing.Rule{{ID: "r1", Target: "direct", Geo: &routing.Geo{Code: "ru"}}}
			},
			wantErr: "geo.kinds: must not be empty",
		},
		{
			name: "geo with unknown kind",
			mutate: func(p *profile.Profile) {
				p.Routing.Rules = []routing.Rule{{ID: "r1", Target: "direct", Geo: &routing.Geo{Code: "ru", Kinds: []string{"ports"}}}}
			},
			wantErr: `geo.kinds[0]: unknown kind "ports"`,
		},
		{
			name: "geo ok",
			mutate: func(p *profile.Profile) {
				p.Routing.Rules = []routing.Rule{{ID: "r1", Target: "direct", Geo: &routing.Geo{Code: "ru", Kinds: []string{"domains", "ips"}}}}
			},
		},
		{
			name: "bad domain regex",
			mutate: func(p *profile.Profile) {
				p.Routing.Rules = []routing.Rule{{ID: "r1", Target: "proxy", DomainRegex: []string{"("}}}
			},
			wantErr: "domain_regex[0]",
		},
		{
			name: "bad ip cidr",
			mutate: func(p *profile.Profile) {
				p.Routing.Rules = []routing.Rule{{ID: "r1", Target: "proxy", IPCIDR: []string{"10.0.0.0"}}}
			},
			wantErr: "ip_cidr[0]",
		},
		{
			name: "rule set reference with slash",
			mutate: func(p *profile.Profile) {
				p.Routing.Rules = []routing.Rule{{ID: "r1", Target: "proxy", RuleSet: []string{"../x"}}}
			},
			wantErr: "must not contain",
		},
		{
			name: "rule set ok",
			mutate: func(p *profile.Profile) {
				p.RuleSets = []profile.RuleSetRef{{ID: "custom", URL: "https://example.com/x.srs"}}
				p.Routing.Rules = []routing.Rule{{ID: "r1", Target: "proxy", RuleSet: []string{"custom"}}}
			},
		},
		{
			name: "empty rule set id",
			mutate: func(p *profile.Profile) {
				p.RuleSets = []profile.RuleSetRef{{URL: "https://example.com/x.srs"}}
			},
			wantErr: "rule_sets[0].id: must not be empty",
		},
		{
			name: "rule set id with slash",
			mutate: func(p *profile.Profile) {
				p.RuleSets = []profile.RuleSetRef{{ID: "a/b", URL: "https://example.com/x.srs"}}
			},
			wantErr: `rule_sets[0].id: must not contain "/"`,
		},
		{
			name: "duplicate rule set id",
			mutate: func(p *profile.Profile) {
				p.RuleSets = []profile.RuleSetRef{
					{ID: "custom", URL: "https://example.com/a.srs"},
					{ID: "custom", URL: "https://example.com/b.srs"},
				}
			},
			wantErr: `rule_sets[1].id: duplicate id "custom"`,
		},
		{
			name: "bad rule set url",
			mutate: func(p *profile.Profile) {
				p.RuleSets = []profile.RuleSetRef{{ID: "custom", URL: "file:///x.srs"}}
			},
			wantErr: "scheme must be http or https",
		},
		{
			name: "multiple errors joined",
			mutate: func(p *profile.Profile) {
				p.Core = ""
				p.Groups[0].Strategy = "chaos"
			},
			wantErr: "core: must not be empty",
		},
	}
	if len(cases) < 25 {
		t.Fatalf("need at least 25 cases, have %d", len(cases))
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := profile.Default("t")
			if c.mutate != nil {
				c.mutate(p)
			}
			err := profile.Validate(p)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", c.wantErr)
			}
			if !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("error %q does not contain %q", err, c.wantErr)
			}
		})
	}
}

func TestValidateJoinsErrors(t *testing.T) {
	p := profile.Default("t")
	p.Core = ""
	p.Groups[0].Strategy = "chaos"
	err := profile.Validate(p)
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "core: must not be empty") || !strings.Contains(msg, "strategy") {
		t.Fatalf("errors must be joined: %v", err)
	}
}

func TestValidateName(t *testing.T) {
	cases := []struct {
		name  string
		valid bool
	}{
		{"work", true},
		{"a", true},
		{"Work_2-x", true},
		{"0abc", true},
		{"", false},
		{"-a", false},
		{"_a", false},
		{"a b", false},
		{"a/b", false},
		{"a.b", false},
		{strings.Repeat("a", 64), true},
		{strings.Repeat("a", 65), false},
	}
	for _, c := range cases {
		err := profile.ValidateName(c.name)
		if c.valid && err != nil {
			t.Fatalf("%q must be valid: %v", c.name, err)
		}
		if !c.valid && err == nil {
			t.Fatalf("%q must be invalid", c.name)
		}
	}
}
