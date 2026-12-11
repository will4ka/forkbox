package singbox

import (
	"encoding/json"
	"strings"
	"testing"

	"forkbox/internal/core"
	"forkbox/internal/subscription"
)

// TestTunAddressFamilyFollowsDNSStrategy: ipv4_only DNS must remove the tun
// v6 address — apps with their own resolvers otherwise dial AAAA straight
// into the tun and v4-only proxy nodes reset those connections.
func TestTunAddressFamilyFollowsDNSStrategy(t *testing.T) {
	render := func(dnsStrategy string) map[string]any {
		p := baseProfile()
		p.DNS.Strategy = dnsStrategy
		cfg, _, err := adapterByName(t, CoreLX).Render(core.RenderInput{Profile: p, Nodes: []subscription.Node{vlessNode("a", "sub:work")}})
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Inbounds []map[string]any `json:"inbounds"`
		}
		if err := json.Unmarshal(cfg, &doc); err != nil {
			t.Fatal(err)
		}
		for _, in := range doc.Inbounds {
			if in["type"] == "tun" {
				return in
			}
		}
		t.Fatal("no tun inbound in the rendered config")
		return nil
	}

	tun := render("ipv4_only")
	addr, _ := tun["address"].([]any)
	for _, a := range addr {
		if v, _ := a.(string); strings.Contains(v, ":") {
			t.Fatalf("ipv4_only tun still carries a v6 address: %v", addr)
		}
	}
	if len(addr) == 0 {
		t.Fatal("ipv4_only tun lost all addresses")
	}

	tun = render("prefer_ipv4")
	addr, _ = tun["address"].([]any)
	if len(addr) != 2 {
		t.Fatalf("prefer_ipv4 tun addresses = %v, want v4+v6", addr)
	}
}
