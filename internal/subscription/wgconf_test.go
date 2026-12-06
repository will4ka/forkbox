package subscription

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

const (
	wgPriv = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	wgPub  = "xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg="
	wgPSK  = "N9s3dQ0h5m2S3l4kP7vR8wX1yZ6aB5cD4eF3gH2iJ1k="
)

const wgConfText = `[Interface]
Address = 10.0.0.2/32, fd00::2/128
PrivateKey = ` + wgPriv + `
DNS = 1.1.1.1
MTU = 1420
ListenPort = 51820

# NL-Amsterdam
[Peer]
PublicKey = ` + wgPub + `
PresharedKey = ` + wgPSK + `
AllowedIPs = 0.0.0.0/0, ::/0
Endpoint = 198.51.100.7:51820
PersistentKeepalive = 25
`

func wgExpected(addr string, addresses []string) map[string]any {
	return map[string]any{
		"type":        "wireguard",
		"tag":         "",
		"address":     addresses,
		"private_key": wgPriv,
		"mtu":         1420,
		"peers": []any{map[string]any{
			"address":        addr,
			"public_key":     wgPub,
			"pre_shared_key": wgPSK,
			"allowed_ips":    []string{"0.0.0.0/0", "::/0"},
		}},
	}
}

func TestParseWGConf(t *testing.T) {
	n, err := ParseWGConf(wgConfText)
	if err != nil {
		t.Fatalf("ParseWGConf: %v", err)
	}
	if n.Protocol != "wireguard" {
		t.Errorf("protocol = %q, want wireguard", n.Protocol)
	}
	if n.Name != "NL-Amsterdam" {
		t.Errorf("name = %q, want NL-Amsterdam", n.Name)
	}
	if n.Raw != strings.TrimRight(wgConfText, "\n") {
		t.Errorf("raw not preserved: %q", n.Raw)
	}
	want := wgExpected("198.51.100.7:51820", []string{"10.0.0.2/32", "fd00::2/128"})
	want[NodeDNSKey] = []string{"1.1.1.1"}
	want["peers"].([]any)[0].(map[string]any)["persistent_keepalive_interval"] = 25
	if !reflect.DeepEqual(n.Outbound, want) {
		t.Errorf("outbound mismatch\n got: %#v\nwant: %#v", n.Outbound, want)
	}
	// The DNS line rides under its own key for the renderer, never as "dns"
	// the core does not know.
	if _, ok := n.Outbound["dns"]; ok {
		t.Error("dns must not be included")
	}
	peers := n.Outbound["peers"].([]any)
	peer := peers[0].(map[string]any)
	if _, ok := peer["persistent_keepalive"]; ok {
		t.Error("persistent_keepalive must not be included")
	}
	if _, ok := n.Outbound["listen_port"]; ok {
		t.Error("listen_port must not be included")
	}
}

func TestParseWGConfAWG(t *testing.T) {
	text := `[Interface]
Address = 10.8.0.2/32
PrivateKey = ` + wgPriv + `
Jc = 4
Jmin = 40
Jmax = 70
S1 = 15
S2 = 20
H1 = 1234567
H2 = 2345678
H3 = 3456789
H4 = 4567890

[Peer]
PublicKey = ` + wgPub + `
AllowedIPs = 0.0.0.0/0
Endpoint = vpn.example.com:51820
`
	n, err := ParseWGConf(text)
	if err != nil {
		t.Fatalf("ParseWGConf: %v", err)
	}
	want := map[string]any{
		"jc": 4, "jmin": 40, "jmax": 70,
		"s1": 15, "s2": 20,
		"h1": 1234567, "h2": 2345678, "h3": 3456789, "h4": 4567890,
	}
	for k, v := range want {
		got, ok := n.Outbound[k]
		if !ok {
			t.Fatalf("missing %s", k)
		}
		if !reflect.DeepEqual(got, v) {
			t.Errorf("%s = %#v, want %#v", k, got, v)
		}
	}
	peers := n.Outbound["peers"].([]any)
	if addr := peers[0].(map[string]any)["address"]; addr != "vpn.example.com:51820" {
		t.Errorf("endpoint = %v", addr)
	}
}

func TestParseWGConfIPv6Endpoint(t *testing.T) {
	text := `[Interface]
Address = 10.0.0.2/32
PrivateKey = ` + wgPriv + `

[Peer]
PublicKey = ` + wgPub + `
AllowedIPs = ::/0
Endpoint = [2001:db8::1]:51820
`
	n, err := ParseWGConf(text)
	if err != nil {
		t.Fatalf("ParseWGConf: %v", err)
	}
	peers := n.Outbound["peers"].([]any)
	got := peers[0].(map[string]any)["address"]
	if got != "2001:db8::1:51820" {
		t.Errorf("peer address = %q, want 2001:db8::1:51820", got)
	}
	if n.Name != "2001:db8::1:51820" {
		t.Errorf("name = %q", n.Name)
	}
}

func TestParseWGConfErrors(t *testing.T) {
	text := `[Interface]
Address = 10.0.0.2/32
PrivateKey = ` + wgPriv + `

[Peer]
AllowedIPs = 0.0.0.0/0
Endpoint = 198.51.100.7:51820
`
	_, err := ParseWGConf(text)
	if err == nil {
		t.Fatal("expected error for missing PublicKey")
	}
	if !strings.Contains(err.Error(), "missing PublicKey") {
		t.Errorf("error = %q, want missing PublicKey", err)
	}
	if strings.Contains(err.Error(), wgPriv) {
		t.Errorf("error leaks private key: %q", err)
	}

	// Structure is checked before fields: no [Peer] section wins over a
	// missing Address, and the private key never reaches the message.
	if _, err := ParseWGConf("[Interface]\nPrivateKey = " + wgPriv + "\n"); err == nil ||
		!strings.Contains(err.Error(), "missing [Peer] section") {
		t.Errorf("no peer error = %v", err)
	}
	if _, err := ParseWGConf("[Interface]\nPrivateKey = " + wgPriv + "\n[Peer]\nPublicKey = " + wgPub +
		"\nEndpoint = h:1\n"); err == nil || !strings.Contains(err.Error(), "missing Address") {
		t.Errorf("missing Address error = %v", err)
	}

	// A second [Peer] in the same config is ambiguous, a second [Interface]
	// is a second config: both are refused, never silently merged.
	twoPeers := "[Interface]\nAddress = 10.0.0.2/32\nPrivateKey = " + wgPriv + "\n[Peer]\nPublicKey = " + wgPub +
		"\nEndpoint = h:1\n[Peer]\nPublicKey = " + wgPub + "\nEndpoint = h:2\n"
	if _, err := ParseWGConf(twoPeers); err == nil || !strings.Contains(err.Error(), "multiple [Peer]") {
		t.Errorf("multiple peers error = %v", err)
	}
	if _, err := ParseWGConf(text + "\n" + text); err == nil || !strings.Contains(err.Error(), "multiple configs") {
		t.Errorf("multiple configs error = %v", err)
	}
}

func TestParseWireGuardURI(t *testing.T) {
	confNode, err := ParseWGConf(wgConfText)
	if err != nil {
		t.Fatalf("ParseWGConf: %v", err)
	}
	raw := "wireguard://" + url.QueryEscape(wgPriv) + "@198.51.100.7:51820" +
		"?publickey=" + url.QueryEscape(wgPub) +
		"&presharedkey=" + url.QueryEscape(wgPSK) +
		"&address=10.0.0.2/32,fd00::2/128" +
		"&allowedips=0.0.0.0/0,::/0" +
		"&mtu=1420#NL-Amsterdam"
	n, err := ParseLink(raw)
	if err != nil {
		t.Fatalf("ParseLink: %v", err)
	}
	if n.Protocol != "wireguard" {
		t.Errorf("protocol = %q", n.Protocol)
	}
	if n.Name != "NL-Amsterdam" {
		t.Errorf("name = %q", n.Name)
	}
	if n.Raw != raw {
		t.Error("raw not preserved")
	}
	// The link carries no DNS line and no keepalive; everything else must
	// match the conf.
	delete(confNode.Outbound, NodeDNSKey)
	delete(confNode.Outbound["peers"].([]any)[0].(map[string]any), "persistent_keepalive_interval")
	if !reflect.DeepEqual(n.Outbound, confNode.Outbound) {
		t.Errorf("uri outbound != conf outbound\n uri: %#v\nconf: %#v", n.Outbound, confNode.Outbound)
	}

	// "wg" alias and reserved octets.
	n2, err := ParseLink("wg://" + wgPriv + "@198.51.100.7:51820?publickey=" + wgPub +
		"&address=10.0.0.2/32&reserved=1,2,3")
	if err != nil {
		t.Fatalf("ParseLink wg: %v", err)
	}
	peers := n2.Outbound["peers"].([]any)
	if got := peers[0].(map[string]any)["reserved"]; !reflect.DeepEqual(got, []int{1, 2, 3}) {
		t.Errorf("reserved = %#v", got)
	}
	if mtu := n2.Outbound["mtu"]; mtu != wgDefaultMTU {
		t.Errorf("default mtu = %v", mtu)
	}
}

func TestIsWGConf(t *testing.T) {
	if !IsWGConf(wgConfText) {
		t.Error("wg-quick config not detected")
	}
	if !IsWGConf("  [INTERFACE]  \nPrivateKey = x\n") {
		t.Error("case-insensitive header not detected")
	}
	if IsWGConf("vless://uuid@host:443#x") {
		t.Error("share link detected as wg conf")
	}
}

func TestWGConfBlocks(t *testing.T) {
	text := "junk before\n" + wgConfText + "\n" +
		"[Interface]\nAddress = 10.9.0.2/32\nPrivateKey = " + wgPriv + "\n\n" +
		"[Peer]\nPublicKey = " + wgPub + "\nEndpoint = 203.0.113.5:51820\n"
	blocks := WGConfBlocks(text)
	if len(blocks) != 2 {
		t.Fatalf("blocks = %d, want 2", len(blocks))
	}
	if !strings.HasPrefix(blocks[0], "[Interface]") || strings.Contains(blocks[0], "junk before") {
		t.Errorf("first block malformed: %q", blocks[0])
	}
	if !strings.EqualFold(strings.TrimSpace(strings.Split(blocks[1], "\n")[0]), "[interface]") {
		t.Errorf("second block malformed: %q", blocks[1])
	}
	if strings.HasSuffix(blocks[1], "\n") {
		t.Error("block keeps trailing newline")
	}
}

// The AmneziaWG options beyond the junk sizes travel to the endpoint: the
// header protection key verbatim, ranges as their upper bound, "on" as true.
func TestParseWGConfAWGExtras(t *testing.T) {
	conf := `[Interface]
PrivateKey = aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa=
Address = 10.8.1.7/32
Jc = 4
S3 = 12
S4 = 13
HeaderProtectionKey = wKQz3n8E1rTd5vYh0mJc7uBpXaLsN2oGfiD9RxyAk4U==
RejectAfterTime = 150-180
KeepaliveTimeout = 5-15
MaxHandshakeAttempts = 15-20
RandomTrailers = on
DisableCookies = on

[Peer]
PublicKey = aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa=
Endpoint = 1.2.3.4:51820
AllowedIPs = 0.0.0.0/0
`
	n, err := ParseWGConf(conf)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"s3": 12, "s4": 13,
		"header_protection_key": "wKQz3n8E1rTd5vYh0mJc7uBpXaLsN2oGfiD9RxyAk4U==",
		"reject_after_time":     180, "keepalive_timeout": 15, "max_handshake_attempts": 20,
		"random_trailers": true, "disable_cookies": true,
	}
	for k, v := range want {
		if n.Outbound[k] != v {
			t.Errorf("%s = %#v, want %#v", k, n.Outbound[k], v)
		}
	}
}
