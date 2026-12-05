package subscription

import (
	"errors"
	"os"
	"testing"
)

func loadBody(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func findNode(nodes []Node, name string) *Node {
	for i := range nodes {
		if nodes[i].Name == name {
			return &nodes[i]
		}
	}
	return nil
}

func TestParseBodySingbox(t *testing.T) {
	nodes, warns, err := ParseBody(loadBody(t, "singbox.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || len(warns) != 0 {
		t.Fatalf("nodes=%d warnings=%v", len(nodes), warns)
	}
	ss := findNode(nodes, "ss1")
	if ss == nil || ss.Protocol != "shadowsocks" || ss.Outbound["method"] != "aes-256-gcm" {
		t.Fatalf("ss node: %+v", ss)
	}
	vl := findNode(nodes, "vless1")
	if vl == nil || vl.Protocol != "vless" || vl.Outbound["server_port"] != float64(443) {
		t.Fatalf("vless node: %+v", vl)
	}
}

func TestParseBodyClash(t *testing.T) {
	nodes, warns, err := ParseBody(loadBody(t, "clash.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 8 {
		t.Fatalf("nodes=%d, want 8", len(nodes))
	}
	if len(warns) != 2 {
		t.Fatalf("warnings=%v, want 2", warns)
	}
	checks := map[string]string{
		"C-SS": "shadowsocks", "C-VM": "vmess", "C-VL": "vless", "C-TJ": "trojan",
		"C-HY": "hysteria2", "C-TU": "tuic", "C-SO": "socks", "C-HT": "http",
	}
	for name, proto := range checks {
		n := findNode(nodes, name)
		if n == nil {
			t.Errorf("missing %s", name)
			continue
		}
		if n.Protocol != proto {
			t.Errorf("%s protocol %q, want %q", name, n.Protocol, proto)
		}
	}
	vm := findNode(nodes, "C-VM")
	if vm.Outbound["alter_id"] != 2 || vm.Outbound["transport"].(map[string]any)["path"] != "/ray" {
		t.Errorf("vmess clash conversion: %#v", vm.Outbound)
	}
	vl := findNode(nodes, "C-VL")
	if vl.Outbound["tls"].(map[string]any)["reality"].(map[string]any)["public_key"] != "PK" {
		t.Errorf("vless reality: %#v", vl.Outbound)
	}
	tj := findNode(nodes, "C-TJ")
	if tj.Outbound["transport"].(map[string]any)["service_name"] != "gs" {
		t.Errorf("trojan grpc: %#v", tj.Outbound)
	}
	hy := findNode(nodes, "C-HY")
	if hy.Outbound["up_mbps"] != 100 || hy.Outbound["obfs"].(map[string]any)["password"] != "op" {
		t.Errorf("hysteria2 clash conversion: %#v", hy.Outbound)
	}
	tu := findNode(nodes, "C-TU")
	if tu.Outbound["congestion_control"] != "bbr" || tu.Outbound["udp_relay_mode"] != "native" {
		t.Errorf("tuic clash conversion: %#v", tu.Outbound)
	}
}

func TestParseBodyXray(t *testing.T) {
	nodes, warns, err := ParseBody(loadBody(t, "xray.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 3 || len(warns) != 0 {
		t.Fatalf("nodes=%d warnings=%v", len(nodes), warns)
	}
	vl := findNode(nodes, "X-VL")
	if vl == nil {
		t.Fatal("missing X-VL")
	}
	if vl.Outbound["uuid"] != "11111111-1111-1111-1111-111111111111" || vl.Outbound["flow"] != "xtls-rprx-vision" {
		t.Errorf("xray vless: %#v", vl.Outbound)
	}
	tls, _ := vl.Outbound["tls"].(map[string]any)
	if tls["server_name"] != "s.example.com" || tls["insecure"] != true {
		t.Errorf("xray tls: %#v", tls)
	}
	tr, _ := vl.Outbound["transport"].(map[string]any)
	if tr["type"] != "ws" || tr["path"] != "/xw" || tr["headers"].(map[string]any)["Host"] != "cdn.example.com" {
		t.Errorf("xray ws: %#v", tr)
	}
	tj := findNode(nodes, "X-TJ")
	if tj == nil || tj.Outbound["password"] != "tp" || tj.Outbound["transport"].(map[string]any)["service_name"] != "gsvc" {
		t.Errorf("xray trojan: %#v", tj)
	}
	ss := findNode(nodes, "X-SS")
	if ss == nil || ss.Outbound["method"] != "aes-256-gcm" {
		t.Errorf("xray ss: %#v", ss)
	}
}

func TestParseBodyRawAndBase64(t *testing.T) {
	nodes, warns, err := ParseBody(loadBody(t, "raw.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || len(warns) != 1 {
		t.Fatalf("raw: nodes=%d warnings=%v", len(nodes), warns)
	}
	nodes, warns, err = ParseBody(loadBody(t, "base64.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || len(warns) != 0 {
		t.Fatalf("base64: nodes=%d warnings=%v", len(nodes), warns)
	}
	if nodes[0].Name != "B1" || nodes[1].Name != "B2" {
		t.Fatalf("base64 names: %q %q", nodes[0].Name, nodes[1].Name)
	}
}

func TestParseBodyNoNodes(t *testing.T) {
	for _, body := range []string{"", "   \n", "garbage", "{}", `{"outbounds":[]}`} {
		if _, _, err := ParseBody([]byte(body)); !errors.Is(err, ErrNoNodes) {
			t.Errorf("%q: err=%v, want ErrNoNodes", body, err)
		}
	}
}
