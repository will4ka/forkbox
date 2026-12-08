package singbox

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"forkbox/internal/core"
	"forkbox/internal/geo"
	"forkbox/internal/profile"
	"forkbox/internal/routing"
)

// compiled is what routing compilation contributes to the core config.
type compiled struct {
	Route    []map[string]any
	DNS      []map[string]any
	RuleSets []string
	Warnings []string
}

// compileRules turns profile routing rules into route/DNS rules through the
// routing package. Geo codes are resolved by the embedded catalog: a country
// without a domain rule-set degrades to its TLD suffix, which is reported as a
// warning so the UI never promises a tighter match than the core gets.
func compileRules(in core.RenderInput, p *profile.Profile) (compiled, error) {
	catalog, err := geo.Load()
	if err != nil {
		return compiled{}, fmt.Errorf("singbox: load geo catalog: %w", err)
	}
	// IP-only rules resolve before matching. The resolver that serves direct
	// answers is pinned to A records: a direct AAAA is a black hole whenever
	// the host has no IPv6 route (proxy answers keep both families).
	res, err := routing.Compile(p.Routing.Rules, routing.CompileOptions{
		Catalog: catalog,
		RuleSetPath: func(id string) string {
			return filepath.Join(in.RuleSetDir, id+".srs")
		},
		DNSTag: func(rule routing.Rule) (string, error) {
			return dnsServerFor(p, rule), nil
		},
		ResolveStrategy: resolveStrategy(p),
	})
	if err != nil {
		return compiled{}, err
	}
	out := compiled{Route: res.RouteRules, DNS: res.DNSRules, RuleSets: res.RuleSets}
	out.Warnings = geoWarnings(catalog, p)
	return out, nil
}

// geoWarnings reports countries whose domains match only by TLD.
func geoWarnings(catalog *geo.Catalog, p *profile.Profile) []string {
	var warns []string
	for _, rule := range p.Routing.Rules {
		if rule.Disabled || rule.Geo == nil {
			continue
		}
		wantsDomains := false
		for _, kind := range rule.Geo.Kinds {
			if kind == "domains" {
				wantsDomains = true
			}
		}
		if !wantsDomains {
			continue
		}
		code := strings.ToLower(strings.TrimSpace(rule.Geo.Code))
		country, ok := catalog.Country(code)
		if !ok || country.Domains.Source != "tld" {
			continue
		}
		tld := country.Domains.TLD
		if tld == "" {
			tld = country.TLD
		}
		warns = append(warns, fmt.Sprintf("geo %s: domain rules use TLD suffix .%s", code, tld))
	}
	return warns
}

// dnsServerFor picks the resolver for an auto DNS rule: the rule's own server,
// a direct resolver for direct targets, else the resolver detoured through the
// target group.
func dnsServerFor(p *profile.Profile, rule routing.Rule) string {
	if rule.DNS != "" {
		return rule.DNS
	}
	if len(p.DNS.Servers) == 0 {
		return ""
	}
	if rule.Target == routing.Direct {
		for _, s := range p.DNS.Servers {
			if s.Detour == "" {
				return s.Tag
			}
		}
		return p.DNS.Servers[0].Tag
	}
	for _, s := range p.DNS.Servers {
		if s.Detour == string(rule.Target) {
			return s.Tag
		}
	}
	for _, s := range p.DNS.Servers {
		if s.Detour != "" {
			return s.Tag
		}
	}
	return p.DNS.Servers[0].Tag
}

// defaultResolver is the first DNS server without a detour: it resolves the
// addresses the core needs before any outbound is chosen.
func (r *renderer) defaultResolver() string {
	return r.directResolver()
}

// resolveStrategy is the address family for the resolve action: A-only when
// the profile has a direct resolver, the core default otherwise.
func resolveStrategy(p *profile.Profile) string {
	for _, s := range p.DNS.Servers {
		if s.Detour == "" {
			return "ipv4_only"
		}
	}
	return ""
}

// directResolver is the first DNS server without a detour.
func (r *renderer) directResolver() string {
	for _, s := range r.p.DNS.Servers {
		if s.Detour == "" {
			return s.Tag
		}
	}
	return ""
}

// ruleSets renders the local SRS files referenced by the compiled rules.
func (r *renderer) ruleSets(ids []string) ([]any, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if r.in.RuleSetDir == "" {
		return nil, errors.New("routing uses rule sets but RuleSetDir is empty")
	}
	list := make([]any, 0, len(ids))
	for _, id := range ids {
		list = append(list, map[string]any{
			"type":   "local",
			"tag":    id,
			"format": "binary",
			"path":   filepath.Join(r.in.RuleSetDir, id+".srs"),
		})
	}
	return list, nil
}

// route renders the rule list: sniff and hijack-dns first, user rules next,
// the block policy rule last.
func (r *renderer) route(userRules []map[string]any, ruleSets []any) (map[string]any, error) {
	rules := []any{
		map[string]any{"action": "sniff"},
		map[string]any{"protocol": []string{"dns"}, "action": "hijack-dns"},
	}
	for _, rule := range userRules {
		rules = append(rules, rule)
	}

	final := r.p.Routing.Final
	if final == routing.Block {
		rules = append(rules, map[string]any{"action": "reject"})
	} else if final != "" && final != routing.Direct {
		if !r.groupIndex()[string(final)] {
			return nil, fmt.Errorf("routing final: unknown outbound %q", final)
		}
	}

	out := map[string]any{
		"rules":                 rules,
		"auto_detect_interface": true,
	}
	for _, rule := range userRules {
		if rule["process_name"] != nil || rule["process_path"] != nil || rule["process_path_regex"] != nil {
			// Process matchers need the process search; it costs a /proc
			// lookup per new connection, so it is off without them.
			out["find_process"] = true
			break
		}
	}
	if final != "" && final != routing.Block {
		out["final"] = string(final)
	}
	if len(ruleSets) > 0 {
		// sing-box 1.14 keeps rule-set definitions inside route.
		out["rule_set"] = ruleSets
	}
	put(out, "default_domain_resolver", r.defaultResolver())
	return out, nil
}
