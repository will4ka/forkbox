package singbox

import (
	"encoding/json"
	"fmt"
	"strings"

	"forkbox/internal/core"
	"forkbox/internal/profile"
	"forkbox/internal/subscription"
)

// Inbound and group tags fixed by the contract.
const (
	tagTunIn   = "tun-in"
	tagMixedIn = "mixed-in"
	tagHTTPIn  = "http-in"
	tagSocksIn = "socks-in"
	tagDirect  = "direct"
	autoSuffix = profile.BalancerSuffix
)

type renderer struct {
	ad    adapter
	in    core.RenderInput
	p     *profile.Profile
	warns []string
	// nodeDNS holds the [Interface] DNS line of each wireguard endpoint
	// (nil when the conf has none), in endpoint order.
	nodeDNS [][]string
}

func render(a adapter, in core.RenderInput) ([]byte, []string, error) {
	if in.Profile == nil {
		return nil, nil, errNilProfile
	}
	r := &renderer{ad: a, in: in, p: in.Profile}
	cfg, err := r.build()
	if err != nil {
		return nil, nil, err
	}
	buf, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, nil, fmt.Errorf("singbox: marshal config: %w", err)
	}
	buf = append(buf, '\n')
	return buf, r.warns, nil
}

func (r *renderer) warn(format string, args ...any) {
	r.warns = append(r.warns, fmt.Sprintf(format, args...))
}

func (r *renderer) build() (map[string]any, error) {
	outbounds, endpoints, err := r.outbounds()
	if err != nil {
		return nil, err
	}
	comp, err := compileRules(r.in, r.p)
	if err != nil {
		return nil, err
	}
	for _, w := range comp.Warnings {
		r.warn("%s", w)
	}
	if r.in.ClashListen != "" && r.in.ClashSecret == "" {
		return nil, fmt.Errorf("clash api listen is set but the secret is empty")
	}
	ruleSets, err := r.ruleSets(comp.RuleSets)
	if err != nil {
		return nil, err
	}
	dns, err := r.dns(comp.DNS)
	if err != nil {
		return nil, err
	}
	route, err := r.route(comp.Route, ruleSets)
	if err != nil {
		return nil, err
	}

	cfg := map[string]any{
		"log":       r.log(),
		"inbounds":  r.inbounds(),
		"outbounds": outbounds,
		"dns":       dns,
		"route":     route,
	}
	if len(endpoints) > 0 {
		cfg["endpoints"] = endpoints
	}
	if exp := r.experimental(); exp != nil {
		cfg["experimental"] = exp
	}
	return cfg, nil
}

// put copies v under key unless it is an empty value, so the rendered config
// never carries zero fields.
func put(m map[string]any, key string, v any) {
	switch x := v.(type) {
	case nil:
		return
	case string:
		if x == "" {
			return
		}
	case int:
		if x == 0 {
			return
		}
	case int64:
		if x == 0 {
			return
		}
	case []string:
		if len(x) == 0 {
			return
		}
	case []any:
		if len(x) == 0 {
			return
		}
	case map[string]string:
		if len(x) == 0 {
			return
		}
	case map[string]any:
		if len(x) == 0 {
			return
		}
	}
	m[key] = v
}

func cloneMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// interval renders a duration the way sing-box configs write it: whole
// minutes stay "3m", anything else uses the Go form ("1m30s").
func interval(d profile.Duration) string {
	v := d.D()
	if v > 0 && v%60_000_000_000 == 0 {
		return fmt.Sprintf("%dm", int64(v/60_000_000_000))
	}
	return v.String()
}

// memberTags expands one group member reference into outbound tags.
func (r *renderer) memberTags(member string, subs map[string]*profile.Subscription, nodeTags map[string]string, groups map[string]bool) ([]string, error) {
	switch {
	case strings.HasPrefix(member, "sub:"):
		id := strings.TrimPrefix(member, "sub:")
		sub, ok := subs[id]
		if !ok {
			return nil, fmt.Errorf("group member %q: unknown subscription", member)
		}
		if sub.Fold == "group" {
			return []string{id}, nil
		}
		var tags []string
		for _, n := range r.in.Nodes {
			if n.Source == member {
				tags = append(tags, n.Tag)
			}
		}
		if len(tags) == 0 {
			return nil, fmt.Errorf("group member %q: subscription has no nodes", member)
		}
		return tags, nil
	case strings.HasPrefix(member, "manual:"):
		tag, ok := nodeTags[member]
		if !ok {
			return nil, fmt.Errorf("group member %q: unknown manual node", member)
		}
		return []string{tag}, nil
	default:
		if !groups[member] {
			return nil, fmt.Errorf("group member %q: unknown group", member)
		}
		return []string{member}, nil
	}
}

// nodeIndex maps source references to tags for manual nodes.
func (r *renderer) nodeIndex() map[string]string {
	idx := make(map[string]string, len(r.in.Nodes))
	for _, n := range r.in.Nodes {
		if !strings.HasPrefix(n.Source, "sub:") && n.Source != "" {
			idx[n.Source] = n.Tag
		}
	}
	return idx
}

func (r *renderer) subscriptionIndex() map[string]*profile.Subscription {
	idx := make(map[string]*profile.Subscription, len(r.p.Subscriptions))
	for i := range r.p.Subscriptions {
		sub := &r.p.Subscriptions[i]
		idx[sub.ID] = sub
	}
	return idx
}

// groupIndex lists every selectable group tag, umbrella groups included.
// Groups as a profile concept are gone: the one implicit "proxy" outbound
// carries every node.
func (r *renderer) groupIndex() map[string]bool {
	idx := make(map[string]bool, 1+len(r.p.Subscriptions))
	idx["proxy"] = true
	for _, s := range r.p.Subscriptions {
		if s.Fold == "group" && !s.Disabled {
			idx[s.ID] = true
		}
	}
	return idx
}

func nodeSourceTags(nodes []subscription.Node, source string) []string {
	var tags []string
	for _, n := range nodes {
		if n.Source == source {
			tags = append(tags, n.Tag)
		}
	}
	return tags
}
