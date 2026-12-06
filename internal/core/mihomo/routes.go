package mihomo

import (
	"fmt"

	"forkbox/internal/geo"
	"forkbox/internal/profile"
	"forkbox/internal/routing"
)

// compileRules turns the profile routing rules into the compiled form the
// renderer translates. Geo codes are resolved through the embedded catalog:
// a country without a domain rule-set degrades to its TLD suffix.
func compileRules(p *profile.Profile) ([]map[string]any, error) {
	catalog, err := geo.Load()
	if err != nil {
		return nil, fmt.Errorf("mihomo: load geo catalog: %w", err)
	}
	res, err := routing.Compile(p.Routing.Rules, routing.CompileOptions{
		Catalog: catalog,
		// No local rule-sets exist for this core; ids are mapped to
		// GEOIP/GEOSITE instead.
		RuleSetPath: func(string) string { return "" },
		// Only used to make routing.Compile mark the rules that need a
		// resolve action; mihomo resolves by default instead.
		DNSTag: func(routing.Rule) (string, error) { return dnsMarker(p), nil },
	})
	if err != nil {
		return nil, err
	}
	return res.RouteRules, nil
}

// dnsMarker names the resolver a resolve action would use: the first profile
// server, or a placeholder when the profile has none.
func dnsMarker(p *profile.Profile) string {
	if len(p.DNS.Servers) > 0 {
		return p.DNS.Servers[0].Tag
	}
	return "dns"
}
