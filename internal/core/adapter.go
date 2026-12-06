// Package core defines the swappable core contract: adapters that render a
// profile into a core config, the manifest of installable cores and the
// process runner. The daemon never links core code, it only execs it.
package core

import (
	"forklient/internal/profile"
	"forklient/internal/subscription"
)

// Support says how well a core implements a strategy.
type Support int

// Support levels. Unsupported and Approximate produce a warning at render
// time; the UI never promises what the core cannot do.
const (
	Unsupported Support = iota
	Approximate
	Exact
)

// StatsKind names the statistics channel of a core.
type StatsKind string

// Statistics channels.
const (
	StatsNone  StatsKind = ""
	StatsClash StatsKind = "clash"
	StatsGRPC  StatsKind = "grpc"
)

// Caps is what a core can do. It is a filter for configgen and the UI.
type Caps struct {
	TUN        bool
	Mixed      bool
	Strategies map[profile.Strategy]Support
	Stats      StatsKind
	DelayTest  bool
	GeoSRS     bool
}

// Supports reports how the core implements a strategy.
func (c Caps) Supports(s profile.Strategy) Support {
	if c.Strategies == nil {
		return Unsupported
	}
	return c.Strategies[s]
}

// RenderInput is everything a renderer needs besides the profile itself.
type RenderInput struct {
	Profile    *profile.Profile
	Nodes      []subscription.Node
	RunDir     string // /run/forklient/cores/<name>: config.json lives here
	RuleSetDir string // /var/lib/forklient/rule-sets: local SRS files
	// ClashListen is the clash API listen address ("127.0.0.1:2090"). Empty
	// disables the clash API. ClashSecret is mandatory when set.
	ClashListen string
	ClashSecret string
	// CacheFile is the absolute path of the core cache db (selected node,
	// urltest history). Empty disables it.
	CacheFile string
}

// Adapter is the static part of a core: name, capabilities, config rendering.
type Adapter interface {
	// Name is the core identifier used in profiles and the manifest.
	Name() string
	Capabilities() Caps
	// Render produces the core config for the profile and its resolved nodes.
	// Warnings describe degraded strategies and other non-fatal findings.
	Render(in RenderInput) (cfg []byte, warnings []string, err error)
	// Args are the run arguments for the config path (["run", "-c", path]).
	Args(cfgPath string) []string
	// CheckArgs are the validate arguments for the config path.
	CheckArgs(cfgPath string) []string
	// Check runs the core binary in validate mode against the config.
	Check(bin, cfgPath string) error
}

// Registry maps core names to adapters.
type Registry map[string]Adapter

// Get returns the adapter for a core name.
func (r Registry) Get(name string) (Adapter, bool) {
	ad, ok := r[name]
	return ad, ok
}
