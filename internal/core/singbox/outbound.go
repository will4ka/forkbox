package singbox

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"forkbox/internal/core"
	"forkbox/internal/profile"
	"forkbox/internal/subscription"
)

const (
	defaultTestURL      = "https://www.gstatic.com/generate_204"
	defaultTestInterval = "3m"
	defaultTolerance    = 50
	defaultPool         = 3
)

var transports = map[string]bool{
	"tcp": true, "ws": true, "http": true, "h2": true, "grpc": true,
	"quic": true, "httpupgrade": true,
}

var transportsLX = map[string]bool{
	"xhttp": true,
}

// outbounds renders every node; wireguard nodes are returned separately for
// the top-level "endpoints" array.
func (r *renderer) outbounds() (outs []any, eps []any, err error) {
	tags := make(map[string]bool)

	for _, n := range r.in.Nodes {
		if strings.TrimSpace(n.Tag) == "" {
			return nil, nil, fmt.Errorf("node %q: empty tag", n.Name)
		}
		if tags[n.Tag] {
			return nil, nil, fmt.Errorf("duplicate outbound tag %q", n.Tag)
		}
		ob := cloneMap(n.Outbound)
		if ob == nil {
			return nil, nil, fmt.Errorf("node %q: no outbound object", n.Tag)
		}
		if t, _ := ob["type"].(string); t == "" {
			return nil, nil, fmt.Errorf("node %q: outbound has no type", n.Tag)
		}
		ob["tag"] = n.Tag
		r.checkTransport(n, ob)
		tags[n.Tag] = true
		if ob["type"] == "wireguard" {
			// The core resolves peer hostnames through the default
			// resolver; name one without a detour so an endpoint never
			// waits for the outbound it is supposed to provide.
			if res := r.defaultResolver(); res != "" {
				ob["domain_resolver"] = res
			}
			// sing-box-lx takes the peer port as its own field and sends
			// "host:port" to DNS otherwise; upstream wants it in address.
			if r.ad.name == CoreLX {
				if peers, ok := ob["peers"].([]any); ok {
					for _, p := range peers {
						if pm, ok := p.(map[string]any); ok {
							if host, port, err := net.SplitHostPort(fmt.Sprint(pm["address"])); err == nil {
								pm["address"] = host
								if n, err := strconv.Atoi(port); err == nil {
									pm["port"] = n
								}
							}
						}
					}
				}
			}
			// A wg-quick [Interface] DNS line rides along for dns(); the
			// core must not see it.
			if dns, ok := ob[subscription.NodeDNSKey].([]string); ok {
				r.nodeDNS = append(r.nodeDNS, dns)
				delete(ob, subscription.NodeDNSKey)
			} else {
				r.nodeDNS = append(r.nodeDNS, nil)
			}
			eps = append(eps, ob)
			continue
		}
		outs = append(outs, ob)
	}
	if tags[tagDirect] {
		return nil, nil, fmt.Errorf("outbound tag %q is reserved", tagDirect)
	}
	tags[tagDirect] = true
	outs = append(outs, map[string]any{"type": "direct", "tag": tagDirect})

	subs := r.subscriptionIndex()
	groups := r.groupIndex()

	// Umbrella groups: a folded subscription becomes one outbound group with
	// the subscription id as its tag.
	for i := range r.p.Subscriptions {
		sub := &r.p.Subscriptions[i]
		if sub.Fold != "group" || sub.Disabled {
			continue
		}
		if tags[sub.ID] {
			return nil, nil, fmt.Errorf("subscription %q: tag collides with another outbound", sub.ID)
		}
		members := nodeSourceTags(r.in.Nodes, "sub:"+sub.ID)
		if len(members) == 0 {
			return nil, nil, fmt.Errorf("subscription %s has no nodes", sub.ID)
		}
		test := profile.TestOptions{URL: defaultTestURL, Tolerance: defaultTolerance}
		pair, err := r.groupOutbounds(sub.ID, profile.Fastest, test, profile.BalancerOptions{}, members)
		if err != nil {
			return nil, nil, err
		}
		outs = append(outs, pair...)
		tags[sub.ID] = true
	}

	nodeTags := r.nodeIndex()
	for i := range r.p.Groups {
		g := &r.p.Groups[i]
		if strings.TrimSpace(g.Tag) == "" {
			return nil, nil, fmt.Errorf("group %d: empty tag", i)
		}
		if tags[g.Tag] {
			return nil, nil, fmt.Errorf("group %q: tag collides with another outbound", g.Tag)
		}
		var members []string
		for _, m := range g.Members {
			if profile.MemberDisabled(r.p, m) {
				continue
			}
			expanded, err := r.memberTags(m, subs, nodeTags, groups)
			if err != nil {
				return nil, nil, fmt.Errorf("group %q: %w", g.Tag, err)
			}
			members = append(members, expanded...)
		}
		if len(members) == 0 {
			return nil, nil, fmt.Errorf("group %q has no members", g.Tag)
		}
		pair, err := r.groupOutbounds(g.Tag, g.Strategy, g.Test, g.Balancer, members)
		if err != nil {
			return nil, nil, err
		}
		outs = append(outs, pair...)
		tags[g.Tag] = true
	}
	return outs, eps, nil
}

// checkTransport warns about node transports the core may not implement.
func (r *renderer) checkTransport(n subscription.Node, ob map[string]any) {
	tr, ok := ob["transport"].(map[string]any)
	if !ok {
		return
	}
	typ, _ := tr["type"].(string)
	if typ == "" || transports[typ] {
		return
	}
	if r.ad.name == CoreLX && transportsLX[typ] {
		return
	}
	r.warn("node %s: transport %s may not be supported by core %s", n.Tag, typ, r.ad.name)
}

// groupOutbounds builds a selector over the balancing outbound: manual choice
// through the clash API stays possible while the group balances by itself.
func (r *renderer) groupOutbounds(tag string, strategy profile.Strategy, test profile.TestOptions, bal profile.BalancerOptions, members []string) ([]any, error) {
	if r.ad.caps.Supports(strategy) == core.Unsupported {
		return nil, strategyError(r.ad.name, strategy)
	}
	autoTag := tag + autoSuffix
	sel := map[string]any{
		"type":      "selector",
		"tag":       tag,
		"outbounds": append([]string{autoTag}, members...),
		"default":   autoTag,
	}
	return []any{sel, r.balancer(autoTag, strategy, test, bal, members)}, nil
}

// balancer renders the balancing outbound of a core.
func (r *renderer) balancer(tag string, strategy profile.Strategy, test profile.TestOptions, bal profile.BalancerOptions, members []string) map[string]any {
	if r.ad.name == CoreHiddify {
		return r.hiddifyBalancer(tag, strategy, test, bal, members)
	}
	url := test.URL
	if url == "" {
		url = defaultTestURL
	}
	every := defaultTestInterval
	if test.Interval > 0 {
		every = interval(test.Interval)
	}
	out := map[string]any{
		"type":      "urltest",
		"tag":       tag,
		"outbounds": members,
		"url":       url,
		"interval":  every,
	}
	switch strategy {
	case profile.Fastest:
		if r.ad.name == CoreLX {
			out["mode"] = "fastest"
			out["tolerance"] = lxTolerance(test.Tolerance)
			break
		}
		if test.Tolerance > 0 {
			out["tolerance"] = test.Tolerance
		}
	case profile.Failover:
		out["mode"] = "failover"
	case profile.RoundRobin, profile.Sticky:
		out["mode"] = "balancer"
		out["balancer"] = r.lxBalancer(strategy, bal)
	}
	return out
}

// lxTolerance is a switch threshold, or false when the profile asks to hold
// the current node until it fails.
func lxTolerance(t int) any {
	if t > 0 {
		return t
	}
	return false
}

func (r *renderer) lxBalancer(strategy profile.Strategy, bal profile.BalancerOptions) map[string]any {
	b := map[string]any{}
	pool := bal.Pool
	if pool <= 0 {
		pool = defaultPool
		r.warn("group balancer pool is not set, using %d", defaultPool)
	}
	b["pool"] = pool
	if bal.PoolTolerance > 0 {
		b["pool_tolerance"] = bal.PoolTolerance
	}
	if strategy == profile.RoundRobin {
		b["sticky_hash"] = []string{"none"}
	} else {
		b["sticky_hash"] = []string{"process", "domain"}
	}
	return b
}

func (r *renderer) hiddifyBalancer(tag string, strategy profile.Strategy, test profile.TestOptions, bal profile.BalancerOptions, members []string) map[string]any {
	out := map[string]any{
		"type":      "balancer",
		"tag":       tag,
		"outbounds": members,
	}
	switch strategy {
	case profile.Fastest:
		out["strategy"] = "lowest-delay"
		if test.Tolerance > 0 {
			out["tolerance"] = test.Tolerance
		}
	case profile.RoundRobin:
		out["strategy"] = "round-robin"
	case profile.Sticky:
		out["strategy"] = "sticky-sessions"
		if len(bal.StickyHash) > 0 {
			// hiddify-sing-box 1.13 rejects an unknown sticky_hash field; its
			// sticky-sessions key is its own.
			r.warn("group sticky: core %s ignores sticky_hash", r.ad.name)
		}
	}
	return out
}

// strategyError reports a strategy the core cannot express.
func strategyError(coreName string, s profile.Strategy) error {
	return fmt.Errorf("strategy %s is not supported by core %s", s, coreName)
}
