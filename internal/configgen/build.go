package configgen

import (
	"errors"
	"fmt"

	"forklient/internal/core"
	"forklient/internal/profile"
	"forklient/internal/subscription"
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
	return &BuildResult{Config: cfg, Warnings: warnings, Nodes: nodes}, nil
}
