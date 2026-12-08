package mihomo

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"forkbox/internal/subscription"
)

// awgKeys are the AmneziaWG obfuscation fields the wireguard outbound may
// carry. Mihomo has no AmneziaWG support, so such a node is skipped.
var awgKeys = []string{
	"jc", "jmin", "jmax", "s1", "s2", "s3", "s4",
	"h1", "h2", "h3", "h4", "header_protection_key",
	"reject_after_time", "keepalive_timeout", "max_handshake_attempts",
	"random_trailers", "disable_cookies",
}

// proxies converts every node into a mihomo proxy object. Nodes the core
// cannot express are left out with a warning and never reach a group.
func (r *renderer) proxies() ([]map[string]any, error) {
	var out []map[string]any
	for _, n := range r.in.Nodes {
		if strings.TrimSpace(n.Tag) == "" {
			return nil, fmt.Errorf("node %q: empty tag", n.Name)
		}
		if r.kept[n.Tag] {
			return nil, fmt.Errorf("duplicate proxy name %q", n.Tag)
		}
		if n.Tag == tagDirect || n.Tag == tagBlock {
			return nil, fmt.Errorf("proxy name %q is reserved", n.Tag)
		}
		ob := n.Outbound
		if ob == nil {
			return nil, fmt.Errorf("node %q: no outbound object", n.Tag)
		}
		typ, _ := ob["type"].(string)
		if typ == "" {
			return nil, fmt.Errorf("node %q: outbound has no type", n.Tag)
		}
		p, ok, err := r.proxy(n, typ)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		r.kept[n.Tag] = true
		out = append(out, p)
	}
	return out, nil
}

// proxy converts one outbound. ok is false when the node was skipped.
func (r *renderer) proxy(n subscription.Node, typ string) (map[string]any, bool, error) {
	ob := n.Outbound
	server := strVal(ob["server"])
	port := intVal(ob["server_port"])
	name := n.Tag
	// A wireguard outbound carries its endpoint inside peers, not at the top
	// level.
	if typ != "wireguard" && (server == "" || port <= 0) {
		return nil, false, fmt.Errorf("node %q: missing server or port", n.Tag)
	}
	switch typ {
	case "vless":
		p := map[string]any{"name": name, "type": "vless", "server": server, "port": port, "udp": true,
			"uuid": strVal(ob["uuid"])}
		if flow := strVal(ob["flow"]); flow != "" {
			p["flow"] = flow
		}
		r.applyTLS(n, p)
		if ok := r.applyTransport(n, p); !ok {
			return nil, false, nil
		}
		return p, true, nil
	case "vmess":
		sec := strVal(ob["security"])
		if sec == "" {
			sec = "auto"
		}
		p := map[string]any{"name": name, "type": "vmess", "server": server, "port": port, "udp": true,
			"uuid": strVal(ob["uuid"]), "alterId": intVal(ob["alter_id"]), "cipher": sec}
		r.applyTLS(n, p)
		if ok := r.applyTransport(n, p); !ok {
			return nil, false, nil
		}
		return p, true, nil
	case "trojan":
		p := map[string]any{"name": name, "type": "trojan", "server": server, "port": port, "udp": true,
			"password": strVal(ob["password"])}
		r.applyTLS(n, p)
		if ok := r.applyTransport(n, p); !ok {
			return nil, false, nil
		}
		return p, true, nil
	case "shadowsocks":
		return map[string]any{"name": name, "type": "ss", "server": server, "port": port, "udp": true,
			"cipher": strVal(ob["method"]), "password": strVal(ob["password"])}, true, nil
	case "hysteria2":
		p := map[string]any{"name": name, "type": "hysteria2", "server": server, "port": port,
			"password": strVal(ob["password"]), "udp": true}
		r.applyTLS(n, p)
		if obfs, ok := ob["obfs"].(map[string]any); ok {
			p["obfs"] = strVal(obfs["type"])
			if pw := strVal(obfs["password"]); pw != "" {
				p["obfs-password"] = pw
			}
		}
		if up := intVal(ob["up_mbps"]); up > 0 {
			p["up"] = up
		}
		if down := intVal(ob["down_mbps"]); down > 0 {
			p["down"] = down
		}
		if len(strList(ob["server_ports"])) > 0 {
			r.warn("node %s: mihomo has no hysteria2 port hopping, using the first port", n.Tag)
		}
		return p, true, nil
	case "tuic":
		p := map[string]any{"name": name, "type": "tuic", "server": server, "port": port, "udp": true,
			"uuid": strVal(ob["uuid"]), "password": strVal(ob["password"])}
		if cc := strVal(ob["congestion_control"]); cc != "" {
			p["congestion-controller"] = cc
		}
		if mode := strVal(ob["udp_relay_mode"]); mode != "" {
			p["udp-relay-mode"] = mode
		}
		r.applyTLS(n, p)
		return p, true, nil
	case "wireguard":
		return r.wireguard(n)
	case "socks":
		p := map[string]any{"name": name, "type": "socks5", "server": server, "port": port, "udp": true}
		userPass(ob, p)
		return p, true, nil
	case "http":
		p := map[string]any{"name": name, "type": "http", "server": server, "port": port, "tls": false}
		userPass(ob, p)
		if tls, ok := ob["tls"].(map[string]any); ok && tls["enabled"] == true {
			p["tls"] = true
			p["sni"] = strVal(tls["server_name"])
			p["skip-cert-verify"] = tls["insecure"] == true
		}
		return p, true, nil
	}
	r.warn("node %s: type %s is not supported by core %s, skipped", n.Tag, typ, r.ad.name)
	return nil, false, nil
}

func userPass(ob, p map[string]any) {
	if v := strVal(ob["username"]); v != "" {
		p["username"] = v
	}
	if v := strVal(ob["password"]); v != "" {
		p["password"] = v
	}
}

// applyTLS copies the sing-box tls block: servername, insecure, alpn,
// client fingerprint and the reality options.
func (r *renderer) applyTLS(n subscription.Node, p map[string]any) {
	tls, ok := n.Outbound["tls"].(map[string]any)
	if !ok || tls["enabled"] != true {
		return
	}
	p["tls"] = true
	if sni := strVal(tls["server_name"]); sni != "" {
		p["servername"] = sni
		p["sni"] = sni
	}
	if tls["insecure"] == true {
		p["skip-cert-verify"] = true
	}
	if l := strList(tls["alpn"]); len(l) > 0 {
		p["alpn"] = l
	}
	if utls, ok := tls["utls"].(map[string]any); ok {
		if fp := strVal(utls["fingerprint"]); fp != "" {
			p["client-fingerprint"] = fp
		}
	}
	if reality, ok := tls["reality"].(map[string]any); ok && reality["enabled"] == true {
		opts := map[string]any{}
		if pk := strVal(reality["public_key"]); pk != "" {
			opts["public-key"] = pk
		}
		if sid := strVal(reality["short_id"]); sid != "" {
			opts["short-id"] = sid
		}
		p["reality-opts"] = opts
	}
}

// applyTransport maps the sing-box transport onto mihomo's network field and
// *-opts blocks. An unsupported transport skips the node: mihomo would
// silently dial plain TCP and the node would never connect.
func (r *renderer) applyTransport(n subscription.Node, p map[string]any) bool {
	tr, ok := n.Outbound["transport"].(map[string]any)
	if !ok {
		p["network"] = "tcp"
		return true
	}
	typ := strVal(tr["type"])
	switch typ {
	case "", "tcp":
		p["network"] = "tcp"
	case "ws":
		p["network"] = "ws"
		opts := map[string]any{"path": defaultPath(strVal(tr["path"]))}
		if headers, ok := tr["headers"].(map[string]any); ok {
			if host := strVal(headers["Host"]); host != "" {
				opts["headers"] = map[string]string{"Host": host}
			}
		}
		p["ws-opts"] = opts
	case "grpc":
		p["network"] = "grpc"
		opts := map[string]any{}
		if svc := strVal(tr["service_name"]); svc != "" {
			opts["grpc-service-name"] = svc
		}
		p["grpc-opts"] = opts
	case "http", "h2":
		p["network"] = "h2"
		opts := map[string]any{"path": defaultPath(strVal(tr["path"]))}
		if headers, ok := tr["headers"].(map[string]any); ok {
			if host := strVal(headers["Host"]); host != "" {
				opts["host"] = []string{host}
			}
		}
		p["h2-opts"] = opts
	default:
		r.warn("node %s: transport %s is not supported by core %s, skipped", n.Tag, typ, r.ad.name)
		return false
	}
	return true
}

func defaultPath(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

// wireguard converts a sing-box endpoint. AmneziaWG obfuscation has no mihomo
// equivalent: the extras are dropped with a warning and the node is rendered
// as plain WireGuard.
func (r *renderer) wireguard(n subscription.Node) (map[string]any, bool, error) {
	ob := n.Outbound
	peers, _ := ob["peers"].([]any)
	if len(peers) == 0 {
		return nil, false, fmt.Errorf("node %q: wireguard has no peer", n.Tag)
	}
	p := map[string]any{
		"name":        n.Tag,
		"type":        "wireguard",
		"private-key": strVal(ob["private_key"]),
		"udp":         true,
	}
	// mihomo takes the tunnel addresses as two comma-separated strings, not a
	// list: "ip" for IPv4, "ipv6" for IPv6.
	var v4, v6 []string
	for _, addr := range strList(ob["address"]) {
		if strings.Contains(addr, ":") {
			v6 = append(v6, addr)
		} else {
			v4 = append(v4, addr)
		}
	}
	if len(v4) > 0 {
		p["ip"] = strings.Join(v4, ",")
	}
	if len(v6) > 0 {
		p["ipv6"] = strings.Join(v6, ",")
	}
	if mtu := intVal(ob["mtu"]); mtu > 0 {
		p["mtu"] = mtu
	}
	first, ok := peers[0].(map[string]any)
	if !ok {
		return nil, false, fmt.Errorf("node %q: malformed wireguard peer", n.Tag)
	}
	host, pstr, err := splitEndpoint(strVal(first["address"]))
	if err != nil {
		return nil, false, fmt.Errorf("node %q: %w", n.Tag, err)
	}
	p["server"], p["port"] = host, pstr
	p["public-key"] = strVal(first["public_key"])
	if psk := strVal(first["pre_shared_key"]); psk != "" {
		p["pre-shared-key"] = psk
	}
	// AmneziaWG extras map onto mihomo's per-peer amnezia-wg-option: the
	// fields pass through with the names mihomo wants, and version 3
	// activates its modern engine.
	if awg := amneziaOption(ob, first); awg != nil {
		p["amnezia-wg-option"] = awg
	}
	if reserved := intList(first["reserved"]); len(reserved) > 0 {
		p["reserved"] = reserved
	}
	if ips := strList(first["allowed_ips"]); len(ips) > 0 {
		p["allowed-ips"] = ips
	}
	if len(peers) > 1 {
		var list []map[string]any
		for _, raw := range peers {
			pm, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			host, port, err := splitEndpoint(strVal(pm["address"]))
			if err != nil {
				return nil, false, fmt.Errorf("node %q: %w", n.Tag, err)
			}
			peer := map[string]any{"server": host, "port": port, "public-key": strVal(pm["public_key"])}
			if psk := strVal(pm["pre_shared_key"]); psk != "" {
				peer["pre-shared-key"] = psk
			}
			if ips := strList(pm["allowed_ips"]); len(ips) > 0 {
				peer["allowed-ips"] = ips
			}
			list = append(list, peer)
		}
		p["peers"] = list
	}
	return p, true, nil
}

// amneziaOption collects the AmneziaWG parameters of a wireguard node into
// mihomo's amnezia-wg-option map: version 3 activates the modern engine,
// header_protection_key becomes header-protection-key, and keepalive moves
// into the option block when the profile set it. nil when the node is plain
// WireGuard.
func amneziaOption(ob, first map[string]any) map[string]any {
	opt := map[string]any{"version": 3}
	any := false
	if v, ok := ob["header_protection_key"]; ok {
		opt["header-protection-key"] = strVal(v)
		any = true
	}
	for _, k := range []string{"jc", "jmin", "jmax", "s1", "s2", "s3", "s4", "h1", "h2", "h3", "h4"} {
		if v, ok := ob[k]; ok {
			if n := intVal(v); n != 0 {
				opt[k] = n
				any = true
			}
		}
	}
	for _, k := range []string{"random_trailers", "disable_cookies"} {
		if v, ok := ob[k]; ok {
			opt[strings.ReplaceAll(k, "_", "-")] = v == true || v == "true"
			any = true
		}
	}
	if ka := intVal(first["persistent_keepalive"]); ka > 0 {
		opt["keepalive-timeout"] = ka
		any = true
	}
	if !any {
		return nil
	}
	return opt
}

// splitEndpoint turns the sing-box "host:port" peer address into mihomo's
// separate server and port fields.
func splitEndpoint(addr string) (string, int, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, fmt.Errorf("wireguard endpoint %q: %v", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return "", 0, fmt.Errorf("wireguard endpoint %q: invalid port", addr)
	}
	return host, port, nil
}

func strVal(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	default:
		return fmt.Sprint(t)
	}
}

func intVal(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n
		}
	}
	return 0
}

func intList(v any) []int {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]int, 0, len(list))
	for _, e := range list {
		out = append(out, intVal(e))
	}
	return out
}
