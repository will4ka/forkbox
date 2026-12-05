package subscription

import (
	"reflect"
	"strings"
	"testing"
)

type linkCase struct {
	raw    string
	proto  string
	want   map[string]any
	absent []string
	err    bool
	secret string // must not appear in the error text
}

func lookup(m map[string]any, path string) (any, bool) {
	var cur any = m
	for _, part := range strings.Split(path, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = mm[part]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func TestParseLink(t *testing.T) {
	const (
		u1 = "11111111-1111-1111-1111-111111111111"
		u2 = "22222222-2222-2222-2222-222222222222"
	)
	cases := []linkCase{
		// vless
		{raw: "vless://" + u1 + "@a.example.com:443#A", proto: "vless", want: map[string]any{
			"uuid": u1, "server": "a.example.com", "server_port": 443, "tag": ""},
			absent: []string{"tls", "transport", "flow", "encryption"}},
		{raw: "vless://" + u1 + "@a.example.com#A", proto: "vless", want: map[string]any{"server_port": 443}},
		{raw: "vless://" + u1 + "@a.example.com:8443#A", proto: "vless", want: map[string]any{"server_port": 8443}},
		{raw: "vless://" + u1 + "@a.example.com:443?security=tls&sni=x.example.com#A", proto: "vless",
			want: map[string]any{"tls.enabled": true, "tls.server_name": "x.example.com"}},
		{raw: "vless://" + u1 + "@a.example.com:443?security=tls#A", proto: "vless",
			want: map[string]any{"tls.server_name": "a.example.com"}},
		{raw: "vless://" + u1 + "@a.example.com:443?security=reality&pbk=PK&sid=ab&sni=r.example.com#A", proto: "vless",
			want: map[string]any{"tls.enabled": true, "tls.reality.enabled": true, "tls.reality.public_key": "PK", "tls.reality.short_id": "ab"}},
		{raw: "vless://" + u1 + "@a.example.com:443?security=none&type=tcp#A", proto: "vless",
			absent: []string{"tls", "transport"}},
		{raw: "vless://" + u1 + "@a.example.com:443?security=tls&alpn=h2,http/1.1#A", proto: "vless",
			want: map[string]any{"tls.alpn": []string{"h2", "http/1.1"}}},
		{raw: "vless://" + u1 + "@a.example.com:443?security=tls&fp=chrome#A", proto: "vless",
			want: map[string]any{"tls.utls.enabled": true, "tls.utls.fingerprint": "chrome"}},
		{raw: "vless://" + u1 + "@a.example.com:443?security=tls&allowInsecure=1#A", proto: "vless",
			want: map[string]any{"tls.insecure": true}},
		{raw: "vless://" + u1 + "@a.example.com:443?security=tls&insecure=true#A", proto: "vless",
			want: map[string]any{"tls.insecure": true}},
		{raw: "vless://" + u1 + "@a.example.com:443?flow=xtls-rprx-vision#A", proto: "vless",
			want: map[string]any{"flow": "xtls-rprx-vision"}},
		{raw: "vless://" + u1 + "@a.example.com:443?packetEncoding=xudp#A", proto: "vless",
			want: map[string]any{"packet_encoding": "xudp"}},
		{raw: "vless://" + u1 + "@a.example.com:443?encryption=none#A", proto: "vless",
			absent: []string{"encryption"}},
		{raw: "vless://" + u1 + "@a.example.com:443?type=ws&path=%2Fws&host=cdn.example.com#A", proto: "vless",
			want: map[string]any{"transport.type": "ws", "transport.path": "/ws", "transport.headers.Host": "cdn.example.com"}},
		{raw: "vless://" + u1 + "@a.example.com:443?type=ws#A", proto: "vless",
			want: map[string]any{"transport.type": "ws", "transport.path": "/"}, absent: []string{"transport.headers"}},
		{raw: "vless://" + u1 + "@a.example.com:443?type=grpc&serviceName=svc#A", proto: "vless",
			want: map[string]any{"transport.type": "grpc", "transport.service_name": "svc"}},
		{raw: "vless://" + u1 + "@a.example.com:443?type=http&path=%2Fh&host=h.example.com#A", proto: "vless",
			want: map[string]any{"transport.type": "http", "transport.path": "/h"}},
		{raw: "vless://" + u1 + "@a.example.com:443?type=h2&path=%2Fh2#A", proto: "vless",
			want: map[string]any{"transport.type": "h2", "transport.path": "/h2"}},
		{raw: "vless://" + u1 + "@a.example.com:443?type=httpupgrade&path=%2Fu&host=u.example.com#A", proto: "vless",
			want: map[string]any{"transport.type": "httpupgrade", "transport.path": "/u"}},
		{raw: "vless://" + u1 + "@a.example.com:443?type=xhttp&path=%2Fx#A", proto: "vless",
			want: map[string]any{"transport.type": "xhttp", "transport.path": "/x"}},
		{raw: "vless://" + u1 + "@a.example.com:443?type=kcp#A", proto: "vless",
			want: map[string]any{"transport.type": "kcp"}},
		{raw: "vless://" + u1 + "@[2001:db8::1]:8443?security=tls#V6", proto: "vless",
			want: map[string]any{"server": "2001:db8::1", "server_port": 8443, "name": "V6"}},
		{raw: "vless://" + u1 + "@a.example.com:8443", proto: "vless",
			want: map[string]any{"name": "a.example.com:8443"}},
		{raw: "vless://" + u1 + "@a.example.com:443?security=tls#Node%20One", proto: "vless",
			want: map[string]any{"name": "Node One"}},
		// vmess
		{raw: "vmess://" + b64(`{"ps":"V1","add":"va.example.com","port":"443","id":"`+u1+`","aid":"0","scy":"auto","net":"tcp"}`),
			proto: "vmess", want: map[string]any{"server": "va.example.com", "server_port": 443, "uuid": u1,
				"security": "auto", "name": "V1"}, absent: []string{"alter_id", "tls", "transport"}},
		{raw: "vmess://" + b64(`{"ps":"V2","add":"vb.example.com","port":443,"id":"`+u2+`","aid":2,"scy":"aes-128-gcm","net":"ws","path":"/ray","host":"cdn.example.com","tls":"tls","sni":"s.example.com","fp":"chrome","alpn":"h2,http/1.1"}`),
			proto: "vmess", want: map[string]any{"alter_id": 2, "security": "aes-128-gcm", "tls.enabled": true,
				"tls.server_name": "s.example.com", "tls.utls.fingerprint": "chrome", "tls.alpn": []string{"h2", "http/1.1"},
				"transport.type": "ws", "transport.path": "/ray", "transport.headers.Host": "cdn.example.com"}},
		{raw: "vmess://" + b64(`{"ps":"V3","add":"vc.example.com","port":"8443","id":"`+u1+`","net":"grpc","path":"svc"}`),
			proto: "vmess", want: map[string]any{"transport.type": "grpc", "transport.service_name": "svc", "security": "auto"}},
		{raw: "vmess://" + b64(`not json`), err: true},
		{raw: "vmess://!!!!", err: true},
		// trojan
		{raw: "trojan://pass1@t.example.com:443?sni=s.example.com#T", proto: "trojan",
			want: map[string]any{"password": "pass1", "tls.enabled": true, "tls.server_name": "s.example.com"}},
		{raw: "trojan://pass1@t.example.com:443?host=h.example.com#T", proto: "trojan",
			want: map[string]any{"tls.server_name": "h.example.com"}},
		{raw: "trojan://pass1@t.example.com#T", proto: "trojan",
			want: map[string]any{"server_port": 443, "tls.server_name": "t.example.com"}},
		{raw: "trojan://pass1@t.example.com:443?type=ws&path=%2Ft&host=cdn.example.com#T", proto: "trojan",
			want: map[string]any{"transport.type": "ws", "transport.path": "/t", "transport.headers.Host": "cdn.example.com"}},
		{raw: "trojan://pass1@t.example.com:443?type=grpc&serviceName=gsvc#T", proto: "trojan",
			want: map[string]any{"transport.type": "grpc", "transport.service_name": "gsvc"}},
		// ss
		{raw: "ss://" + b64url("aes-256-gcm:sspw") + "@s.example.com:8388#S", proto: "shadowsocks",
			want: map[string]any{"method": "aes-256-gcm", "password": "sspw", "server": "s.example.com", "server_port": 8388}},
		{raw: "ss://" + b64("aes-128-gcm:pw2@s2.example.com:8389") + "#S2", proto: "shadowsocks",
			want: map[string]any{"method": "aes-128-gcm", "password": "pw2", "server_port": 8389}},
		{raw: "ss://chacha20-ietf-poly1305:pw3@s3.example.com:8390#S3", proto: "shadowsocks",
			want: map[string]any{"method": "chacha20-ietf-poly1305", "password": "pw3"}},
		{raw: "ss://" + b64url("2022-blake3-aes-256-gcm:key") + "@s4.example.com:8391#S4", proto: "shadowsocks",
			want: map[string]any{"method": "2022-blake3-aes-256-gcm", "password": "key"}},
		{raw: "ss://" + b64url("aes-256-gcm:pw@[2001:db8::2]:8392") + "#S6", proto: "shadowsocks",
			want: map[string]any{"server": "2001:db8::2", "server_port": 8392}},
		{raw: "ss://" + b64url("aes-256-gcm:LEAKME") + "@s.example.com:8388?plugin=v2ray-plugin#S",
			err: true, secret: "LEAKME"},
		{raw: "ss://" + b64url("aes-256-gcm:pw") + "@s.example.com#S", err: true},
		// hysteria2
		{raw: "hy2://pw@h.example.com:443#H", proto: "hysteria2",
			want: map[string]any{"password": "pw", "tls.enabled": true, "tls.server_name": "h.example.com"}},
		{raw: "hysteria2://pw@h.example.com:8443?sni=s.example.com#H2", proto: "hysteria2",
			want: map[string]any{"server_port": 8443, "tls.server_name": "s.example.com"}},
		{raw: "hy2://pw@h.example.com:443?obfs=salamander&obfs-password=op#H", proto: "hysteria2",
			want: map[string]any{"obfs.type": "salamander", "obfs.password": "op"}},
		{raw: "hy2://pw@h.example.com:443?up=100&down=200#H", proto: "hysteria2",
			want: map[string]any{"up_mbps": 100, "down_mbps": 200}},
		{raw: "hy2://pw@h.example.com:443?mport=20000-30000,40000#H", proto: "hysteria2",
			want: map[string]any{"server_ports": []string{"20000:30000", "40000"}}},
		{raw: "hy2://pw@h.example.com:443,8443-8500#H", proto: "hysteria2",
			want: map[string]any{"server_port": 443, "server_ports": []string{"443", "8443:8500"}}},
		{raw: "hy2://pw@h.example.com:443?insecure=1#H", proto: "hysteria2",
			want: map[string]any{"tls.insecure": true}},
		// tuic
		{raw: "tuic://" + u1 + ":tp@t.example.com:443?congestion_control=bbr&udp_relay_mode=native#U", proto: "tuic",
			want: map[string]any{"uuid": u1, "password": "tp", "congestion_control": "bbr",
				"udp_relay_mode": "native", "tls.enabled": true}},
		{raw: "tuic://" + u1 + ":tp@t.example.com:443?alpn=h3,spdy/3.1&sni=s.example.com#U", proto: "tuic",
			want: map[string]any{"tls.alpn": []string{"h3", "spdy/3.1"}, "tls.server_name": "s.example.com"}},
		// socks / http
		{raw: "socks5://user:pass@so.example.com:1080#SO", proto: "socks",
			want: map[string]any{"username": "user", "password": "pass", "version": "5"}},
		{raw: "socks://so.example.com:1080#SO2", proto: "socks",
			want: map[string]any{"version": "5"}, absent: []string{"username", "password"}},
		{raw: "socks5://" + b64("u:p@so.example.com:1081") + "#SO3", proto: "socks",
			want: map[string]any{"username": "u", "password": "p", "server_port": 1081}},
		{raw: "http://user:pass@pr.example.com:8080#P", proto: "http",
			want: map[string]any{"username": "user", "password": "pass"}},
		{raw: "http://pr.example.com:8080#P2", proto: "http",
			want: map[string]any{"server_port": 8080}, absent: []string{"username", "password"}},
		// errors without secrets
		{raw: "vless://" + u1 + "@:443#X", err: true},
		{raw: "trojan://SECRETPW@:443#X", err: true, secret: "SECRETPW"},
		{raw: "socks5://", err: true},
		{raw: "", err: true},
		{raw: "hysteria3://x@y:1#Z", err: true},
	}
	if len(cases) < 40 {
		t.Fatalf("need 40+ cases, have %d", len(cases))
	}
	for _, c := range cases {
		n, err := ParseLink(c.raw)
		if c.err {
			if err == nil {
				t.Errorf("%q: expected error", c.raw)
				continue
			}
			if c.secret != "" && strings.Contains(err.Error(), c.secret) {
				t.Errorf("error leaks secret: %v", err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.raw, err)
			continue
		}
		if n.Protocol != c.proto {
			t.Errorf("%q: protocol %q, want %q", c.raw, n.Protocol, c.proto)
		}
		if n.Raw != c.raw {
			t.Errorf("%q: raw not preserved", c.raw)
		}
		for path, want := range c.want {
			got, ok := lookup(n.Outbound, path)
			if path == "name" {
				got, ok = n.Name, true
			}
			if !ok {
				t.Errorf("%q: missing %s", c.raw, path)
				continue
			}
			if intWant, isInt := want.(int); isInt {
				if g, isInt2 := got.(int); !isInt2 || g != intWant {
					t.Errorf("%q: %s = %v, want %d", c.raw, path, got, intWant)
				}
				continue
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%q: %s = %#v, want %#v", c.raw, path, got, want)
			}
		}
		for _, path := range c.absent {
			if _, ok := lookup(n.Outbound, path); ok {
				t.Errorf("%q: %s should be absent", c.raw, path)
			}
		}
	}
}

func b64(s string) string {
	return b64Std(s)
}

func b64url(s string) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	return encodeB64(s, alphabet)
}

func b64Std(s string) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	return encodeB64(s, alphabet)
}

// encodeB64 is a tiny encoder so tests do not depend on padding quirks.
func encodeB64(s, alphabet string) string {
	src := []byte(s)
	var out strings.Builder
	for i := 0; i < len(src); i += 3 {
		var n uint32
		rem := len(src) - i
		n = uint32(src[i]) << 16
		if rem > 1 {
			n |= uint32(src[i+1]) << 8
		}
		if rem > 2 {
			n |= uint32(src[i+2])
		}
		out.WriteByte(alphabet[(n>>18)&63])
		out.WriteByte(alphabet[(n>>12)&63])
		if rem > 1 {
			out.WriteByte(alphabet[(n>>6)&63])
		}
		if rem > 2 {
			out.WriteByte(alphabet[n&63])
		}
	}
	return out.String()
}
