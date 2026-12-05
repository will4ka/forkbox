package subscription

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrNoNodes means the body yielded no usable nodes.
var ErrNoNodes = errors.New("subscription: no nodes found")

// ParseBody detects the subscription format (JSON, base64 link list, Clash
// YAML or raw link list) and parses it. Bad lines are reported as warnings,
// not errors; a body with zero nodes returns ErrNoNodes.
func ParseBody(body []byte) ([]Node, []string, error) {
	data := strings.TrimSpace(string(body))
	if data == "" {
		return nil, nil, ErrNoNodes
	}
	if data[0] == '{' || data[0] == '[' {
		return parseJSON([]byte(data))
	}
	if decoded := decodeBase64Tolerant(data); strings.Contains(decoded, "://") {
		return parseLines(decoded)
	}
	if strings.Contains(data, "proxies:") {
		return parseClash([]byte(data))
	}
	return parseLines(data)
}

func parseLines(data string) ([]Node, []string, error) {
	var nodes []Node
	var warns []string
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		n, err := ParseLink(line)
		if err != nil {
			warns = append(warns, "skipped link: "+err.Error())
			continue
		}
		nodes = append(nodes, n)
	}
	if len(nodes) == 0 {
		return nil, warns, ErrNoNodes
	}
	return nodes, warns, nil
}

func parseJSON(data []byte) ([]Node, []string, error) {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, nil, fmt.Errorf("subscription: invalid JSON: %v", err)
	}
	var list []any
	switch v := root.(type) {
	case map[string]any:
		objs, ok := v["outbounds"].([]any)
		if !ok {
			return nil, nil, ErrNoNodes
		}
		list = objs
	case []any:
		list = v
	default:
		return nil, nil, ErrNoNodes
	}
	objs := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			objs = append(objs, m)
		}
	}
	if len(objs) == 0 {
		return nil, nil, ErrNoNodes
	}
	if _, ok := objs[0]["type"]; ok {
		return singboxNodes(objs)
	}
	if _, ok := objs[0]["protocol"]; ok {
		return xrayNodes(objs)
	}
	return nil, nil, ErrNoNodes
}

var skipOutboundTypes = map[string]bool{
	"selector": true,
	"urltest":  true,
	"direct":   true,
	"block":    true,
	"dns":      true,
}

func singboxNodes(objs []map[string]any) ([]Node, []string, error) {
	var nodes []Node
	var warns []string
	for _, ob := range objs {
		typ := strVal(ob["type"])
		if typ == "" || skipOutboundTypes[typ] {
			continue
		}
		m := cloneMap(ob)
		name := strVal(m["tag"])
		if name == "" {
			name = "node"
		}
		m["tag"] = ""
		nodes = append(nodes, Node{Name: name, Protocol: typ, Outbound: m})
	}
	if len(nodes) == 0 {
		return nil, warns, ErrNoNodes
	}
	return nodes, warns, nil
}

func xrayNodes(objs []map[string]any) ([]Node, []string, error) {
	var nodes []Node
	var warns []string
	for _, ob := range objs {
		proto := strVal(ob["protocol"])
		switch proto {
		case "vless", "vmess", "trojan", "shadowsocks":
		default:
			continue
		}
		node, err := convertXray(proto, ob)
		if err != nil {
			warns = append(warns, fmt.Sprintf("skipped %s outbound: %v", proto, err))
			continue
		}
		if tag := strVal(ob["tag"]); tag != "" {
			node.Name = tag
		} else if node.Name == "" {
			node.Name = "node"
		}
		nodes = append(nodes, node)
	}
	if len(nodes) == 0 {
		return nil, warns, ErrNoNodes
	}
	return nodes, warns, nil
}

func convertXray(proto string, ob map[string]any) (Node, error) {
	settings := mapAt(ob, "settings")
	if settings == nil {
		return Node{}, errors.New("missing settings")
	}
	var server string
	port := 0
	extra := map[string]any{}
	switch proto {
	case "vless", "vmess":
		vnext := firstMap(settings["vnext"])
		if vnext == nil {
			return Node{}, errors.New("missing settings.vnext")
		}
		server = strVal(vnext["address"])
		port = intVal(vnext["port"], 0)
		user := firstMap(vnext["users"])
		if user == nil {
			return Node{}, errors.New("missing vnext users")
		}
		extra["uuid"] = strVal(user["id"])
		if flow := strVal(user["flow"]); flow != "" {
			extra["flow"] = flow
		}
		if proto == "vmess" {
			sec := strVal(user["security"])
			if sec == "" {
				sec = "auto"
			}
			extra["security"] = sec
			if aid := intVal(user["alterId"], 0); aid != 0 {
				extra["alter_id"] = aid
			}
		} else if enc := strVal(user["encryption"]); enc != "" && enc != "none" {
			extra["encryption"] = enc
		}
	case "trojan", "shadowsocks":
		srv := firstMap(settings["servers"])
		if srv == nil {
			return Node{}, errors.New("missing settings.servers")
		}
		server = strVal(srv["address"])
		port = intVal(srv["port"], 443)
		extra["password"] = strVal(srv["password"])
		if proto == "shadowsocks" {
			extra["method"] = strVal(srv["method"])
		}
	}
	if server == "" {
		return Node{}, errors.New("missing server")
	}
	if port == 0 {
		port = 443
	}
	stream := mapAt(ob, "streamSettings")
	out := baseOutbound(proto, server, port)
	for k, v := range extra {
		out[k] = v
	}
	applyXrayStream(out, stream)
	return Node{Name: "", Protocol: proto, Outbound: out}, nil
}

func applyXrayStream(dst map[string]any, stream map[string]any) {
	if stream == nil {
		return
	}
	switch sec := strVal(stream["security"]); sec {
	case "tls":
		ts := mapAt(stream, "tlsSettings")
		insecure := yBool(ts["allowInsecure"])
		dst["tls"] = tlsBlock(strVal(ts["serverName"]), insecure, stringList(ts["alpn"]), strVal(ts["fingerprint"]), nil)
	case "reality":
		rs := mapAt(stream, "realitySettings")
		reality := map[string]any{"enabled": true}
		if pk := strVal(rs["publicKey"]); pk != "" {
			reality["public_key"] = pk
		}
		if sid := strVal(rs["shortId"]); sid != "" {
			reality["short_id"] = sid
		}
		dst["tls"] = tlsBlock(strVal(rs["serverName"]), yBool(rs["allowInsecure"]), nil, strVal(rs["fingerprint"]), reality)
	}
	network := strings.ToLower(strVal(stream["network"]))
	switch network {
	case "", "tcp":
	case "ws":
		ws := mapAt(stream, "wsSettings")
		dst["transport"] = buildTransport("ws", strVal(ws["path"]), firstHost(ws["headers"]), "")
	case "http", "h2":
		hs := mapAt(stream, "httpSettings")
		hosts := stringList(hs["host"])
		host := ""
		if len(hosts) > 0 {
			host = hosts[0]
		}
		dst["transport"] = buildTransport("http", strVal(hs["path"]), host, "")
	case "grpc":
		gs := mapAt(stream, "grpcSettings")
		dst["transport"] = buildTransport("grpc", "", "", strVal(gs["serviceName"]))
	default:
		dst["transport"] = buildTransport(network, "", "", "")
	}
}

// clashSkip marks a proxy that is valid YAML but not convertible.
type clashSkip struct{ warning string }

func (e clashSkip) Error() string { return e.warning }

func parseClash(data []byte) ([]Node, []string, error) {
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("subscription: invalid Clash YAML: %v", err)
	}
	var nodes []Node
	var warns []string
	for _, p := range doc.Proxies {
		node, err := convertClash(p)
		if err != nil {
			var skip clashSkip
			if errors.As(err, &skip) {
				warns = append(warns, skip.warning)
			} else {
				warns = append(warns, "skipped clash proxy: "+err.Error())
			}
			continue
		}
		nodes = append(nodes, node)
	}
	if len(nodes) == 0 {
		return nil, warns, ErrNoNodes
	}
	return nodes, warns, nil
}

func convertClash(p map[string]any) (Node, error) {
	name := strVal(p["name"])
	server := strVal(p["server"])
	port := intVal(p["port"], 0)
	typ := strings.ToLower(strVal(p["type"]))
	if server == "" || port == 0 {
		return Node{}, fmt.Errorf("proxy %q: missing server or port", name)
	}
	if name == "" {
		name = server
	}
	var outType string
	var dst map[string]any
	extra := map[string]any{}
	insecure := yBool(p["skip-cert-verify"])
	alpn := stringList(p["alpn"])

	switch typ {
	case "ss":
		if plugin := strVal(p["plugin"]); plugin != "" {
			return Node{}, clashSkip{fmt.Sprintf("skipped clash proxy %q: unsupported shadowsocks plugin", name)}
		}
		outType = "shadowsocks"
		extra["method"] = strVal(p["cipher"])
		extra["password"] = strVal(p["password"])
	case "vmess":
		outType = "vmess"
		extra["uuid"] = strVal(p["uuid"])
		sec := strVal(p["cipher"])
		if sec == "" {
			sec = "auto"
		}
		extra["security"] = sec
		if aid := intVal(p["alterId"], 0); aid != 0 {
			extra["alter_id"] = aid
		}
		sni := clashServerName(p, "")
		if yBool(p["tls"]) {
			extra["tls"] = tlsBlock(sni, insecure, alpn, strVal(p["client-fingerprint"]), nil)
		}
	case "vless":
		outType = "vless"
		extra["uuid"] = strVal(p["uuid"])
		if flow := strVal(p["flow"]); flow != "" {
			extra["flow"] = flow
		}
		sni := clashServerName(p, "")
		reality := clashReality(p)
		if reality != nil {
			if sni == "" {
				sni = strVal(mapAt(p, "reality-opts")["server-name"])
			}
			extra["tls"] = tlsBlock(sni, insecure, alpn, strVal(p["client-fingerprint"]), reality)
		} else if yBool(p["tls"]) {
			extra["tls"] = tlsBlock(sni, insecure, alpn, strVal(p["client-fingerprint"]), nil)
		}
	case "trojan":
		outType = "trojan"
		extra["password"] = strVal(p["password"])
		extra["tls"] = tlsBlock(clashServerName(p, ""), insecure, alpn, strVal(p["client-fingerprint"]), nil)
	case "hysteria2", "hy2":
		outType = "hysteria2"
		extra["password"] = strVal(p["password"])
		if obfs := strVal(p["obfs"]); obfs != "" {
			o := map[string]any{"type": obfs}
			if pw := strVal(p["obfs-password"]); pw != "" {
				o["password"] = pw
			}
			extra["obfs"] = o
		}
		if up := intVal(p["up"], 0); up != 0 {
			extra["up_mbps"] = up
		}
		if down := intVal(p["down"], 0); down != 0 {
			extra["down_mbps"] = down
		}
		extra["tls"] = tlsBlock(clashServerName(p, ""), insecure, alpn, "", nil)
	case "tuic":
		outType = "tuic"
		extra["uuid"] = strVal(p["uuid"])
		extra["password"] = strVal(p["password"])
		if cc := strVal(p["congestion-controller"]); cc != "" {
			extra["congestion_control"] = cc
		}
		if m := strVal(p["udp-relay-mode"]); m != "" {
			extra["udp_relay_mode"] = m
		}
		extra["tls"] = tlsBlock(clashServerName(p, ""), insecure, alpn, "", nil)
	case "socks5", "socks":
		outType = "socks"
		extra["version"] = "5"
		clashAuth(p, extra)
		if yBool(p["tls"]) {
			extra["tls"] = tlsBlock(clashServerName(p, ""), insecure, alpn, "", nil)
		}
	case "http":
		outType = "http"
		clashAuth(p, extra)
		if yBool(p["tls"]) {
			extra["tls"] = tlsBlock(clashServerName(p, ""), insecure, alpn, "", nil)
		}
	default:
		return Node{}, clashSkip{fmt.Sprintf("skipped clash proxy %q: unsupported type %q", name, typ)}
	}
	dst = baseOutbound(outType, server, port)
	for k, v := range extra {
		dst[k] = v
	}
	if tr := clashTransport(p); tr != nil {
		dst["transport"] = tr
	}
	return Node{Name: name, Protocol: outType, Outbound: dst}, nil
}

func clashServerName(p map[string]any, def string) string {
	for _, key := range []string{"servername", "sni", "server-name"} {
		if v := strVal(p[key]); v != "" {
			return v
		}
	}
	return def
}

func clashReality(p map[string]any) map[string]any {
	ro := mapAt(p, "reality-opts")
	if ro == nil {
		return nil
	}
	reality := map[string]any{"enabled": true}
	if pk := strVal(ro["public-key"]); pk != "" {
		reality["public_key"] = pk
	}
	if sid := strVal(ro["short-id"]); sid != "" {
		reality["short_id"] = sid
	}
	return reality
}

func clashAuth(p map[string]any, extra map[string]any) {
	if user := strVal(p["username"]); user != "" {
		extra["username"] = user
	}
	if pass := strVal(p["password"]); pass != "" {
		extra["password"] = pass
	}
}

func clashTransport(p map[string]any) map[string]any {
	switch network := strings.ToLower(strVal(p["network"])); network {
	case "", "tcp":
		return nil
	case "ws":
		ws := mapAt(p, "ws-opts")
		return buildTransport("ws", strVal(ws["path"]), firstHost(ws["headers"]), "")
	case "grpc":
		gs := mapAt(p, "grpc-opts")
		return buildTransport("grpc", "", "", strVal(gs["grpc-service-name"]))
	default:
		return buildTransport(network, "", "", "")
	}
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func mapAt(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	v, _ := m[key].(map[string]any)
	return v
}

func firstMap(v any) map[string]any {
	switch t := v.(type) {
	case []any:
		if len(t) == 0 {
			return nil
		}
		m, _ := t[0].(map[string]any)
		return m
	case map[string]any:
		return t
	}
	return nil
}

func firstHost(v any) string {
	m, _ := v.(map[string]any)
	for _, key := range []string{"Host", "host"} {
		if s := strVal(m[key]); s != "" {
			return s
		}
	}
	return ""
}

func stringList(v any) []string {
	switch t := v.(type) {
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			if s := strVal(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return t
	case string:
		return csv(t)
	}
	return nil
}

func yBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return truthy(t)
	case int:
		return t != 0
	}
	return false
}
