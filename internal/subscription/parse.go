package subscription

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ParseLink parses a single share link into a Node. Tag is left empty; call
// AssignTags on the parsed nodes to fill it. Errors name the scheme and the
// reason but never echo the link, so credentials stay out of logs.
func ParseLink(raw string) (Node, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Node{}, errors.New("subscription: empty link")
	}
	i := strings.Index(raw, "://")
	if i < 0 {
		return Node{}, errors.New("subscription: not a share link")
	}
	scheme := strings.ToLower(raw[:i])
	switch scheme {
	case "vless":
		return parseVLess(raw)
	case "vmess":
		return parseVMess(raw)
	case "trojan":
		return parseTrojan(raw)
	case "ss":
		return parseSS(raw)
	case "hy2", "hysteria2":
		return parseHysteria2(raw)
	case "tuic":
		return parseTUIC(raw)
	case "socks", "socks5":
		return parseSocksHTTP(raw, "socks", "socks5")
	case "http", "https":
		return parseSocksHTTP(raw, "http", "http")
	case "wireguard", "wg":
		return parseWireGuard(raw)
	}
	return Node{}, fmt.Errorf("subscription: unsupported scheme %q", scheme)
}

// ParseSource parses whatever a user stored as one node: a share link or a
// wg-quick config. Manual nodes keep the original text, so both forms must
// read back.
func ParseSource(raw string) (Node, error) {
	if IsWGConf(raw) {
		return ParseWGConf(raw)
	}
	return ParseLink(raw)
}

// link is a share link split into its parts. Host keeps IPv6 addresses
// without brackets; port stays a string because hysteria2 allows ranges.
type link struct {
	scheme   string
	userinfo string
	host     string
	portStr  string
	port     int
	query    url.Values
	fragment string
}

func parseLinkParts(raw string) (link, error) {
	var l link
	i := strings.Index(raw, "://")
	if i < 0 {
		return l, errors.New("missing scheme")
	}
	l.scheme = strings.ToLower(raw[:i])
	rest := raw[i+3:]
	if j := strings.IndexByte(rest, '#'); j >= 0 {
		l.fragment = unescape(rest[j+1:])
		rest = rest[:j]
	}
	if j := strings.IndexByte(rest, '?'); j >= 0 {
		q, err := url.ParseQuery(rest[j+1:])
		if err != nil {
			return l, errors.New("invalid query string")
		}
		l.query = q
		rest = rest[:j]
	}
	if j := strings.IndexByte(rest, '@'); j >= 0 {
		l.userinfo = unescape(rest[:j])
		rest = rest[j+1:]
	}
	if j := strings.IndexByte(rest, '/'); j >= 0 {
		rest = rest[:j]
	}
	host, portStr, err := splitHostPort(rest)
	if err != nil {
		return l, err
	}
	l.host, l.portStr = host, portStr
	if p, err := strconv.Atoi(portStr); err == nil {
		l.port = p
	}
	return l, nil
}

// splitHostPort splits host and port without net.SplitHostPort so that bare
// hosts, bracketed IPv6 and non-numeric ports all survive.
func splitHostPort(s string) (host, port string, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", errors.New("missing host")
	}
	if s[0] == '[' {
		end := strings.IndexByte(s, ']')
		if end < 0 {
			return "", "", errors.New("unterminated ipv6 host")
		}
		host = s[1:end]
		rest := s[end+1:]
		if strings.HasPrefix(rest, ":") {
			return host, rest[1:], nil
		}
		return host, "", nil
	}
	if i := strings.LastIndexByte(s, ':'); i >= 0 {
		if strings.Contains(s[:i], ":") {
			return "", "", errors.New("ipv6 host must be bracketed")
		}
		return s[:i], s[i+1:], nil
	}
	return s, "", nil
}

// unescape percent-decodes a fragment or userinfo; malformed input is kept.
func unescape(s string) string {
	if d, err := url.PathUnescape(s); err == nil {
		return d
	}
	return s
}

// decodeBase64Tolerant decodes std/url base64 with or without padding,
// ignoring line breaks and spaces; on failure the input is returned as-is.
func decodeBase64Tolerant(s string) string {
	clean := strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', ' ', '\t':
			return -1
		}
		return r
	}, s)
	clean = strings.TrimRight(clean, "=")
	for _, enc := range []*base64.Encoding{
		base64.RawStdEncoding,
		base64.RawURLEncoding,
		base64.StdEncoding,
		base64.URLEncoding,
	} {
		if b, err := enc.DecodeString(clean); err == nil {
			return string(b)
		}
	}
	return s
}

func csv(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func truthy(s string) bool {
	return s == "1" || strings.EqualFold(s, "true")
}

func strVal(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

func intVal(v any, def int) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return int(n)
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n
		}
	}
	return def
}

func baseOutbound(typ, server string, port int) map[string]any {
	return map[string]any{
		"type":        typ,
		"tag":         "",
		"server":      server,
		"server_port": port,
	}
}

func tlsBlock(serverName string, insecure bool, alpn []string, fp string, reality map[string]any) map[string]any {
	t := map[string]any{"enabled": true}
	if serverName != "" {
		t["server_name"] = serverName
	}
	if insecure {
		t["insecure"] = true
	}
	if len(alpn) > 0 {
		t["alpn"] = alpn
	}
	if fp != "" {
		t["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
	}
	if reality != nil {
		t["reality"] = reality
	}
	return t
}

func buildTransport(typ, path, host, service string) map[string]any {
	switch typ {
	case "", "tcp":
		return nil
	case "grpc":
		t := map[string]any{"type": "grpc"}
		if service != "" {
			t["service_name"] = service
		}
		return t
	case "ws", "http", "h2", "httpupgrade", "xhttp", "splithttp":
		if path == "" {
			path = "/"
		}
		t := map[string]any{"type": typ, "path": path}
		if host != "" {
			t["headers"] = map[string]any{"Host": host}
		}
		return t
	}
	return map[string]any{"type": typ}
}

func displayName(fragment, host string, port int) string {
	if fragment != "" {
		return fragment
	}
	if port > 0 {
		return net.JoinHostPort(host, strconv.Itoa(port))
	}
	return host
}

func parseVLess(raw string) (Node, error) {
	l, err := parseLinkParts(raw)
	if err != nil {
		return Node{}, fmt.Errorf("vless: %v", err)
	}
	if l.host == "" {
		return Node{}, errors.New("vless: missing server")
	}
	port := l.port
	if port == 0 {
		port = 443
	}
	ob := baseOutbound("vless", l.host, port)
	ob["uuid"] = l.userinfo
	if flow := l.query.Get("flow"); flow != "" {
		ob["flow"] = flow
	}
	if enc := l.query.Get("encryption"); enc != "" && enc != "none" {
		ob["encryption"] = enc
	}
	if pe := l.query.Get("packetEncoding"); pe != "" {
		ob["packet_encoding"] = pe
	}
	if sec := l.query.Get("security"); sec == "tls" || sec == "reality" {
		sni := l.query.Get("sni")
		if sni == "" {
			sni = l.host
		}
		var reality map[string]any
		if sec == "reality" {
			reality = map[string]any{"enabled": true}
			if pk := l.query.Get("pbk"); pk != "" {
				reality["public_key"] = pk
			}
			if sid := l.query.Get("sid"); sid != "" {
				reality["short_id"] = sid
			}
		}
		insecure := truthy(l.query.Get("allowInsecure")) || truthy(l.query.Get("insecure"))
		ob["tls"] = tlsBlock(sni, insecure, csv(l.query.Get("alpn")), l.query.Get("fp"), reality)
	}
	if tr := buildTransport(l.query.Get("type"), l.query.Get("path"), l.query.Get("host"), l.query.Get("serviceName")); tr != nil {
		ob["transport"] = tr
	}
	return Node{Name: displayName(l.fragment, l.host, port), Protocol: "vless", Outbound: ob, Raw: raw}, nil
}

func parseVMess(raw string) (Node, error) {
	payload := raw[len("vmess://"):]
	var cfg map[string]any
	if err := json.Unmarshal([]byte(decodeBase64Tolerant(payload)), &cfg); err != nil {
		return Node{}, errors.New("vmess: invalid base64 JSON payload")
	}
	add := strVal(cfg["add"])
	if add == "" {
		return Node{}, errors.New("vmess: missing server")
	}
	port := intVal(cfg["port"], 443)
	ob := baseOutbound("vmess", add, port)
	ob["uuid"] = strVal(cfg["id"])
	sec := strVal(cfg["scy"])
	if sec == "" {
		sec = "auto"
	}
	ob["security"] = sec
	if aid := intVal(cfg["aid"], 0); aid != 0 {
		ob["alter_id"] = aid
	}
	netw := strVal(cfg["net"])
	if strings.EqualFold(strVal(cfg["tls"]), "tls") {
		sni := strVal(cfg["sni"])
		if sni == "" {
			sni = add
		}
		ob["tls"] = tlsBlock(sni, false, csv(strVal(cfg["alpn"])), strVal(cfg["fp"]), nil)
	}
	switch netw {
	case "ws", "http", "h2":
		ob["transport"] = buildTransport(netw, strVal(cfg["path"]), strVal(cfg["host"]), "")
	case "grpc":
		ob["transport"] = buildTransport("grpc", "", "", strVal(cfg["path"]))
	case "", "tcp":
	default:
		ob["transport"] = buildTransport(netw, strVal(cfg["path"]), strVal(cfg["host"]), "")
	}
	name := strVal(cfg["ps"])
	if name == "" {
		name = net.JoinHostPort(add, strconv.Itoa(port))
	}
	return Node{Name: name, Protocol: "vmess", Outbound: ob, Raw: raw}, nil
}

func parseTrojan(raw string) (Node, error) {
	l, err := parseLinkParts(raw)
	if err != nil {
		return Node{}, fmt.Errorf("trojan: %v", err)
	}
	if l.host == "" {
		return Node{}, errors.New("trojan: missing server")
	}
	port := l.port
	if port == 0 {
		port = 443
	}
	ob := baseOutbound("trojan", l.host, port)
	ob["password"] = l.userinfo
	sni := l.query.Get("sni")
	if sni == "" {
		sni = l.query.Get("host")
	}
	if sni == "" {
		sni = l.host
	}
	insecure := truthy(l.query.Get("allowInsecure")) || truthy(l.query.Get("insecure"))
	ob["tls"] = tlsBlock(sni, insecure, csv(l.query.Get("alpn")), l.query.Get("fp"), nil)
	switch typ := l.query.Get("type"); typ {
	case "ws":
		ob["transport"] = buildTransport("ws", l.query.Get("path"), l.query.Get("host"), "")
	case "grpc":
		ob["transport"] = buildTransport("grpc", "", "", l.query.Get("serviceName"))
	}
	return Node{Name: displayName(l.fragment, l.host, port), Protocol: "trojan", Outbound: ob, Raw: raw}, nil
}

func parseSS(raw string) (Node, error) {
	body := raw[len("ss://"):]
	fragment := ""
	if i := strings.IndexByte(body, '#'); i >= 0 {
		fragment = unescape(body[i+1:])
		body = body[:i]
	}
	if i := strings.IndexByte(body, '?'); i >= 0 {
		q, err := url.ParseQuery(body[i+1:])
		if err == nil && q.Get("plugin") != "" {
			return Node{}, errors.New("ss: unsupported shadowsocks plugin")
		}
		body = body[:i]
	}

	var method, password, hostport string
	if at := strings.LastIndexByte(body, '@'); at >= 0 {
		userinfo := body[:at]
		hostport = body[at+1:]
		decoded := decodeBase64Tolerant(userinfo)
		if strings.Contains(decoded, ":") {
			method, password = cutPair(decoded)
		} else {
			var ok bool
			method, password, ok = strings.Cut(userinfo, ":")
			if !ok {
				return Node{}, errors.New("ss: invalid userinfo")
			}
		}
	} else {
		decoded := decodeBase64Tolerant(body)
		at := strings.LastIndexByte(decoded, '@')
		if at < 0 {
			return Node{}, errors.New("ss: invalid link")
		}
		var ok bool
		method, password, ok = strings.Cut(decoded[:at], ":")
		if !ok {
			return Node{}, errors.New("ss: invalid userinfo")
		}
		hostport = decoded[at+1:]
	}
	host, portStr, err := splitHostPort(hostport)
	if err != nil {
		return Node{}, fmt.Errorf("ss: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 {
		return Node{}, errors.New("ss: missing or invalid port")
	}
	ob := baseOutbound("shadowsocks", host, port)
	ob["method"] = method
	ob["password"] = password
	return Node{Name: displayName(fragment, host, port), Protocol: "shadowsocks", Outbound: ob, Raw: raw}, nil
}

func cutPair(s string) (string, string) {
	a, b, _ := strings.Cut(s, ":")
	return a, b
}

// portList normalises "443,8443-8500" into sing-box server_ports entries.
func portList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, strings.ReplaceAll(part, "-", ":"))
	}
	return out
}

func parseHysteria2(raw string) (Node, error) {
	l, err := parseLinkParts(raw)
	if err != nil {
		return Node{}, fmt.Errorf("hysteria2: %v", err)
	}
	if l.host == "" {
		return Node{}, errors.New("hysteria2: missing server")
	}
	port := l.port
	ports := l.query.Get("mport")
	if ports == "" && l.portStr != "" && port == 0 {
		ports = l.portStr
	}
	if port == 0 && ports != "" {
		first := strings.TrimSpace(strings.Split(ports, ",")[0])
		if n, err := strconv.Atoi(strings.SplitN(first, "-", 2)[0]); err == nil {
			port = n
		}
	}
	if port == 0 {
		port = 443
	}
	ob := baseOutbound("hysteria2", l.host, port)
	ob["password"] = l.userinfo
	sni := l.query.Get("sni")
	if sni == "" {
		sni = l.host
	}
	insecure := truthy(l.query.Get("insecure")) || truthy(l.query.Get("allowInsecure"))
	ob["tls"] = tlsBlock(sni, insecure, csv(l.query.Get("alpn")), "", nil)
	if obfs := l.query.Get("obfs"); obfs != "" {
		o := map[string]any{"type": obfs}
		if p := l.query.Get("obfs-password"); p != "" {
			o["password"] = p
		}
		ob["obfs"] = o
	}
	if up := l.query.Get("up"); up != "" {
		if n, err := strconv.Atoi(up); err == nil {
			ob["up_mbps"] = n
		}
	}
	if down := l.query.Get("down"); down != "" {
		if n, err := strconv.Atoi(down); err == nil {
			ob["down_mbps"] = n
		}
	}
	if ports != "" {
		ob["server_ports"] = portList(ports)
	}
	return Node{Name: displayName(l.fragment, l.host, port), Protocol: "hysteria2", Outbound: ob, Raw: raw}, nil
}

func parseTUIC(raw string) (Node, error) {
	l, err := parseLinkParts(raw)
	if err != nil {
		return Node{}, fmt.Errorf("tuic: %v", err)
	}
	if l.host == "" {
		return Node{}, errors.New("tuic: missing server")
	}
	port := l.port
	if port == 0 {
		port = 443
	}
	ob := baseOutbound("tuic", l.host, port)
	uuid, password, _ := strings.Cut(l.userinfo, ":")
	ob["uuid"] = uuid
	ob["password"] = password
	for _, key := range []string{"congestion_control", "congestion-controller"} {
		if v := l.query.Get(key); v != "" {
			ob["congestion_control"] = v
			break
		}
	}
	if v := l.query.Get("udp_relay_mode"); v != "" {
		ob["udp_relay_mode"] = v
	}
	sni := l.query.Get("sni")
	if sni == "" {
		sni = l.host
	}
	insecure := truthy(l.query.Get("allow_insecure")) || truthy(l.query.Get("insecure"))
	ob["tls"] = tlsBlock(sni, insecure, csv(l.query.Get("alpn")), "", nil)
	return Node{Name: displayName(l.fragment, l.host, port), Protocol: "tuic", Outbound: ob, Raw: raw}, nil
}

func parseSocksHTTP(raw, typ, _ string) (Node, error) {
	body := raw[strings.Index(raw, "://")+3:]
	fragment := ""
	if i := strings.IndexByte(body, '#'); i >= 0 {
		fragment = unescape(body[i+1:])
		body = body[:i]
	}
	if i := strings.IndexByte(body, '?'); i >= 0 {
		body = body[:i]
	}
	if !strings.Contains(body, "@") {
		if dec := decodeBase64Tolerant(body); dec != body && strings.Contains(dec, "@") {
			body = dec
		}
	}
	var userinfo, hostport string
	if at := strings.LastIndexByte(body, '@'); at >= 0 {
		userinfo, hostport = body[:at], body[at+1:]
	} else {
		hostport = body
	}
	host, portStr, err := splitHostPort(hostport)
	if err != nil {
		return Node{}, fmt.Errorf("%s: %v", typ, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 {
		return Node{}, fmt.Errorf("%s: missing or invalid port", typ)
	}
	ob := baseOutbound(typ, host, port)
	if userinfo != "" {
		user, pass, _ := strings.Cut(userinfo, ":")
		if user != "" {
			ob["username"] = user
		}
		if pass != "" {
			ob["password"] = pass
		}
	}
	if typ == "socks" {
		ob["version"] = "5"
	}
	return Node{Name: displayName(fragment, host, port), Protocol: typ, Outbound: ob, Raw: raw}, nil
}
