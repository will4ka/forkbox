package tui

import (
	"encoding/base64"
	"testing"
)

func TestClassifyInput(t *testing.T) {
	body := base64.StdEncoding.EncodeToString([]byte(
		"socks5://127.0.0.1:1081#inline-a\nvless://b@127.0.0.1:443?security=tls#inline-b\n"))
	input := "  socks5://127.0.0.1:1080#manual  \n" +
		"https://example.com/sub?token=abc\n" +
		"http://user:pw@10.0.0.1:3128\n" + // http proxy node, not a subscription
		body + "\n" +
		"not a link\n"
	nodes, subs, skipped := classifyInput(input)
	if len(subs) != 1 || subs[0] != "https://example.com/sub?token=abc" {
		t.Fatalf("subs = %v", subs)
	}
	if len(nodes) != 4 {
		for i, n := range nodes {
			t.Logf("node %d: %s %s", i, n.Tag, n.Name)
		}
		t.Fatalf("nodes = %d, want 4 (manual, http proxy, 2 from the body)", len(nodes))
	}
	if skipped != 1 {
		t.Fatalf("skipped = %d, want 1", skipped)
	}
}

func TestClassifyLineHTTPDistinction(t *testing.T) {
	cases := map[string]sourceKind{
		"https://example.com/sub":   sourceSubURL,
		"https://example.com":       sourceSubURL,
		"http://u:p@1.2.3.4:8080":   sourceNodeLink,
		"socks5://127.0.0.1:1080#a": sourceNodeLink,
		"vless://x@h:1":             sourceNodeLink,
		"garbage":                   sourceSubBody,
	}
	for line, want := range cases {
		if got := classifyLine(line).kind; got != want {
			t.Errorf("%q: kind = %d, want %d", line, got, want)
		}
	}
}
