package tui

import (
	"strings"
	"testing"

	"forklient/internal/api"
)

// statusTabModel is a running core with one proxy group whose selection rests
// on the group strategy, plus a node that belongs to no group.
func statusTabModel(t *testing.T) (*Model, *Fake) {
	t.Helper()
	f := &Fake{}
	f.Set.Status = api.Status{
		State:         "running",
		Core:          "sing-box-lx",
		CoreVersion:   "1.14.7",
		ActiveProfile: "default",
		Mode:          "tun",
	}
	f.Set.Groups = []api.Group{{
		Tag:       "proxy",
		Strategy:  "fastest",
		Outbounds: []string{"proxy-auto", "nl-1", "de-2"},
		Selected:  "proxy-auto",
	}}
	f.Set.Nodes = []api.Node{
		{Tag: "nl-1", Name: "Amsterdam", Protocol: "vless", Group: "proxy", Delay: 42, Alive: true},
		{Tag: "de-2", Name: "Frankfurt", Protocol: "vmess", Group: "proxy", Delay: 118, Alive: true},
		{Tag: "lonely", Name: "Orphan", Protocol: "trojan"},
	}
	m := flowModel(f)
	for _, msg := range []apiMsg{
		{key: "status", val: f.Set.Status},
		{key: "nodes", val: f.Set.Nodes},
		{key: "groups", val: f.Set.Groups},
	} {
		flowUpdate(m, msg)
	}
	return m, f
}

func TestStatusTabBalancerFirstAndSelected(t *testing.T) {
	m, _ := statusTabModel(t)

	if len(m.nodeIndex) != 4 {
		t.Fatalf("selectable rows = %d, want 4: %+v", len(m.nodeIndex), m.nodeIndex)
	}
	first := m.nodeIndex[0]
	if first.Kind != nodeRowBalancer || first.Group != "proxy" || first.Tag != "proxy-auto" {
		t.Fatalf("first row = %+v, want the proxy balancer", first)
	}
	var bal nodeEntry
	for _, e := range m.nodeEntries() {
		if e.Kind == nodeRowBalancer {
			bal = e
			break
		}
	}
	if bal.Name != "Balancer" || bal.Type != "fastest" || bal.Sel != "■" {
		t.Fatalf("balancer entry = %+v, want Balancer/fastest/selected", bal)
	}
	if bal.Delay != "42 ms" {
		t.Fatalf("balancer delay = %q, want the fastest member's 42 ms", bal.Delay)
	}
	view := m.View()
	if !strings.Contains(view, "Balancer") {
		t.Fatalf("view does not list the Balancer row:\n%s", view)
	}
}

func TestStatusTabEnterOnNodeSelectsIt(t *testing.T) {
	m, f := statusTabModel(t)
	// Row 1 is nl-1: the Balancer row sits at 0.
	m.cursorNodes = 1
	msg := runCmd(flowUpdate(m, flowKey("enter")))
	flowUpdate(m, msg)
	if !f.Called("SelectNode:proxy:nl-1") {
		t.Fatalf("SelectNode(proxy, nl-1) not called, calls: %v", f.Calls)
	}
}

func TestStatusTabEnterOnBalancerSelectsAuto(t *testing.T) {
	m, f := statusTabModel(t)
	m.cursorNodes = 0
	msg := runCmd(flowUpdate(m, flowKey("enter")))
	flowUpdate(m, msg)
	if !f.Called("SelectNode:proxy:proxy-auto") {
		t.Fatalf("SelectNode(proxy, proxy-auto) not called, calls: %v", f.Calls)
	}
}

func TestStatusTabBalancerKey(t *testing.T) {
	m, f := statusTabModel(t)
	m.cursorNodes = 2 // walk elsewhere first: b ignores the cursor
	msg := runCmd(flowUpdate(m, flowKey("b")))
	flowUpdate(m, msg)
	if !f.Called("SelectNode:proxy:proxy-auto") {
		t.Fatalf("b did not select the balancer, calls: %v", f.Calls)
	}
}

func TestStatusTabNodeWithoutGroupTellsTheUser(t *testing.T) {
	m, f := statusTabModel(t)
	m.cursorNodes = len(m.nodeIndex) - 1 // the ungrouped node
	ref := m.nodeIndex[m.cursorNodes]
	if ref.Kind != nodeRowProxy || ref.Group != "" {
		t.Fatalf("last row = %+v, want the ungrouped proxy", ref)
	}
	cmd := flowUpdate(m, flowKey("enter"))
	if cmd != nil {
		t.Fatalf("enter on an ungrouped node returned a command")
	}
	if f.Called("SelectNode") {
		t.Fatalf("SelectNode called for an ungrouped node: %v", f.Calls)
	}
	if !strings.Contains(m.infoText, "is not in a group") {
		t.Fatalf("info line = %q, want a not-in-a-group message", m.infoText)
	}
}

func TestStatusTabTitles(t *testing.T) {
	if tabCount != 8 {
		t.Fatalf("tabCount = %d, want 8", tabCount)
	}
	if len(tabTitles) != tabCount {
		t.Fatalf("tabTitles has %d entries, want %d", len(tabTitles), tabCount)
	}
	if tabTitles[0] != "Status" {
		t.Fatalf("tabTitles[0] = %q, want Status", tabTitles[0])
	}
	if tabTitles[tabCount-1] != "Routing" {
		t.Fatalf("tabTitles[last] = %q, want Routing", tabTitles[tabCount-1])
	}
}
