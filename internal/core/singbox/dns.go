package singbox

// dnsServers renders the profile DNS servers. When every wireguard endpoint
// carries the same wg-quick [Interface] DNS line, the resolvers that go
// through the proxy are replaced by that server over UDP through the proxy:
// such a server refuses every other resolver, so the profile default would
// leave the tunnel without name resolution.
func (r *renderer) dnsServers() []any {
	var servers []any
	override := r.sharedNodeDNS()
	for _, s := range r.p.DNS.Servers {
		if s.Tag == "" {
			continue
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
		if override != "" && r.isProxyDetour(s.Detour) {
			m["type"] = "udp"
			m["server"] = override
			m["server_port"] = 53
			delete(m, "path")
			delete(m, "headers")
			r.warn("dns server %s goes through the wireguard endpoint's own resolver %s", s.Tag, override)
		}
		servers = append(servers, m)
	}
	return servers
}

// sharedNodeDNS returns the single resolver every wireguard endpoint names,
// or "" when there is no endpoint, they disagree, or the profile has any
// other node: that resolver is only reachable through the endpoints, so
// with a VLESS node selected for the proxy group it would never answer.
func (r *renderer) sharedNodeDNS() string {
	if len(r.nodeDNS) == 0 || len(r.nodeDNS) != len(r.in.Nodes) {
		return ""
	}
	var first []string
	seen := false
	for _, d := range r.nodeDNS {
		if len(d) == 0 {
			return ""
		}
		if !seen {
			first, seen = d, true
			continue
		}
		if len(d) != len(first) {
			return ""
		}
		for i := range d {
			if d[i] != first[i] {
				return ""
			}
		}
	}
	if !seen {
		return ""
	}
	return first[0]
}

// isProxyDetour reports whether a detour tag is the proxy group the routing
// final points at, or a wireguard endpoint tag.
func (r *renderer) isProxyDetour(tag string) bool {
	if tag == "" {
		return false
	}
	if tag == string(r.p.Routing.Final) {
		return true
	}
	for _, n := range r.in.Nodes {
		if n.Tag == tag && n.Outbound["type"] == "wireguard" {
			return true
		}
	}
	return false
}
