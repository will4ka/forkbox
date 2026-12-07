package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"forkbox/internal/api"
	"forkbox/internal/configgen"
	"forkbox/internal/core"
	"forkbox/internal/profile"
	"forkbox/internal/subscription"
)

// assembled is one render input plus the data the revision needs.
type assembled struct {
	build    *configgen.BuildResult
	bodies   map[string][]byte
	revision string
	missing  []string
	input    core.RenderInput
}

// assemble resolves subscription bodies and renders the profile. When fetch is
// true, missing or stale bodies are downloaded first.
func (d *Daemon) assemble(ctx context.Context, p *profile.Profile, fetch bool) (*assembled, error) {
	ad, ok := d.adapterFor(p.Core)
	if !ok {
		return nil, api.Fail(api.CodeUnsupported, nil, "unsupported core %s has no adapter yet", p.Core)
	}
	bodies := map[string][]byte{}
	subNodes := map[string][]subscription.Node{}
	for i := range p.Subscriptions {
		s := &p.Subscriptions[i]
		// A switched-off subscription is not read, not fetched and not part
		// of the revision: toggling it changes the applied configuration.
		if s.Disabled {
			continue
		}
		body, err := os.ReadFile(d.bodyPath(s.ID))
		if err != nil && fetch {
			if res, ferr := d.fetchSubscription(ctx, p, s); ferr == nil {
				body = res.Body
			}
		}
		if len(body) == 0 {
			subNodes[s.ID] = nil
			continue
		}
		bodies[s.ID] = body
		nodes, _, perr := subscription.ParseBody(body)
		if perr != nil {
			d.AddLog(api.SourceDaemon, "subscription %s: %v", s.ID, perr)
			subNodes[s.ID] = nil
			continue
		}
		subNodes[s.ID] = nodes
	}
	version := d.coreVersion(p.Core)
	build, err := configgen.Build(p, subNodes, configgen.Options{
		Adapter:     ad,
		CoreVersion: version,
		ClashListen: d.opts.ClashListen,
		ClashSecret: d.secret(),
		RunDir:      d.paths.CoreRunDir(p.Core),
		RuleSetDir:  d.paths.RuleSetsDir(),
		CacheFile:   d.cacheFile(),
	})
	if err != nil {
		return nil, api.Fail(api.CodeInvalid, err, "%v", err)
	}
	rev, err := configgen.Revision(p, bodies, p.Core, version)
	if err != nil {
		return nil, api.Fail(api.CodeInvalid, err, "%v", err)
	}
	return &assembled{
		build:    build,
		bodies:   bodies,
		revision: rev,
		missing:  d.missingRuleSets(build.Config),
		input: core.RenderInput{
			Profile:     p,
			Nodes:       build.Nodes,
			RunDir:      d.paths.CoreRunDir(p.Core),
			RuleSetDir:  d.paths.RuleSetsDir(),
			ClashListen: d.opts.ClashListen,
			ClashSecret: d.secret(),
			CacheFile:   d.cacheFile(),
		},
	}, nil
}

// missingRuleSets lists the rule-set tags referenced by a rendered config that
// are not installed locally.
func (d *Daemon) missingRuleSets(cfg []byte) []string {
	var doc struct {
		Route struct {
			RuleSet []struct {
				Tag string `json:"tag"`
			} `json:"rule_set"`
		} `json:"route"`
	}
	if err := json.Unmarshal(cfg, &doc); err != nil {
		return nil
	}
	var missing []string
	seen := map[string]bool{}
	for _, rs := range doc.Route.RuleSet {
		if rs.Tag == "" || seen[rs.Tag] {
			continue
		}
		seen[rs.Tag] = true
		if ok, err := d.geoDL.Exists(rs.Tag); err != nil || !ok {
			missing = append(missing, rs.Tag)
		}
	}
	return missing
}

func (d *Daemon) secret() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.st.ClashSecret
}

func (d *Daemon) cacheFile() string {
	return filepath.Join(d.paths.CacheDir(), "cache.db")
}
