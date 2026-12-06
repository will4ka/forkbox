package subscription

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// wgDefaultMTU matches the WireGuard default used by sing-box endpoints.
const wgDefaultMTU = 1280

// wgAWGKeys lists the AmneziaWG obfuscation keys as they appear in the
// endpoint outbound (lowercase) and their wg-quick spelling.
var wgAWGKeys = []struct{ key, conf string }{
	{"jc", "jc"},
	{"jmin", "jmin"},
	{"jmax", "jmax"},
	{"s1", "s1"},
	{"s2", "s2"},
	{"s3", "s3"},
	{"s4", "s4"},
	{"h1", "h1"},
	{"h2", "h2"},
	{"h3", "h3"},
	{"h4", "h4"},
}

// wgAWGNum and wgAWGBool are the AmneziaWG behaviour options the core takes
// as a number or a flag, by their wg-quick spelling.
var (
	wgAWGNum  = map[string]string{"rejectaftertime": "reject_after_time", "keepalivetimeout": "keepalive_timeout", "maxhandshakeattempts": "max_handshake_attempts"}
	wgAWGBool = map[string]string{"randomtrailers": "random_trailers", "disablecookies": "disable_cookies"}
)

// wgRangeMax reads a wg-quick value that is a number or a "lo-hi" range and
// returns the upper bound.
func wgRangeMax(s string) (int, bool) {
	if i := strings.IndexByte(s, '-'); i > 0 {
		s = s[i+1:]
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil && n > 0
}

// wgRangeMin is wgRangeMax for the lower bound.
func wgRangeMin(s string) (int, bool) {
	if i := strings.IndexByte(s, '-'); i > 0 {
		s = s[:i]
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil && n > 0
}

// nodeDNSKey is the outbound key the wg-quick parser fills with the
// [Interface] DNS line; the renderer moves it into the profile DNS and
// strips it before the core sees the config.
const NodeDNSKey = "dns_servers"

// IsWGConf reports whether text looks like a wg-quick config, i.e. contains a
// line that is exactly "[interface]" (case-insensitive, surrounding spaces
// ignored).
func IsWGConf(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "[interface]") {
			return true
		}
	}
	return false
}

// WGConfBlocks splits a text holding one or more wg-quick configs into the
// individual blocks. A block starts at every "[Interface]" line; text before
// the first such line is discarded. Blocks keep their original line layout
// with trailing blank lines trimmed.
func WGConfBlocks(text string) []string {
	var blocks []string
	var cur []string
	flush := func() {
		if len(cur) == 0 {
			return
		}
		for len(cur) > 0 && strings.TrimSpace(cur[len(cur)-1]) == "" {
			cur = cur[:len(cur)-1]
		}
		if len(cur) > 0 {
			blocks = append(blocks, strings.Join(cur, "\n"))
		}
		cur = nil
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "[interface]") {
			flush()
			cur = append(cur, line)
			continue
		}
		if cur != nil {
			cur = append(cur, line)
		}
	}
	flush()
	return blocks
}

// StripWGConfBlocks returns the lines of text that lie outside any wg-quick
// block, joined with newlines, so the caller can classify the rest line by
// line. Lines inside a block would otherwise be misread as garbage input.
func StripWGConfBlocks(text string) string {
	var rest []string
	inBlock := false
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "[interface]") {
			inBlock = true
			continue
		}
		if !inBlock {
			rest = append(rest, line)
		}
	}
	return strings.Join(rest, "\n")
}

// wgSection is one parsed [Interface] or [Peer] section of a wg-quick config.
type wgSection struct {
	name   string // "interface" or "peer", empty before any header
	values map[string]string
}

// ParseWGConf parses a single wg-quick config (one [Interface] plus exactly
// one [Peer]) into a wireguard endpoint node. DNS, ListenPort and
// PersistentKeepalive are intentionally ignored. Errors never echo key
// material.
func ParseWGConf(text string) (Node, error) {
	blocks := WGConfBlocks(text)
	if len(blocks) == 0 {
		return Node{}, errors.New("subscription: wg conf: no [Interface] section")
	}
	block := blocks[0]
	if len(blocks) > 1 {
		return Node{}, errors.New("subscription: wg conf: multiple configs")
	}

	var (
		iface, peer *wgSection
		peerLines   int
	)
	lines := strings.Split(block, "\n")
	peerHeader := -1
	for i, line := range lines {
		s := strings.TrimSpace(line)
		switch {
		case strings.EqualFold(s, "[interface]"):
			if iface != nil {
				return Node{}, errors.New("subscription: wg conf: duplicate [Interface] section")
			}
			iface = &wgSection{name: "interface", values: map[string]string{}}
		case strings.EqualFold(s, "[peer]"):
			if peer != nil {
				return Node{}, errors.New("subscription: wg conf: multiple [Peer] sections")
			}
			if peerHeader < 0 {
				peerHeader = i
			}
			peer = &wgSection{name: "peer", values: map[string]string{}}
			peerLines = 0
		case s == "" || strings.HasPrefix(s, "#") || strings.HasPrefix(s, ";"):
			continue
		case strings.HasPrefix(s, "["):
			// Unknown sections are ignored.
		default:
			key, val, ok := strings.Cut(s, "=")
			if !ok {
				continue
			}
			key = strings.ToLower(strings.TrimSpace(key))
			val = strings.TrimSpace(val)
			if in := wgInlineComment(val); in != "" {
				val = strings.TrimSpace(in)
			}
			if peer != nil {
				peer.values[key] = val
				peerLines++
			} else if iface != nil {
				iface.values[key] = val
			}
		}
	}
	if iface == nil {
		return Node{}, errors.New("subscription: wg conf: no [Interface] section")
	}
	if peer == nil {
		return Node{}, errors.New("subscription: wg conf: missing [Peer] section")
	}
	if peerLines == 0 {
		return Node{}, errors.New("subscription: wg conf: missing PublicKey")
	}

	priv := iface.values["privatekey"]
	if priv == "" {
		return Node{}, errors.New("subscription: wg conf: missing PrivateKey")
	}
	addresses := csv(iface.values["address"])
	if len(addresses) == 0 {
		return Node{}, errors.New("subscription: wg conf: missing Address")
	}
	pub := peer.values["publickey"]
	if pub == "" {
		return Node{}, errors.New("subscription: wg conf: missing PublicKey")
	}
	endpoint := wgEndpointAddr(peer.values["endpoint"])
	if endpoint == "" {
		return Node{}, errors.New("subscription: wg conf: missing Endpoint")
	}

	mtu := wgDefaultMTU
	if v := iface.values["mtu"]; v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			mtu = n
		}
	}

	awg := make(map[string]int, len(wgAWGKeys))
	for _, k := range wgAWGKeys {
		if v := iface.values[k.conf]; v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				awg[k.key] = n
			}
		}
	}

	allowed := csv(peer.values["allowedips"])
	if len(allowed) == 0 {
		allowed = []string{"0.0.0.0/0", "::/0"}
	}

	ob := wgOutbound(priv, addresses, endpoint, pub, peer.values["presharedkey"], nil, mtu, awg, allowed)
	// AmneziaWG extras the core takes verbatim; wg-quick ranges like
	// "150-180" are passed as their upper bound, "on" means true.
	// A keepalive range is kept at its lower bound: the core wants a number.
	if n, ok := wgRangeMin(peer.values["persistentkeepalive"]); ok {
		ob["peers"].([]any)[0].(map[string]any)["persistent_keepalive_interval"] = n
	}
	// The interface DNS line is kept for the renderer: a server that only
	// answers its own resolver gets that resolver routed through the tunnel.
	if dns := csv(iface.values["dns"]); len(dns) > 0 {
		ob[NodeDNSKey] = dns
	}
	if v := iface.values["headerprotectionkey"]; v != "" {
		ob["header_protection_key"] = v
	}
	for conf, key := range wgAWGNum {
		if n, ok := wgRangeMax(iface.values[conf]); ok {
			ob[key] = n
		}
	}
	for conf, key := range wgAWGBool {
		if v := strings.ToLower(iface.values[conf]); v == "on" || v == "yes" || v == "true" {
			ob[key] = true
		}
	}
	name := WGConfName(block, endpoint)
	if name == "" {
		name = endpoint
	}
	return Node{
		Name:     name,
		Protocol: "wireguard",
		Outbound: ob,
		Raw:      block,
	}, nil
}

// wgOutbound builds the sing-box wireguard endpoint object shared by the
// wg-quick and URI parsers.
func wgOutbound(priv string, addresses []string, endpoint, pub, psk string, reserved []int, mtu int, awg map[string]int, allowedIPs []string) map[string]any {
	peers := map[string]any{
		"address":    endpoint,
		"public_key": pub,
	}
	if psk != "" {
		peers["pre_shared_key"] = psk
	}
	if len(reserved) > 0 {
		peers["reserved"] = reserved
	}
	if len(allowedIPs) == 0 {
		allowedIPs = []string{"0.0.0.0/0", "::/0"}
	}
	peers["allowed_ips"] = allowedIPs
	ob := map[string]any{
		"type":        "wireguard",
		"tag":         "",
		"address":     addresses,
		"private_key": priv,
		"mtu":         mtu,
		"peers":       []any{peers},
	}
	for k, v := range awg {
		ob[k] = v
	}
	return ob
}

// wgEndpointAddr normalises "host:port" and "[v6]:port" to the bare
// "host:port" form sing-box peer addresses expect.
func wgEndpointAddr(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "[") {
		if end := strings.IndexByte(s, ']'); end > 0 {
			host := s[1:end]
			rest := strings.TrimSpace(s[end+1:])
			if strings.HasPrefix(rest, ":") {
				return host + rest
			}
			return host
		}
	}
	if _, _, err := net.SplitHostPort(s); err == nil {
		return s
	}
	// Unbracketed IPv6 without a port is kept verbatim.
	return s
}

// wgInlineComment returns a trailing "#..." comment body so values such as
// "Endpoint = h:51820 # main" parse cleanly.
func wgInlineComment(v string) string {
	if i := strings.IndexByte(v, '#'); i > 0 {
		return v[i+1:]
	}
	return ""
}

// WGConfName picks the display name for a wg-quick block: a comment such as
// "# NL-Amsterdam" directly before or after the [Peer] header, otherwise the
// endpoint. Comments mentioning "inactive" or empty comments are skipped.
func WGConfName(text, endpoint string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	peer := -1
	for i, line := range lines {
		if strings.EqualFold(strings.TrimSpace(line), "[peer]") {
			peer = i
			break
		}
	}
	if peer < 0 {
		return endpoint
	}
	for i := peer - 1; i >= 0; i-- {
		s := strings.TrimSpace(lines[i])
		if s == "" {
			continue
		}
		if n, ok := wgNameComment(s); ok {
			return n
		}
		break
	}
	for i := peer + 1; i < len(lines); i++ {
		s := strings.TrimSpace(lines[i])
		if s == "" {
			continue
		}
		if n, ok := wgNameComment(s); ok {
			return n
		}
		break
	}
	return endpoint
}

// wgNameComment returns the trimmed body of a plain "# name" comment line.
func wgNameComment(s string) (string, bool) {
	if !strings.HasPrefix(s, "#") {
		return "", false
	}
	name := strings.TrimSpace(s[1:])
	if name == "" || strings.Contains(strings.ToLower(name), "inactive") {
		return "", false
	}
	return name, true
}

// parseWireGuard parses a wireguard:// share link:
//
//	wireguard://<private_key>@host:port?publickey=..&presharedkey=..
//	&address=10.0.0.2/32,fd00::2/128&mtu=1280&reserved=1,2,3
//	&jc=..&jmin=..&jmax=..&s1=..&s2=..&h1=..#name
func parseWireGuard(raw string) (Node, error) {
	l, err := parseLinkParts(raw)
	if err != nil {
		return Node{}, fmt.Errorf("subscription: wireguard: %v", err)
	}
	priv := l.userinfo
	if priv == "" {
		priv = l.query.Get("privatekey")
	}
	if priv == "" {
		return Node{}, errors.New("subscription: wireguard: missing PrivateKey")
	}
	addresses := csv(l.query.Get("address"))
	if len(addresses) == 0 {
		for _, v := range l.query["address"] {
			addresses = append(addresses, csv(v)...)
		}
	}
	if len(addresses) == 0 {
		return Node{}, errors.New("subscription: wireguard: missing Address")
	}
	pub := firstQuery(l.query, "publickey", "public_key")
	if pub == "" {
		return Node{}, errors.New("subscription: wireguard: missing PublicKey")
	}
	portStr := l.portStr
	if portStr == "" && l.port > 0 {
		portStr = strconv.Itoa(l.port)
	}
	if l.host == "" || portStr == "" {
		return Node{}, errors.New("subscription: wireguard: missing Endpoint")
	}
	endpoint := wgEndpointAddr(net.JoinHostPort(l.host, portStr))
	psk := firstQuery(l.query, "presharedkey", "preshared_key")
	mtu := wgDefaultMTU
	if v := l.query.Get("mtu"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			mtu = n
		}
	}
	var reserved []int
	for _, part := range csv(l.query.Get("reserved")) {
		n, err := strconv.Atoi(part)
		if err != nil {
			return Node{}, errors.New("subscription: wireguard: invalid reserved")
		}
		reserved = append(reserved, n)
	}
	if len(reserved) > 0 && len(reserved) != 3 {
		return Node{}, errors.New("subscription: wireguard: reserved needs 3 octets")
	}
	awg := make(map[string]int, len(wgAWGKeys))
	for _, k := range wgAWGKeys {
		if v := l.query.Get(k.key); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				awg[k.key] = n
			}
		}
	}
	ob := wgOutbound(priv, addresses, endpoint, pub, psk, reserved, mtu, awg, csv(firstQuery(l.query, "allowedips", "allowed_ips")))
	name := l.fragment
	if name == "" {
		name = endpoint
	}
	return Node{Name: name, Protocol: "wireguard", Outbound: ob, Raw: raw}, nil
}

func firstQuery(q map[string][]string, keys ...string) string {
	for _, k := range keys {
		if v := q[k]; len(v) > 0 && v[0] != "" {
			return v[0]
		}
	}
	return ""
}
