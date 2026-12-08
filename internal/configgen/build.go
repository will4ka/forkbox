package configgen

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"forkbox/internal/core"
	"forkbox/internal/profile"
	"forkbox/internal/subscription"
)

// Options are the render-time settings of one build.
type Options struct {
	Adapter     core.Adapter
	CoreVersion string
	ClashListen string
	ClashSecret string
	RunDir      string
	RuleSetDir  string
	CacheFile   string
}

// BuildResult is the result of rendering a profile. Config is the unredacted
// core config: it stays in the run directory and is never sent over the API.
// The build revision needs subscription bodies, so the caller computes it with
// Revision.
type BuildResult struct {
	Config   []byte
	Warnings []string
	Nodes    []subscription.Node
}

// Build validates the profile, resolves its nodes and renders the core config.
func Build(p *profile.Profile, subNodes map[string][]subscription.Node, o Options) (*BuildResult, error) {
	if o.Adapter == nil {
		return nil, errors.New("configgen: nil adapter")
	}
	if err := profile.Validate(p); err != nil {
		return nil, fmt.Errorf("configgen: invalid profile: %w", err)
	}
	nodes, err := ResolveNodes(p, subNodes)
	if err != nil {
		return nil, err
	}
	cfg, warnings, err := o.Adapter.Render(core.RenderInput{
		Profile:     p,
		Nodes:       nodes,
		RunDir:      o.RunDir,
		RuleSetDir:  o.RuleSetDir,
		ClashListen: o.ClashListen,
		ClashSecret: o.ClashSecret,
		CacheFile:   o.CacheFile,
	})
	if err != nil {
		return nil, fmt.Errorf("configgen: render: %w", err)
	}
	warnings = append(warnings, processWarnings(p)...)
	return &BuildResult{Config: cfg, Warnings: warnings, Nodes: nodes}, nil
}

// processWarnings checks the process matchers of routing rules: a path that
// does not exist on this machine is almost certainly a typo, and in proxy mode
// only the apps that use the local proxy themselves can be matched.
func processWarnings(p *profile.Profile) []string {
	var out []string
	// Process matchers only matter when at least one rule carries one: in
	// proxy mode the scope is narrower than in TUN.
	hasProcess := false
	for _, r := range p.Routing.Rules {
		if !r.Disabled && len(r.Process) > 0 {
			hasProcess = true
			break
		}
	}
	for _, r := range p.Routing.Rules {
		if r.Disabled {
			continue
		}
		for _, e := range r.Process {
			e = strings.TrimSpace(e)
			if e == "" || !strings.Contains(e, "/") || strings.HasSuffix(e, "/") {
				continue
			}
			if _, err := os.Stat(e); err != nil {
				out = append(out, fmt.Sprintf("rule %s: process path %q does not exist on this machine", r.ID, e))
			}
		}
	}
	if hasProcess && p.Engine.Mode != profile.ModeTUN {
		out = append(out, "process matchers reach only the apps that use the local proxy themselves")
	}
	return out
}
