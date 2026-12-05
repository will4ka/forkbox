package routing

import (
	"fmt"
	"net"
	"regexp"
	"strings"
)

// ValidateOptions tunes rule validation.
type ValidateOptions struct {
	// GroupTags are the group tags usable as rule targets.
	GroupTags []string
	// KnownRuleSets reports whether a rule-set id exists; nil accepts any id.
	KnownRuleSets func(id string) bool
}

// Validate checks rules for structural errors: ids, targets, matchers, geo
// codes, regexes, CIDRs and rule-set ids.
func Validate(rules []Rule, o ValidateOptions) error {
	seen := make(map[string]bool, len(rules))
	for i, r := range rules {
		where := fmt.Sprintf("rule %d (%q)", i, r.ID)
		if r.ID == "" {
			return fmt.Errorf("routing: %s has empty id", where)
		}
		if seen[r.ID] {
			return fmt.Errorf("routing: %s has duplicate id", where)
		}
		seen[r.ID] = true
		if err := validateTarget(r.Target, o); err != nil {
			return fmt.Errorf("routing: %s: %w", where, err)
		}
		if !hasMatchers(r) {
			return fmt.Errorf("routing: %s has no matchers", where)
		}
		if r.Geo != nil {
			if strings.TrimSpace(r.Geo.Code) == "" {
				return fmt.Errorf("routing: %s: geo code is empty", where)
			}
			if len(r.Geo.Kinds) == 0 {
				return fmt.Errorf("routing: %s: geo kinds are empty", where)
			}
			for _, k := range r.Geo.Kinds {
				if k != "domains" && k != "ips" {
					return fmt.Errorf("routing: %s: unknown geo kind %q", where, k)
				}
			}
		}
		for _, expr := range r.DomainRegex {
			if _, err := regexp.Compile(expr); err != nil {
				return fmt.Errorf("routing: %s: bad domain_regex %q: %w", where, expr, err)
			}
		}
		for _, cidr := range r.IPCIDR {
			if _, _, err := net.ParseCIDR(cidr); err != nil {
				return fmt.Errorf("routing: %s: bad ip_cidr %q: %w", where, cidr, err)
			}
		}
		if o.KnownRuleSets != nil {
			for _, id := range r.RuleSet {
				if !o.KnownRuleSets(id) {
					return fmt.Errorf("routing: %s: unknown rule_set %q", where, id)
				}
			}
		}
	}
	return nil
}

func validateTarget(t Target, o ValidateOptions) error {
	if t == "" {
		return fmt.Errorf("target is empty")
	}
	if t == Direct || t == Block {
		return nil
	}
	for _, g := range o.GroupTags {
		if string(t) == g {
			return nil
		}
	}
	return fmt.Errorf("unknown target %q", t)
}

// hasMatchers reports whether a rule carries at least one matcher.
func hasMatchers(r Rule) bool {
	return r.Geo != nil || r.IPIsPrivate ||
		len(r.DomainSuffix) > 0 || len(r.DomainKeyword) > 0 ||
		len(r.DomainRegex) > 0 || len(r.IPCIDR) > 0 ||
		len(r.RuleSet) > 0 || len(r.Protocol) > 0
}
