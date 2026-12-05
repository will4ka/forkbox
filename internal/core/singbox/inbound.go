package singbox

import (
	"fmt"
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
		put(tun, "interface_name", r.p.Inbounds.TUN.InterfaceName)
		put(tun, "address", r.p.Inbounds.TUN.Address)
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

	var servers []any
	for _, s := range r.p.DNS.Servers {
		if s.Tag == "" {
			return nil, fmt.Errorf("dns server: empty tag")
		}
		m := map[string]any{}
		put(m, "type", s.Type)
		put(m, "tag", s.Tag)
		put(m, "server", s.Server)
		put(m, "server_port", s.ServerPort)
		put(m, "detour", s.Detour)
		put(m, "domain_resolver", s.DomainResolver)
		put(m, "strategy", s.Strategy)
		put(m, "path", s.Path)
		put(m, "headers", s.Headers)
		servers = append(servers, m)
	}
	if len(servers) > 0 {
		dns["servers"] = servers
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
		rules = append(rules, rule)
	}
	if len(rules) > 0 {
		dns["rules"] = rules
	}
	return dns, nil
}
