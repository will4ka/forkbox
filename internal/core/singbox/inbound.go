package singbox

import (
	"fmt"
	"strings"
)

// inbounds renders the capture entry points. Proxy mode leaves TUN out.
func (r *renderer) inbounds() []any {
	var list []any
	if r.p.Engine.Mode == "tun" {
		tun := map[string]any{
			"type":         "tun",
			"tag":          tagTunIn,
			"auto_route":   r.p.Inbounds.TUN.AutoRoute,
			"strict_route": r.p.Inbounds.TUN.StrictRoute,
		}
		// sing-tun defaults to dns_mode=hijack under auto_route and points
		// systemd-resolved at the TUN link itself (resolvectl dns/domain ~.):
		// every system query then flows through the core, so per-rule address
		// families (ipv4_only for direct answers) actually reach the apps.
		// With the field disabled the resolved upstreams keep answering past
		// the core, and AAAA records leak straight to the apps.
		put(tun, "interface_name", r.p.Inbounds.TUN.InterfaceName)
		// A v4-only DNS strategy must also remove the tun v6 address:
		// apps with their own resolvers (browser DoH, Telegram) otherwise
		// dial AAAA straight into the tun, and v4-only proxy nodes reset
		// those connections.
		if r.p.DNS.Strategy == "ipv4_only" {
			v4 := r.p.Inbounds.TUN.Address[:0]
			for _, a := range r.p.Inbounds.TUN.Address {
				if !strings.Contains(a, ":") {
					v4 = append(v4, a)
				}
			}
			tun["address"] = v4
		} else {
			put(tun, "address", r.p.Inbounds.TUN.Address)
		}
		put(tun, "mtu", r.p.Inbounds.TUN.MTU)
		put(tun, "stack", r.p.Inbounds.TUN.Stack)
		list = append(list, tun)
	}
	port := func(in profilePort, typ, tag string) {
		if !in.enabled {
			return
		}
		m := map[string]any{"type": typ, "tag": tag}
		put(m, "listen", in.listen)
		put(m, "listen_port", in.port)
		list = append(list, m)
	}
	port(profilePort{r.p.Inbounds.Mixed.Enabled, r.p.Inbounds.Mixed.Listen, r.p.Inbounds.Mixed.Port}, "mixed", tagMixedIn)
	port(profilePort{r.p.Inbounds.HTTP.Enabled, r.p.Inbounds.HTTP.Listen, r.p.Inbounds.HTTP.Port}, "http", tagHTTPIn)
	port(profilePort{r.p.Inbounds.Socks.Enabled, r.p.Inbounds.Socks.Listen, r.p.Inbounds.Socks.Port}, "socks", tagSocksIn)
	return list
}

type profilePort struct {
	enabled bool
	listen  string
	port    int
}

// log renders the core log section.
func (r *renderer) log() map[string]any {
	level := r.p.Engine.LogLevel
	if level == "" {
		level = "info"
	}
	return map[string]any{"level": level, "timestamp": true}
}

// experimental renders the clash API and the cache file, if configured.
func (r *renderer) experimental() map[string]any {
	exp := map[string]any{}
	if r.in.ClashListen != "" {
		api := map[string]any{
			"external_controller": r.in.ClashListen,
			"secret":              r.in.ClashSecret,
		}
		exp["clash_api"] = api
	}
	if r.in.CacheFile != "" {
		exp["cache_file"] = map[string]any{"enabled": true, "path": r.in.CacheFile}
	}
	if len(exp) == 0 {
		return nil
	}
	return exp
}

// dns renders servers, strategy and rules. autoRules come from the compiled
// routing rules.
func (r *renderer) dns(autoRules []map[string]any) (map[string]any, error) {
	dns := map[string]any{}
	put(dns, "strategy", r.p.DNS.Strategy)
	if err := r.checkDNSTags(); err != nil {
		return nil, err
	}

	var rules []any
	for _, rule := range r.p.DNS.Rules {
		m := map[string]any{}
		put(m, "domain_suffix", rule.DomainSuffix)
		put(m, "domain_keyword", rule.DomainKeyword)
		put(m, "rule_set", rule.RuleSet)
		put(m, "server", rule.Server)
		if len(m) > 1 {
			rules = append(rules, m)
		}
	}
	for _, rule := range autoRules {
		// Auto rules point at the resolver a direct target needs. A direct
		// answer must not hand out AAAA: the host may have no IPv6 route, and
		// every v6 connection the app then tries black-holes. Proxied domains
		// keep both families: the remote server has its own v6.
		if r.directResolver() != "" && rule["server"] == r.directResolver() {
			rule["strategy"] = "ipv4_only"
		}
		rules = append(rules, rule)
	}
	if len(rules) > 0 {
		dns["rules"] = rules
	}
	if servers := r.dnsServers(); len(servers) > 0 {
		dns["servers"] = servers
	}
	return dns, nil
}

// checkDNSTags keeps the profile-level guarantee that a DNS server is named.
func (r *renderer) checkDNSTags() error {
	for _, s := range r.p.DNS.Servers {
		if s.Tag == "" {
			return fmt.Errorf("dns server: empty tag")
		}
	}
	return nil
}
