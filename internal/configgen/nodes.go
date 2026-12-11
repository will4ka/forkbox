package configgen

import (
	"fmt"

	"forkbox/internal/profile"
	"forkbox/internal/subscription"
)

// ResolveNodes materializes the profile nodes: subscription nodes filtered and
// tagged with their source, then manual nodes parsed from share links. Tags are
// unique across the profile and never collide with reserved tags.
func ResolveNodes(p *profile.Profile, subNodes map[string][]subscription.Node) ([]subscription.Node, error) {
	nodes := make([]subscription.Node, 0, len(p.Nodes))
	for _, s := range p.Subscriptions {
		if s.Disabled {
			continue
		}
		raw, ok := subNodes[s.ID]
		if !ok {
			// No cached body for this subscription: an old cache, skip it.
			continue
		}
		kept, err := subscription.ApplyFilter(raw, s.Filter.Include, s.Filter.Exclude)
		if err != nil {
			return nil, fmt.Errorf("configgen: subscription %q: %w", s.ID, err)
		}
		if len(kept) == 0 && usesSubscription(p, s.ID) {
			return nil, fmt.Errorf("configgen: subscription %q has no nodes", s.ID)
		}
		for _, n := range kept {
			n.Tag = ""
			n.Source = "sub:" + s.ID
			nodes = append(nodes, n)
		}
	}
	for _, m := range p.Nodes {
		// A switched-off node is kept as is: its link is not even parsed.
		if m.Disabled {
			continue
		}
		n, err := subscription.ParseSource(m.URI)
		if err != nil {
			return nil, fmt.Errorf("configgen: node %q: %w", m.Name, err)
		}
		n.Tag = ""
		n.Name = m.Name
		n.Source = "manual:" + m.Name
		nodes = append(nodes, n)
	}
	subscription.AssignTags(nodes, reservedTags(p))
	return nodes, nil
}

// usesSubscription reports whether a group uses sub:<id> — either by naming
// it in the member list or by having no member list at all (implicit "every
// node of the profile").
func usesSubscription(p *profile.Profile, id string) bool {
	member := "sub:" + id
	for _, g := range p.Groups {
		if len(g.Members) == 0 {
			return true
		}
		for _, m := range g.Members {
			if m == member {
				return true
			}
		}
	}
	return false
}

// reservedTags lists tags no node may take: the built-in outbounds, every
// group and its -auto helper, fold-subscription umbrellas and DNS servers.
func reservedTags(p *profile.Profile) map[string]bool {
	reserved := map[string]bool{"direct": true, "block": true}
	for _, g := range p.Groups {
		if g.Tag == "" {
			continue
		}
		reserved[g.Tag] = true
		reserved[g.Tag+"-auto"] = true
	}
	for _, s := range p.Subscriptions {
		if s.Fold != "group" || s.ID == "" || s.Disabled {
			continue
		}
		reserved[s.ID] = true
		reserved[s.ID+"-auto"] = true
	}
	for _, s := range p.DNS.Servers {
		if s.Tag != "" {
			reserved[s.Tag] = true
		}
	}
	return reserved
}
