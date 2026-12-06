package daemon

import (
	"context"
	"strings"

	"forklient/internal/api"
	"forklient/internal/profile"
)

// DeleteNode removes a manual node from the active profile: the node entry and
// every group member reference to it. Subscription nodes are not deletable
// here because a subscription brings them back on its next update.
func (d *Daemon) DeleteNode(ctx context.Context, name string) error {
	p, err := d.activeProfile()
	if err != nil {
		return err
	}
	idx := -1
	for i := range p.Nodes {
		if p.Nodes[i].Name == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		if source := d.nodeSource(name); strings.HasPrefix(source, "sub:") {
			return api.Fail(api.CodeConflict, nil, "node %q comes from subscription %s; update or remove the subscription instead", name, strings.TrimPrefix(source, "sub:"))
		}
		return api.Fail(api.CodeNotFound, nil, "manual node %q not found", name)
	}
	member := "manual:" + name
	p.Nodes = append(p.Nodes[:idx], p.Nodes[idx+1:]...)
	for i := range p.Groups {
		kept := p.Groups[i].Members[:0]
		for _, m := range p.Groups[i].Members {
			if m != member {
				kept = append(kept, m)
			}
		}
		p.Groups[i].Members = kept
	}
	if err := profile.Save(d.paths.ProfileFile(p.Name), p); err != nil {
		return api.Fail(api.CodeInternal, err, "save profile")
	}
	// The running core keeps the applied configuration: the caller must apply
	// the profile to drop the node from it there too.
	d.mu.Lock()
	d.saveStateLocked()
	d.mu.Unlock()
	d.publishState()
	return nil
}

// nodeSource reports the source of the last built node with this tag or name,
// empty when the node is not in the applied build.
func (d *Daemon) nodeSource(name string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lastBuild == nil {
		return ""
	}
	for _, n := range d.lastBuild.Nodes {
		if n.Tag == name || n.Name == name {
			return n.Source
		}
	}
	return ""
}
