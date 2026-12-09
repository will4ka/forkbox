package tui

import (
	"forkbox/internal/api"
	"forkbox/internal/profile"
)

// nodeRowKind tells the section headers of the proxy list apart from the
// selectable rows: the synthetic Balancer entry and real proxies.
type nodeRowKind int

const (
	nodeRowHeader nodeRowKind = iota
	nodeRowBalancer
	nodeRowProxy
)

// balancerName is the name of the synthetic row that hands the choice back to
// the group strategy.
const balancerName = "Balancer"

// nodeRowRef is one selectable row of the proxy list: its kind and the group
// and tag it stands for. The Balancer row of group G stands for the urltest
// outbound "G-auto".
type nodeRowRef struct {
	Kind  nodeRowKind
	Group string
	Tag   string
}

// nodeEntry is one rendered line of the proxy list, headers included.
type nodeEntry struct {
	Kind   nodeRowKind
	Group  string
	Tag    string
	Name   string
	Type   string
	Delay  string
	Alive  string
	Sel    string
	Chosen string // node the strategy picked, balancer row only
	Text   string // section header text, empty for selectable rows
}

// balancerTag is the outbound the core renders for the group strategy.
func balancerTag(group string) string { return profile.BalancerTag(group) }

// proxyGroups lists the groups in core order, keeping the ones that carry a
// strategy. A daemon that exposes groups without a strategy still gets them.
func (m *Model) proxyGroups() []api.Group {
	out := make([]api.Group, 0, len(m.groups))
	for _, g := range m.groups {
		if g.Strategy != "" {
			out = append(out, g)
		}
	}
	if len(out) == 0 && len(m.groups) > 0 {
		out = append(out, m.groups...)
	}
	return out
}

// mainProxyGroup is the group the routing final points at; without more
// information it is the first group with a strategy.
func (m *Model) mainProxyGroup() (api.Group, bool) {
	groups := m.proxyGroups()
	if len(groups) == 0 {
		return api.Group{}, false
	}
	return groups[0], true
}

// groupMembers returns the nodes of a group in the current list order. A node
// shared by several groups is listed under each of them: membership comes from
// the group outbounds, not from the single group the node reports.
func (m *Model) groupMembers(tag string) []api.Node {
	var member map[string]bool
	for _, g := range m.groups {
		if g.Tag == tag {
			member = make(map[string]bool, len(g.Outbounds))
			for _, t := range g.Outbounds {
				member[t] = true
			}
			break
		}
	}
	out := make([]api.Node, 0, 4)
	for _, n := range m.nodes {
		if member != nil {
			if member[n.Tag] {
				out = append(out, n)
			}
			continue
		}
		// Without outbound data fall back to the group the daemon reports.
		if n.Group == tag {
			out = append(out, n)
		}
	}
	return out
}

// groupFastestDelay is the delay of the group's quickest member, zero when no
// member has a measurement yet.
func (m *Model) groupFastestDelay(tag string) int {
	best := 0
	for _, n := range m.groupMembers(tag) {
		if n.Delay > 0 && (best == 0 || n.Delay < best) {
			best = n.Delay
		}
	}
	return best
}

// nodeFilter is the lowercased filter text, empty when nothing is filtered.
func (m *Model) nodeFilter() string {
	if m.filterIn.Value() == "" {
		return ""
	}
	return lower(m.filterIn.Value())
}

func (m *Model) nodeMatches(n api.Node) bool {
	f := m.nodeFilter()
	if f == "" {
		return true
	}
	return contains(lower(n.Tag), f) || contains(lower(n.Name), f)
}

// nodeEntries builds the proxy list: one section per group headed by its
// Balancer row, then the group's proxies; proxies outside every known group
// come last. A single group needs no header.
func (m *Model) nodeEntries() []nodeEntry {
	groups := m.proxyGroups()
	var out []nodeEntry
	known := make(map[string]bool, len(groups))
	for _, g := range groups {
		known[g.Tag] = true
		members := make([]api.Node, 0, 4)
		for _, n := range m.groupMembers(g.Tag) {
			if m.nodeMatches(n) {
				members = append(members, n)
			}
		}
		if len(groups) > 1 {
			out = append(out, nodeEntry{
				Kind:  nodeRowHeader,
				Group: g.Tag,
				Text:  "■ Group: " + g.Tag + " (" + orDash(g.Strategy) + ")",
			})
		}
		sel, alive := "", "no"
		// Older daemons name the balancer in Selected instead of setting Balancer.
		if g.Balancer || g.Selected == balancerTag(g.Tag) {
			sel = "■"
		}
		for _, n := range m.groupMembers(g.Tag) {
			if n.Alive {
				alive = "yes"
			}
		}
		// The balancer row shows the node the strategy picked right now and
		// its delay; without a resolved choice it falls back to the fastest
		// member's delay as the reachable best.
		delay, chosen := m.groupFastestDelay(g.Tag), ""
		if tag := m.groupChosen(g.Tag); tag != "" {
			if n, ok := m.nodeByTag(tag); ok {
				chosen, delay = n.Name, n.Delay
			}
		}
		out = append(out, nodeEntry{
			Kind:   nodeRowBalancer,
			Group:  g.Tag,
			Tag:    balancerTag(g.Tag),
			Name:   balancerName,
			Type:   orDash(g.Strategy),
			Delay:  delayText(delay),
			Alive:  alive,
			Sel:    sel,
			Chosen: cleanName(chosen),
		})
		for _, n := range members {
			e := m.nodeEntry(n)
			// The row belongs to the section it is drawn in: the same node
			// shows under every group that lists it.
			e.Group = g.Tag
			out = append(out, e)
		}
	}
	for _, n := range m.nodes {
		if known[n.Group] || !m.nodeMatches(n) {
			continue
		}
		out = append(out, m.nodeEntry(n))
	}
	return out
}

// groupBalances reports whether the group's selector points at its balancer.
func (m *Model) groupBalances(tag string) bool {
	for _, g := range m.groups {
		if g.Tag == tag {
			return g.Balancer || g.Selected == balancerTag(tag)
		}
	}
	return false
}

// groupChosen is the tag of the node the group's strategy currently uses:
// the selection chain the daemon resolved. Empty when the user pinned a node
// or the chain is not resolved yet.
func (m *Model) groupChosen(tag string) string {
	for _, g := range m.groups {
		if g.Tag != tag {
			continue
		}
		if !m.groupBalances(tag) || g.Selected == "" || g.Selected == balancerTag(tag) {
			return ""
		}
		return g.Selected
	}
	return ""
}

// nodeEntry renders one proxy as a list entry.
func (m *Model) nodeEntry(n api.Node) nodeEntry {
	alive, sel := "no", ""
	if n.Alive {
		alive = "yes"
	}
	// Under the Balancer the used node carries no pin: the choice was the
	// strategy's, not the user's. It gets an arrow instead, so the picked
	// node stays visible.
	if m.groupBalances(n.Group) {
		if n.Tag == m.groupChosen(n.Group) {
			sel = "→"
		}
	} else if n.Selected {
		sel = "■"
	}
	return nodeEntry{
		Kind:  nodeRowProxy,
		Group: n.Group,
		Tag:   n.Tag,
		Name:  n.Name,
		Type:  n.Protocol,
		Delay: delayText(n.Delay),
		Alive: alive,
		Sel:   sel,
	}
}

// refreshNodeRows rebuilds the row index the cursor walks and keeps it in
// range.
func (m *Model) refreshNodeRows() {
	idx := make([]nodeRowRef, 0, len(m.nodes)+2)
	for _, e := range m.nodeEntries() {
		if e.Kind == nodeRowHeader {
			continue
		}
		idx = append(idx, nodeRowRef{Kind: e.Kind, Group: e.Group, Tag: e.Tag})
	}
	m.nodeIndex = idx
	m.cursorNodes = clamp(m.cursorNodes, 0, len(idx)-1)
}

// selectedNodeRow is the selectable row under the cursor.
func (m *Model) selectedNodeRow() (nodeRowRef, bool) {
	if len(m.nodeIndex) == 0 {
		return nodeRowRef{}, false
	}
	return m.nodeIndex[clamp(m.cursorNodes, 0, len(m.nodeIndex)-1)], true
}
