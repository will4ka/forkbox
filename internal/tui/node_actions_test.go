package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"forkbox/internal/api"
)

// nodeActionsModel is a running core with two groups that share a node, one
// manual node and one node that only a subscription brings.
func nodeActionsModel(t *testing.T) (*Model, *Fake) {
	t.Helper()
	m, f := statusTabModel(t)
	f.Set.Groups = []api.Group{
		{Tag: "proxy", Strategy: "fastest", Outbounds: []string{"proxy-auto", "nl-1", "m1"}},
		{Tag: "second", Strategy: "select", Outbounds: []string{"nl-1", "m1"}},
	}
	f.Set.Nodes = []api.Node{
		{Tag: "nl-1", Name: "Amsterdam", Source: "sub:sub1", Protocol: "vless", Group: "proxy", Delay: 42, Alive: true},
		{Tag: "m1", Name: "Home", Source: "manual:Home", Protocol: "wireguard", Group: "proxy"},
	}
	flowUpdate(m, apiMsg{key: "nodes", val: f.Set.Nodes})
	flowUpdate(m, apiMsg{key: "groups", val: f.Set.Groups})
	return m, f
}

func rowByTag(t *testing.T, m *Model, group, tag string) int {
	t.Helper()
	for i, ref := range m.nodeIndex {
		if ref.Group == group && ref.Tag == tag {
			return i
		}
	}
	t.Fatalf("no row %s/%s in %+v", group, tag, m.nodeIndex)
	return -1
}

// TestDeleteManualNodeFlow: x asks first, y calls the API and refreshes.
func TestDeleteManualNodeFlow(t *testing.T) {
	m, f := nodeActionsModel(t)
	m.cursorNodes = rowByTag(t, m, "proxy", "m1")
	flowUpdate(m, flowKey("x"))
	if m.confirm == nil || m.confirm.kind != "delnode" || m.confirm.arg != "Home" {
		t.Fatalf("confirm = %+v, want delnode Home", m.confirm)
	}
	msg := runCmd(flowUpdate(m, flowKey("y")))
	if msg == nil {
		t.Fatal("y returned no command")
	}
	if !f.Called("DeleteNode:Home") {
		t.Fatalf("DeleteNode not called: %v", f.Calls)
	}
	execCmds(flowUpdate(m, msg))
	if !strings.Contains(m.infoText, "Home deleted") {
		t.Fatalf("info = %q, want a deletion message", m.infoText)
	}
	if !f.Called("Nodes") || !f.Called("Groups") {
		t.Fatalf("nodes and groups not refreshed: %v", f.Calls)
	}
}

// TestDeleteSubscriptionNodeRefused: x on a subscription node explains why it
// cannot be deleted and never calls the API.
func TestDeleteSubscriptionNodeRefused(t *testing.T) {
	m, f := nodeActionsModel(t)
	m.cursorNodes = rowByTag(t, m, "proxy", "nl-1")
	flowUpdate(m, flowKey("x"))
	if m.confirm != nil {
		t.Fatalf("confirmation armed for a subscription node: %+v", m.confirm)
	}
	if !strings.Contains(m.infoText, "subscription sub1") {
		t.Fatalf("info = %q, want the subscription explanation", m.infoText)
	}
	if f.Called("DeleteNode") {
		t.Fatalf("DeleteNode called: %v", f.Calls)
	}
}

// TestDeleteNodeErrorShown: a daemon refusal lands in the error line.
func TestDeleteNodeErrorShown(t *testing.T) {
	m, _ := nodeActionsModel(t)
	flowUpdate(m, apiMsg{key: "nodedel", val: "Home", err: errors.New("api: 404 not_found: manual node \"Home\" not found")})
	if !strings.Contains(m.errText, "not found") {
		t.Fatalf("error line = %q", m.errText)
	}
}

// TestSharedNodeShownUnderEveryGroup: membership comes from the group
// outbounds, so a node in two groups gets a row in both.
func TestSharedNodeShownUnderEveryGroup(t *testing.T) {
	m, _ := nodeActionsModel(t)
	if rowByTag(t, m, "proxy", "nl-1") < 0 || rowByTag(t, m, "second", "nl-1") < 0 {
		t.Fatalf("shared node not listed under both groups: %+v", m.nodeIndex)
	}
}

// TestSharedNodeSelectsMainGroup: enter on the row shown under the second
// group still selects the main proxy group.
func TestSharedNodeSelectsMainGroup(t *testing.T) {
	m, f := nodeActionsModel(t)
	m.cursorNodes = rowByTag(t, m, "second", "nl-1")
	flowUpdate(m, currentCmd(t, m, flowKey("enter")))
	if !f.Called("SelectNode:proxy:nl-1") {
		t.Fatalf("select calls: %v, want SelectNode:proxy:nl-1", f.Calls)
	}
}

// currentCmd runs a key and applies its single message.
func currentCmd(t *testing.T, m *Model, msg tea.Msg) tea.Msg {
	t.Helper()
	cmd := flowUpdate(m, msg)
	if cmd == nil {
		t.Fatal("key returned no command")
	}
	out := runCmd(cmd)
	flowUpdate(m, out)
	return out
}

// TestGroupDetailSelectsInOpenedGroup: enter inside the second group's detail
// selects in that group, not in the main one.
func TestGroupDetailSelectsInOpenedGroup(t *testing.T) {
	m, f := nodeActionsModel(t)
	m.tab = tabSettings
	m.settingsPage = settingsGroups
	m.cursorGroups = 1 // second
	flowUpdate(m, flowKey("enter"))
	if !m.groupDetail {
		t.Fatal("group detail not opened")
	}
	m.cursorDetail = 0 // detail rows are the group outbounds: nl-1, m1
	cmd := flowUpdate(m, flowKey("enter"))
	if cmd == nil {
		t.Fatal("enter in group detail returned no command")
	}
	flowUpdate(m, runCmd(cmd))
	if !f.Called("SelectNode:second:nl-1") {
		t.Fatalf("select calls: %v, want SelectNode:second:nl-1", f.Calls)
	}
}

// TestSelectErrorShown: the daemon's refusal is visible, with the group named.
func TestSelectErrorShown(t *testing.T) {
	m, _ := nodeActionsModel(t)
	err := api.Fail(api.CodeInvalid, nil, "node \"jp\" is not in group \"second\"")
	flowUpdate(m, apiMsg{key: "select", val: selectTarget{group: "second", tag: "jp"}, err: err})
	if !strings.Contains(m.errText, "cannot switch proxy") || !strings.Contains(m.errText, "not in group") {
		t.Fatalf("error line = %q, want the daemon message", m.errText)
	}
}
