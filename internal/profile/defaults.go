package profile

import (
	"strings"
	"time"

	"forkbox/internal/routing"
)

const (
	defaultTestURL   = "https://www.gstatic.com/generate_204"
	defaultTunAddr4  = "172.19.0.1/30"
	defaultTunAddr6  = "fdfe:dcba:9876::1/126"
	defaultMTU       = 9000
	defaultTunStack  = "mixed"
	defaultListen    = "127.0.0.1"
	defaultDNSStrat  = "prefer_ipv4"
	defaultPoolSize  = 3
	defaultTestEvery = 3 * time.Minute
)

// Default returns a fully populated profile: TUN capture, one "proxy" group
// and proxy/direct DNS servers.
func Default(name string) *Profile {
	return &Profile{
		Version: SchemaVersion,
		Name:    name,
		Core:    "sing-box-lx",
		Engine:  Engine{Mode: ModeTUN, LogLevel: "info"},
		Inbounds: Inbounds{
			TUN: TUNInbound{
				Enabled:     true,
				Address:     []string{defaultTunAddr4, defaultTunAddr6},
				MTU:         defaultMTU,
				Stack:       defaultTunStack,
				AutoRoute:   true,
				StrictRoute: true,
			},
			Mixed: PortInbound{Enabled: true, Listen: defaultListen, Port: 2080},
			HTTP:  PortInbound{Enabled: true, Listen: defaultListen, Port: 4277},
			Socks: PortInbound{Listen: defaultListen},
		},
		DNS: DNS{
			Strategy: defaultDNSStrat,
			Servers: []DNSServer{
				{
					Type: "https", Tag: "proxy-dns", Server: "1.1.1.1", ServerPort: 443,
					Detour: "proxy", DomainResolver: "direct-dns",
				},
				{Type: "udp", Tag: "direct-dns", Server: "8.8.8.8", ServerPort: 53},
			},
			Rules: []DNSRule{},
		},
		Groups: []Group{{
			Tag:      "proxy",
			Strategy: Fastest,
			Test: TestOptions{
				URL:       defaultTestURL,
				Interval:  Duration(defaultTestEvery),
				Tolerance: 50,
			},
			Balancer: BalancerOptions{Pool: defaultPoolSize, StickyHash: []string{}},
			Members:  []string{},
		}},
		Routing:       Routing{Final: routing.Target("proxy"), Rules: []routing.Rule{}},
		Subscriptions: []Subscription{},
		Nodes:         []ManualNode{},
		RuleSets:      []RuleSetRef{},
	}
}

// AttachSource adds a node source ("sub:<id>" or "manual:<name>") to the
// first group that has no members yet, so a freshly created profile becomes
// usable the moment its first subscription or manual node arrives. A profile
// whose groups all have members is left alone: the user owns that layout.
// It reports whether the profile changed.
// BalancerSuffix closes the tag of a group's balancing outbound: group
// "proxy" balances through "proxy-auto". Selecting that tag hands the choice
// back to the group strategy.
const BalancerSuffix = "-auto"

// BalancerTag is the tag of the balancing outbound of a group.
func BalancerTag(group string) string { return group + BalancerSuffix }

// MemberDisabled reports whether a group member reference ("sub:<id>" or
// "manual:<name>") points at an entry switched off in the profile.
func MemberDisabled(p *Profile, member string) bool {
	if id, ok := strings.CutPrefix(member, "sub:"); ok {
		for i := range p.Subscriptions {
			if p.Subscriptions[i].ID == id {
				return p.Subscriptions[i].Disabled
			}
		}
	}
	if name, ok := strings.CutPrefix(member, "manual:"); ok {
		for i := range p.Nodes {
			if p.Nodes[i].Name == name {
				return p.Nodes[i].Disabled
			}
		}
	}
	return false
}

func AttachSource(p *Profile, member string) bool {
	// A group takes the source when it is empty; a manual node also joins
	// the first group when no group lists it, so it can be picked by hand.
	for i := range p.Groups {
		if len(p.Groups[i].Members) == 0 {
			p.Groups[i].Members = []string{member}
			return true
		}
	}
	if strings.HasPrefix(member, "manual:") {
		for i := range p.Groups {
			if len(p.Groups[i].Members) > 0 {
				p.Groups[i].Members = append(p.Groups[i].Members, member)
				return true
			}
		}
	}
	return false
}

// Normalize fills defaults for empty fields and turns nil slices into empty
// ones. Name is never changed.
func Normalize(p *Profile) {
	if p.Version == 0 {
		p.Version = SchemaVersion
	}
	if p.Engine.Mode == "" {
		p.Engine.Mode = ModeTUN
	}
	if p.Engine.LogLevel == "" {
		p.Engine.LogLevel = "info"
	}
	tun := &p.Inbounds.TUN
	if len(tun.Address) == 0 {
		tun.Address = []string{defaultTunAddr4, defaultTunAddr6}
	}
	if tun.MTU == 0 {
		tun.MTU = defaultMTU
	}
	if tun.Stack == "" {
		tun.Stack = defaultTunStack
	}
	for _, in := range []*PortInbound{&p.Inbounds.Mixed, &p.Inbounds.HTTP, &p.Inbounds.Socks} {
		if in.Listen == "" {
			in.Listen = defaultListen
		}
	}
	if p.DNS.Strategy == "" {
		p.DNS.Strategy = defaultDNSStrat
	}
	for i := range p.DNS.Servers {
		if p.DNS.Servers[i].Headers == nil {
			p.DNS.Servers[i].Headers = map[string]string{}
		}
	}
	if p.DNS.Servers == nil {
		p.DNS.Servers = []DNSServer{}
	}
	if p.DNS.Rules == nil {
		p.DNS.Rules = []DNSRule{}
	}
	for i := range p.Groups {
		g := &p.Groups[i]
		if g.Strategy == "" {
			g.Strategy = Fastest
		}
		if g.Test.URL == "" {
			g.Test.URL = defaultTestURL
		}
		if g.Test.Interval == 0 {
			g.Test.Interval = Duration(defaultTestEvery)
		}
		if g.Balancer.Pool <= 0 {
			g.Balancer.Pool = defaultPoolSize
		}
		if g.Balancer.StickyHash == nil {
			g.Balancer.StickyHash = []string{}
		}
		if g.Members == nil {
			g.Members = []string{}
		}
	}
	if p.Routing.Rules == nil {
		p.Routing.Rules = []routing.Rule{}
	}
	if p.Subscriptions == nil {
		p.Subscriptions = []Subscription{}
	}
	for i := range p.Subscriptions {
		f := &p.Subscriptions[i].Filter
		if f.Include == nil {
			f.Include = []string{}
		}
		if f.Exclude == nil {
			f.Exclude = []string{}
		}
	}
	if p.Nodes == nil {
		p.Nodes = []ManualNode{}
	}
	if p.RuleSets == nil {
		p.RuleSets = []RuleSetRef{}
	}
}
