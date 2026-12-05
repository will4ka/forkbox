package daemon

import (
	"testing"

	"forklient/internal/core/clash"
)

// The fastest strategy renders as selector -> tag-auto -> node: the selected
// node must be reported through the intermediate outbound.
func TestResolveSelected(t *testing.T) {
	proxies := map[string]clash.Proxy{
		"proxy":      {Now: "proxy-auto"},
		"proxy-auto": {Now: "n1"},
		"n1":         {},
	}
	if got := resolveSelected(proxies["proxy"].Now, proxies); got != "n1" {
		t.Fatalf("selected = %q, want n1", got)
	}
	loop := map[string]clash.Proxy{"a": {Now: "b"}, "b": {Now: "a"}}
	if got := resolveSelected("a", loop); got != "a" && got != "b" {
		t.Fatalf("loop must terminate, got %q", got)
	}
	if got := resolveSelected("missing", proxies); got != "missing" {
		t.Fatalf("unknown tag = %q", got)
	}
}
