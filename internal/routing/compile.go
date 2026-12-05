package routing

import (
	"fmt"
	"sort"
	"strings"

	"forklient/internal/geo"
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
		var suffix, setsDomain []string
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
		var setsRoute []string
		for _, id := range r.RuleSet {
			setsRoute = append(setsRoute, id)
			setsDomain = append(setsDomain, id)
			out.addSet(sets, id, o)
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
		if r.Target == Block {
			route["action"] = "reject"
		} else {
			route["outbound"] = string(r.Target)
		}

		// DNS rules only make sense for domain matchers.
		if len(suffix) > 0 || len(r.DomainKeyword) > 0 || len(r.DomainRegex) > 0 ||
			len(setsDomain) > 0 {
			if o.DNSTag == nil {
				return Compiled{}, fmt.Errorf("routing: rule %q has domain matchers but no DNSTag", r.ID)
			}
			tag, err := o.DNSTag(r)
			if err != nil {
				return Compiled{}, fmt.Errorf("routing: dns tag for rule %q: %w", r.ID, err)
			}
			dns := make(map[string]any, 5)
			if len(suffix) > 0 {
				dns["domain_suffix"] = suffix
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
		out.RouteRules = append(out.RouteRules, route)
	}
	for id := range sets {
		out.RuleSets = append(out.RuleSets, id)
	}
	sort.Strings(out.RuleSets)
	return out, nil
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
