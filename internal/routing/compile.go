package routing

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"forkbox/internal/geo"
)

// Compiled is the core-ready form of route and DNS rules.
type Compiled struct {
	RouteRules []map[string]any
	DNSRules   []map[string]any
	RuleSets   []string
}

// CompileOptions supplies the external knowledge compilation needs.
type CompileOptions struct {
	// Catalog resolves geo codes; required only for geo rules.
	Catalog *geo.Catalog
	// RuleSetPath returns the local path of a rule-set id. A non-empty result
	// marks the rule-set as local; nil marks every rule-set as local.
	RuleSetPath func(id string) string
	// DNSTag returns the DNS server tag for a rule with domain matchers.
	DNSTag func(r Rule) (string, error)
	// ResolveStrategy is the address family the resolve action resolves with
	// ("ipv4_only", ...). Empty means the core default.
	ResolveStrategy string
}

// Compile turns rules into core route rules and, for rules with domain
// matchers, DNS rules.
func Compile(rules []Rule, o CompileOptions) (Compiled, error) {
	var out Compiled
	sets := make(map[string]bool)
	for _, r := range rules {
		if r.Disabled {
			continue
		}
		if r.Target == "" {
			return Compiled{}, fmt.Errorf("routing: rule %q has empty target", r.ID)
		}
		route := make(map[string]any, 8)
		var suffix, dnsSuffix, setsDomain []string
		suffix = append(suffix, r.DomainSuffix...)
		if len(r.DomainSuffix) > 0 {
			route["domain_suffix"] = append([]string(nil), r.DomainSuffix...)
		}
		if len(r.DomainKeyword) > 0 {
			route["domain_keyword"] = append([]string(nil), r.DomainKeyword...)
		}
		if len(r.DomainRegex) > 0 {
			route["domain_regex"] = append([]string(nil), r.DomainRegex...)
		}
		if len(r.IPCIDR) > 0 {
			route["ip_cidr"] = append([]string(nil), r.IPCIDR...)
		}
		if r.IPIsPrivate {
			route["ip_is_private"] = true
		}
		if len(r.Protocol) > 0 {
			route["protocol"] = append([]string(nil), r.Protocol...)
		}
		names, paths, prefixes := processMatchers(r.Process)
		if len(names) > 0 {
			route["process_name"] = names
		}
		if len(paths) > 0 {
			route["process_path"] = paths
		}
		if len(prefixes) > 0 {
			route["process_path_regex"] = prefixes
		}
		var setsRoute []string
		for _, id := range r.RuleSet {
			setsRoute = append(setsRoute, id)
			setsDomain = append(setsDomain, id)
			out.addSet(sets, id, o)
			if tld := o.ipSetTLD(id); tld != "" {
				dnsSuffix = append(dnsSuffix, tld)
			}
		}
		if r.Geo != nil {
			code := strings.ToLower(strings.TrimSpace(r.Geo.Code))
			if o.Catalog == nil {
				return Compiled{}, fmt.Errorf("routing: geo rule %q needs a catalog", r.ID)
			}
			country, ok := o.Catalog.Country(code)
			if !ok {
				return Compiled{}, fmt.Errorf("routing: rule %q: unknown country %q", r.ID, r.Geo.Code)
			}
			for _, kind := range r.Geo.Kinds {
				switch kind {
				case "domains":
					switch country.Domains.Source {
					case "geosite":
						setsRoute = append(setsRoute, country.Domains.ID)
						setsDomain = append(setsDomain, country.Domains.ID)
						out.addSet(sets, country.Domains.ID, o)
					case "tld":
						tld := country.Domains.TLD
						if tld == "" {
							tld = country.TLD
						}
						if tld != "" {
							suffix = append(suffix, "."+tld)
						}
					default:
						return Compiled{}, fmt.Errorf("routing: rule %q: unsupported domain source %q", r.ID, country.Domains.Source)
					}
				case "ips":
					setsRoute = append(setsRoute, country.IPs.ID)
					out.addSet(sets, country.IPs.ID, o)
					if tld := tldSuffix(country); tld != "" {
						dnsSuffix = append(dnsSuffix, tld)
					}
				default:
					return Compiled{}, fmt.Errorf("routing: rule %q: unknown geo kind %q", r.ID, kind)
				}
			}
		}
		if len(suffix) > 0 {
			route["domain_suffix"] = suffix
		}
		if len(setsRoute) > 0 {
			route["rule_set"] = setsRoute
		}

		// DNS rules only make sense for domain matchers. An IP-only rule still
		// needs one: the core resolves the domain to match the rule, and a
		// resolver behind the proxy may not know the country's domains.
		hasDNS := len(suffix) > 0 || len(dnsSuffix) > 0 || len(r.DomainKeyword) > 0 || len(r.DomainRegex) > 0 ||
			len(setsDomain) > 0
		needsResolve := ruleMatchesIPOnly(route) && (len(out.RouteRules) == 0 || !isResolve(out.RouteRules[len(out.RouteRules)-1]))
		var tag string
		if hasDNS || needsResolve {
			if o.DNSTag == nil {
				if hasDNS {
					return Compiled{}, fmt.Errorf("routing: rule %q has domain matchers but no DNSTag", r.ID)
				}
			} else {
				var err error
				if tag, err = o.DNSTag(r); err != nil {
					return Compiled{}, fmt.Errorf("routing: dns tag for rule %q: %w", r.ID, err)
				}
			}
		}
		if hasDNS {
			dns := make(map[string]any, 5)
			if all := slices.Concat(suffix, dnsSuffix); len(all) > 0 {
				dns["domain_suffix"] = all
			}
			if len(r.DomainKeyword) > 0 {
				dns["domain_keyword"] = append([]string(nil), r.DomainKeyword...)
			}
			if len(r.DomainRegex) > 0 {
				dns["domain_regex"] = append([]string(nil), r.DomainRegex...)
			}
			if ds := domainSets(setsDomain); len(ds) > 0 {
				dns["rule_set"] = ds
			}
			if tag != "" {
				dns["server"] = tag
			}
			if len(dns) > 1 {
				out.DNSRules = append(out.DNSRules, dns)
			}
		}
		// sing-box 1.12+ no longer resolves domains to match IP rules: an
		// explicit resolve action before the rule makes geoip and CIDR rules
		// see the address. It routes through the DNS rules, so matched domains
		// keep their own resolver.
		if needsResolve && tag != "" {
			resolve := map[string]any{"action": "resolve"}
			if o.ResolveStrategy != "" {
				resolve["strategy"] = o.ResolveStrategy
			}
			out.RouteRules = append(out.RouteRules, resolve)
		}
		// One user rule with process matchers becomes one compiled rule per
		// process kind: sing-box ANDs different fields of a rule, while the
		// profile list means "any of these" (a name, a path or a directory).
		// The other matchers repeat in every copy, so (domains AND process)
		// keeps its meaning; a resolve action sits once before the group.
		for _, sub := range splitProcessRule(route) {
			if r.Target == Block {
				sub["action"] = "reject"
			} else {
				sub["outbound"] = string(r.Target)
			}
			out.RouteRules = append(out.RouteRules, sub)
		}
	}
	for id := range sets {
		out.RuleSets = append(out.RuleSets, id)
	}
	sort.Strings(out.RuleSets)
	return out, nil
}

// processMatchers sorts the process entries of a rule into the three core
// matchers: binary names, exact paths and directory prefixes as anchored
// regular expressions.
func processMatchers(entries []string) (names, paths, prefixes []string) {
	for _, e := range entries {
		e = strings.TrimSpace(e)
		switch {
		case e == "":
		case !strings.Contains(e, "/"):
			names = append(names, e)
		case strings.HasSuffix(e, "/"):
			prefixes = append(prefixes, "^"+regexp.QuoteMeta(e))
		default:
			paths = append(paths, e)
		}
	}
	return
}

// splitProcessRule fans one compiled rule with process matchers out into one
// rule per process kind, each carrying the non-process matchers of the rule.
// A rule without process matchers, or with a single kind, is unchanged.
func splitProcessRule(route map[string]any) []map[string]any {
	kinds := []string{"process_name", "process_path", "process_path_regex"}
	var base map[string]any
	present := 0
	for _, k := range kinds {
		if _, ok := route[k]; ok {
			present++
		}
	}
	if present <= 1 {
		return []map[string]any{route}
	}
	base = map[string]any{}
	for k, v := range route {
		if !slices.Contains(kinds, k) {
			base[k] = v
		}
	}
	var out []map[string]any
	for _, k := range kinds {
		vals, ok := route[k]
		if !ok {
			continue
		}
		sub := map[string]any{}
		for bk, bv := range base {
			sub[bk] = bv
		}
		sub[k] = vals
		out = append(out, sub)
	}
	return out
}

// ruleMatchesIPOnly reports whether a rendered rule matches on addresses:
// ip_cidr, private addresses or an IP rule-set. Only such a rule needs the
// destination resolved to match.
func ruleMatchesIPOnly(route map[string]any) bool {
	if route["ip_cidr"] != nil || route["ip_is_private"] != nil {
		return true
	}
	sets, _ := route["rule_set"].([]string)
	for _, id := range sets {
		if strings.HasPrefix(id, "geoip-") {
			return true
		}
	}
	return false
}

func isResolve(rule map[string]any) bool {
	return rule["action"] == "resolve"
}

// tldSuffix is the country-code TLD of a country, without the dot.
func tldSuffix(c geo.Country) string {
	if c.Domains.TLD != "" {
		return "." + c.Domains.TLD
	}
	if c.TLD != "" {
		return "." + c.TLD
	}
	return ""
}

// ipSetTLD is the TLD suffix of the country whose IP rule-set is id, empty
// for any other id.
func (o CompileOptions) ipSetTLD(id string) string {
	if o.Catalog == nil || !strings.HasPrefix(id, "geoip-") {
		return ""
	}
	for _, c := range o.Catalog.Countries {
		if c.IPs.ID == id {
			return tldSuffix(c)
		}
	}
	return ""
}

// domainSets drops IP rule-sets from a DNS rule.
func domainSets(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if strings.HasPrefix(id, "geoip-") {
			continue
		}
		out = append(out, id)
	}
	return out
}

// addSet records a rule-set id if it is local.
func (c *Compiled) addSet(sets map[string]bool, id string, o CompileOptions) {
	if o.RuleSetPath != nil && o.RuleSetPath(id) == "" {
		return
	}
	sets[id] = true
}
