// Package routing defines the typed routing rules of a profile, the preset
// library and the compilation of rules into core route/DNS rules.
package routing

// Target is where matching traffic goes: a group tag, Direct or Block.
type Target string

// Built-in targets that exist in every generated config.
const (
	Direct Target = "direct"
	Block  Target = "block"
)

// Geo matches a country or category by code. Kinds selects what matches:
// "domains" and/or "ips".
type Geo struct {
	Code  string   `yaml:"code" json:"code"`
	Kinds []string `yaml:"kinds" json:"kinds"`
}

// Rule is one ordered user routing rule. Empty matcher fields are skipped, so
// a rule carries only the matchers it was created with. Disabled rules stay in
// the profile but are not rendered.
type Rule struct {
	// ID is a stable identifier used by move/toggle/delete. Unique per profile.
	ID string `yaml:"id,omitempty" json:"id"`
	// Disabled keeps the rule in the profile without rendering it. Absent in
	// YAML means enabled.
	Disabled bool `yaml:"disabled,omitempty" json:"disabled"`
	// Preset labels the preset the rule was materialized from ("ads", ...).
	// Purely informational: the matchers below are a copy, not a reference.
	Preset string `yaml:"preset,omitempty" json:"preset,omitempty"`
	// Geo matches by country/category code through downloaded rule-sets.
	Geo *Geo `yaml:"geo,omitempty" json:"geo,omitempty"`
	// DomainSuffix matches the domain and its subdomains.
	DomainSuffix []string `yaml:"domain_suffix,omitempty" json:"domain_suffix,omitempty"`
	// DomainKeyword is a plain substring match on the domain.
	DomainKeyword []string `yaml:"domain_keyword,omitempty" json:"domain_keyword,omitempty"`
	// DomainRegex is a regular expression match on the domain.
	DomainRegex []string `yaml:"domain_regex,omitempty" json:"domain_regex,omitempty"`
	// IPCIDR matches destination IPs.
	IPCIDR []string `yaml:"ip_cidr,omitempty" json:"ip_cidr,omitempty"`
	// IPIsPrivate matches private/loopback/link-local addresses.
	IPIsPrivate bool `yaml:"ip_is_private,omitempty" json:"ip_is_private,omitempty"`
	// RuleSet lists local rule-set ids (see profile.RuleSets and the geo catalog).
	RuleSet []string `yaml:"rule_set,omitempty" json:"rule_set,omitempty"`
	// Protocol matches sniffed protocols (bittorrent, dns, ...).
	Protocol []string `yaml:"protocol,omitempty" json:"protocol,omitempty"`
	// Process matches the process that owns the connection. An entry with a
	// slash is a binary path: with a trailing slash it is a directory prefix
	// (every binary under it), without one an exact path. An entry without a
	// slash is a binary name. Only meaningful in TUN mode; in proxy mode it
	// reaches just the apps that use the proxy themselves.
	Process []string `yaml:"process,omitempty" json:"process,omitempty"`
	// Target is a group tag, "direct" or "block".
	Target Target `yaml:"target" json:"target"`
	// DNS overrides the resolver used for domains matched by this rule. Empty
	// means: derive from Target (direct -> a direct resolver, a group -> a
	// resolver detoured through that group).
	DNS string `yaml:"dns,omitempty" json:"dns,omitempty"`
}
