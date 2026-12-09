package tui

import (
	"strings"
	"testing"

	"forkbox/internal/api"
)

// groupsToleranceModel is the Settings > Groups page over an active profile
// with one fastest group.
func groupsToleranceModel(t *testing.T) (*Model, *Fake) {
	t.Helper()
	f := &Fake{}
	f.Set.Status = api.Status{State: "running", Core: "sing-box-lx", CoreVersion: "1.14.7", ActiveProfile: "work", Mode: "tun"}
	f.Set.Groups = []api.Group{{Tag: "proxy", Strategy: "fastest", Outbounds: []string{"proxy-auto", "nl-1"}, Selected: "nl-1", Balancer: true}}
	f.Set.Nodes = []api.Node{{Tag: "nl-1", Name: "Amsterdam", Protocol: "vless", Group: "proxy", Delay: 42, Alive: true}}
	f.Set.Doc = settingsDoc()
	m := flowModel(f)
	for _, msg := range []apiMsg{
		{key: "status", val: f.Set.Status},
		{key: "nodes", val: f.Set.Nodes},
		{key: "groups", val: f.Set.Groups},
	} {
		flowUpdate(m, msg)
	}
	m.openSettingsPage(settingsGroups)
	return m, f
}

func TestGroupTolerancePlusSavesProfile(t *testing.T) {
	m, f := groupsToleranceModel(t)
	// The live group tolerance starts at 0; "+" raises it by 25 ms.
	msg := runCmd(flowUpdate(m, flowKey("+")))
	flowUpdate(m, msg)
	if !f.Called("SaveProfile:work") {
		t.Fatalf("SaveProfile not called, calls: %v", f.Calls)
	}
	if len(f.Saved) != 1 {
		t.Fatalf("saved docs = %d, want 1", len(f.Saved))
	}
	if !strings.Contains(f.Saved[0].YAML, "\"tolerance\":25") {
		t.Fatalf("saved profile has no tolerance 25:\n%s", f.Saved[0].YAML)
	}
}

func TestGroupToleranceMinusFloorsAtZero(t *testing.T) {
	m, f := groupsToleranceModel(t)
	// "-" first floors at 0, a second "-" stays there.
	msg := runCmd(flowUpdate(m, flowKey("-")))
	flowUpdate(m, msg)
	msg = runCmd(flowUpdate(m, flowKey("-")))
	flowUpdate(m, msg)
	if len(f.Saved) != 2 {
		t.Fatalf("saved docs = %d, want 2", len(f.Saved))
	}
	if strings.Contains(f.Saved[1].YAML, "\"tolerance\":-") {
		t.Fatalf("tolerance went negative:\n%s", f.Saved[1].YAML)
	}
	// Tolerance 0 stays explicit: it means "hold until the node fails".
	if !strings.Contains(f.Saved[1].YAML, "\"tolerance\":0") {
		t.Fatalf("tolerance 0 must stay explicit:\n%s", f.Saved[1].YAML)
	}
}
