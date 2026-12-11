// Package profile holds the stable user-facing profile schema: defaults,
// loading, validation, canonical form for revisions and atomic saves.
package profile

import (
	"time"

	"forkbox/internal/routing"
)

// SchemaVersion is the profile format version understood by this build.
const SchemaVersion = 1

// Mode selects how traffic enters the core.
type Mode string

// Engine modes: tun captures all traffic, proxy exposes local ports only.
const (
	ModeTUN   Mode = "tun"
	ModeProxy Mode = "proxy"
)

// Strategy is a user-facing balancing policy. Each core maps it to its own
// fields; unsupported mappings produce warnings, never silent substitution.
type Strategy string

// Supported strategies.
const (
	Fastest    Strategy = "fastest"
	RoundRobin Strategy = "round-robin"
	Sticky     Strategy = "sticky"
	Failover   Strategy = "failover"
)

// Duration is a time.Duration that serializes as a Go string ("3m", "24h")
// in YAML and JSON; a bare number means seconds.
type Duration time.Duration

// Engine selects the traffic capture mode and core log level.
type Engine struct {
	Mode     Mode   `yaml:"mode" json:"mode"`
	LogLevel string `yaml:"log_level" json:"log_level"`
}

// TUNInbound is the TUN capture configuration.
type TUNInbound struct {
	Enabled       bool     `yaml:"enabled" json:"enabled"`
	Address       []string `yaml:"address" json:"address"`
	MTU           int      `yaml:"mtu" json:"mtu"`
	Stack         string   `yaml:"stack" json:"stack"`
	AutoRoute     bool     `yaml:"auto_route" json:"auto_route"`
	StrictRoute   bool     `yaml:"strict_route" json:"strict_route"`
	InterfaceName string   `yaml:"interface_name" json:"interface_name"`
}

// PortInbound is a local listener (mixed/http/socks). Listen empty means
// 127.0.0.1.
type PortInbound struct {
	Enabled bool   `yaml:"enabled" json:"enabled"`
	Listen  string `yaml:"listen" json:"listen"`
	Port    int    `yaml:"port" json:"port"`
}

// Inbounds lists the entry points the core exposes.
type Inbounds struct {
	TUN   TUNInbound  `yaml:"tun" json:"tun"`
	Mixed PortInbound `yaml:"mixed" json:"mixed"`
	HTTP  PortInbound `yaml:"http" json:"http"`
	Socks PortInbound `yaml:"socks" json:"socks"`
}

// DNSServer is a sing-box DNS server: type (udp, tcp, https, tls, quic, ...),
// address and an optional detour through an outbound tag.
type DNSServer struct {
	Type           string            `yaml:"type" json:"type"`
	Tag            string            `yaml:"tag" json:"tag"`
	Server         string            `yaml:"server" json:"server"`
	ServerPort     int               `yaml:"server_port" json:"server_port"`
	Detour         string            `yaml:"detour" json:"detour"`
	DomainResolver string            `yaml:"domain_resolver" json:"domain_resolver"`
	Strategy       string            `yaml:"strategy" json:"strategy"`
	Path           string            `yaml:"path" json:"path"`
	Headers        map[string]string `yaml:"headers" json:"headers"`
}

// DNSRule sends matched domains to a named DNS server.
type DNSRule struct {
	DomainSuffix  []string `yaml:"domain_suffix,omitempty" json:"domain_suffix,omitempty"`
	DomainKeyword []string `yaml:"domain_keyword,omitempty" json:"domain_keyword,omitempty"`
	RuleSet       []string `yaml:"rule_set,omitempty" json:"rule_set,omitempty"`
	Server        string   `yaml:"server" json:"server"`
}

// DNS is the resolver set of the profile.
type DNS struct {
	Strategy string      `yaml:"strategy" json:"strategy"`
	Servers  []DNSServer `yaml:"servers" json:"servers"`
	Rules    []DNSRule   `yaml:"rules" json:"rules"`
}

// TestOptions are the latency probe settings of a group.
type TestOptions struct {
	URL      string   `yaml:"url" json:"url"`
	Interval Duration `yaml:"interval" json:"interval"`
	// Tolerance holds the picked node until another one is this many ms
	// faster; 0 holds until the node fails (core renders it as
	// tolerance:false). Always present in the canonical profile.
	Tolerance int `yaml:"tolerance" json:"tolerance"`
}

// BalancerOptions tune the round-robin/sticky balancer (core-specific fields
// are gated by capabilities at render time).
type BalancerOptions struct {
	Pool          int      `yaml:"pool" json:"pool"`
	PoolTolerance int      `yaml:"pool_tolerance" json:"pool_tolerance"`
	StickyHash    []string `yaml:"sticky_hash" json:"sticky_hash"`
}

// Group is one outbound group with a balancing strategy. Members reference
// node sources: "sub:<id>" or "manual:<name>". How a subscription expands is
// defined by its Fold setting.
type Group struct {
	Tag      string          `yaml:"tag" json:"tag"`
	Strategy Strategy        `yaml:"strategy" json:"strategy"`
	Test     TestOptions     `yaml:"test" json:"test"`
	Balancer BalancerOptions `yaml:"balancer" json:"balancer"`
	Members  []string        `yaml:"members" json:"members"`
}

// Balancing is the single implicit group over every node of the profile:
// the strategy picks the outbound, Test tunes its health probing.
type Balancing struct {
	Strategy Strategy        `yaml:"strategy" json:"strategy"`
	Test     TestOptions     `yaml:"test" json:"test"`
	Balancer BalancerOptions `yaml:"balancer" json:"balancer"`
}

// Routing is the ordered rule list plus the default target.
type Routing struct {
	Final routing.Target `yaml:"final" json:"final"`
	Rules []routing.Rule `yaml:"rules" json:"rules"`
}

// Filter keeps or drops nodes by regular expression on the node name.
type Filter struct {
	Include []string `yaml:"include" json:"include"`
	Exclude []string `yaml:"exclude" json:"exclude"`
}

// Subscription is a remote node source.
type Subscription struct {
	ID      string   `yaml:"id" json:"id"`
	URL     string   `yaml:"url" json:"url"`
	Refresh Duration `yaml:"refresh" json:"refresh"`
	// HWID is the X-Hwid header value: "auto" generates a random stable id
	// per installation, a literal value is sent as is, empty disables it.
	HWID string `yaml:"hwid" json:"hwid"`
	// Fold is "group" to expose the whole subscription as one umbrella group
	// (tag = ID) instead of spreading its nodes, empty to spread nodes.
	Fold   string `yaml:"fold" json:"fold"`
	Filter Filter `yaml:"filter" json:"filter"`
	// Disabled keeps the subscription in the profile but out of everything
	// else: no fetch, no nodes, as if it were absent.
	Disabled bool `yaml:"disabled,omitempty" json:"disabled,omitempty"`
}

// RuleSetRef is a custom rule-set with its own download URL. Geo catalog ids
// need no entry here.
type RuleSetRef struct {
	ID  string `yaml:"id" json:"id"`
	URL string `yaml:"url" json:"url"`
}

// ManualNode is a share link typed into the profile; referenced as
// "manual:<name>" from group members.
type ManualNode struct {
	Name string `yaml:"name" json:"name"`
	URI  string `yaml:"uri" json:"uri"`
	// Disabled keeps the node and its group references in the profile but
	// out of the rendered configuration.
	Disabled bool `yaml:"disabled,omitempty" json:"disabled,omitempty"`
}

// Profile is the whole user configuration of one VPN setup. Name equals the
// file stem under the profiles directory.
type Profile struct {
	Version       int            `yaml:"version" json:"version"`
	Name          string         `yaml:"name" json:"name"`
	Description   string         `yaml:"description" json:"description"`
	Core          string         `yaml:"core" json:"core"`
	Engine        Engine         `yaml:"engine" json:"engine"`
	Inbounds      Inbounds       `yaml:"inbounds" json:"inbounds"`
	DNS           DNS            `yaml:"dns" json:"dns"`
	// Balancing is the single implicit group over every node; the legacy
	// per-node groups field is gone. An old profile that still carries
	// groups: is migrated on load (see MigrateLegacyGroups).
	Balancing Balancing      `yaml:"balancing" json:"balancing"`
	Routing   Routing        `yaml:"routing" json:"routing"`
	Subscriptions []Subscription `yaml:"subscriptions" json:"subscriptions"`
	Nodes         []ManualNode   `yaml:"nodes" json:"nodes"`
	RuleSets      []RuleSetRef   `yaml:"rule_sets,omitempty" json:"rule_sets,omitempty"`
}
