package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"forkbox/internal/api"
	"forkbox/internal/profile"
	"forkbox/internal/subscription"
)

// wgTestPriv/wgTestPub are throwaway keys: generated for the tests, never
// used anywhere.
const (
	wgTestPriv = "mPvoNxt1cuFcDCnnD4CpnBXT1uchVW8tX0SH/AdM8V0="
	wgTestPub  = "aDkVwy1e2jVl0q8bVmVm5bU5bWdY1b0m0M0o0="
)

// flowKey builds the key message for a name, for keys handled outside a form.
func flowKey(k string) tea.KeyMsg {
	switch k {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	case "space":
		return tea.KeyMsg{Type: tea.KeySpace}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

func flowUpdate(m *Model, msg tea.Msg) tea.Cmd {
	_, cmd := m.Update(msg)
	return cmd
}

func runCmd(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

// execCmds runs a batch one level deep: enough to execute the API commands
// without waiting on the info-clear timers inside their handlers.
func execCmds(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			if c != nil {
				_ = c()
			}
		}
	}
}

// TestAddSourcePasteWGConf pastes a wg-quick config into Add source as one
// bracketed paste (newlines inside): the form keeps it whole and the node is
// stored as a wireguard node named after the comment above [Peer].
func TestAddSourcePasteWGConf(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = settingsDoc()
	m := flowModel(f)
	m.tab = tabStatus
	flowUpdate(m, flowKey("n"))
	conf := "[Interface]\nPrivateKey = " + wgTestPriv + "\nAddress = 10.0.0.2/32\n\n# NL-Amsterdam\n[Peer]\nPublicKey = " + wgTestPub +
		"\nEndpoint = 198.51.100.7:51820\nAllowedIPs = 0.0.0.0/0"
	// Several links may be pasted together: a bare link goes in first, the
	// config arrives as its own bracketed paste.
	typeText(m, "vless://example#nl-1")
	flowUpdate(m, tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune(conf)})
	msg := runCmd(m.formKey("ctrl+s"))
	flowUpdate(m, msg)
	if len(f.Saved) != 1 {
		t.Fatalf("saved %d documents, want 1 (calls: %v)", len(f.Saved), f.Calls)
	}
	p, err := profile.Parse([]byte(f.Saved[0].YAML), "work", "saved")
	if err != nil {
		t.Fatalf("parse saved yaml: %v", err)
	}
	// The config is carved out first, so its node lands before the link;
	// both manual nodes join the group so each can be picked by hand.
	if len(p.Nodes) != 2 || p.Nodes[0].Name != "NL-Amsterdam" || p.Nodes[0].URI != strings.ReplaceAll(conf, "\n", "\n    ") &&
		!strings.Contains(p.Nodes[0].URI, "PrivateKey") {
		t.Fatalf("saved nodes = %+v", p.Nodes)
	}
	// The stored manual node must read back as the same wireguard endpoint.
	got, err := subscription.ParseSource(p.Nodes[0].URI)
	if err != nil || got.Outbound["type"] != "wireguard" || got.Name != "NL-Amsterdam" {
		t.Fatalf("stored conf does not parse back: %v %+v", err, got)
	}
	if len(p.Groups[0].Members) != 2 || p.Groups[0].Members[0] != "manual:NL-Amsterdam" || p.Groups[0].Members[1] != "manual:nl-1" {
		t.Fatalf("group members = %+v", p.Groups[0].Members)
	}
	if profile.AttachSource(p, "sub:s2") {
		t.Fatal("a group with members must not take another subscription")
	}
}

func typeText(m *Model, s string) {
	for _, r := range s {
		m.formKey(string(r))
	}
}

func countCalls(f *Fake, prefix string) int {
	n := 0
	for _, c := range f.Calls {
		if c == prefix || strings.HasPrefix(c, prefix+":") {
			n++
		}
	}
	return n
}

func settingsYAML() string {
	return `version: 1
name: work
description: test description
core: sing-box-lx
engine:
  mode: tun
  log_level: info
inbounds:
  tun:
    enabled: true
    mtu: 9000
    stack: mixed
    auto_route: true
  mixed:
    enabled: true
    port: 2080
  http:
    enabled: false
    port: 0
  socks:
    enabled: false
    port: 0
dns:
  strategy: prefer_ipv4
  servers:
    - type: https
      tag: proxy-dns
      server: 1.1.1.1
      server_port: 443
      detour: proxy
    - type: udp
      tag: direct-dns
      server: 8.8.8.8
      server_port: 53
groups:
  - tag: proxy
    strategy: fastest
routing:
  final: proxy
`
}

func settingsDoc() api.ProfileDoc {
	return api.ProfileDoc{
		Name: "work", YAML: settingsYAML(), Revision: "rev-1", ETag: "etag-1", Active: true,
	}
}

// openSettings drives the fetch command of the settings flow.
func openSettings(t *testing.T, m *Model) {
	t.Helper()
	msg := runCmd(flowUpdate(m, flowKey(",")))
	if msg == nil {
		t.Fatal("settings command returned no message")
	}
	flowUpdate(m, msg)
	if m.form == nil {
		t.Fatal("settings form not open")
	}
}

func flowModel(f *Fake) *Model {
	m := New(f, Options{PollEvery: time.Second, Now: fixedNow})
	m.width, m.height = 120, 40
	return m
}

func TestHelpToggle(t *testing.T) {
	f := &Fake{}
	m := flowModel(f)

	flowUpdate(m, flowKey("?"))
	if !m.help {
		t.Fatal("? did not open help")
	}
	flowUpdate(m, flowKey("n"))
	if m.confirm != nil {
		t.Fatalf("key a acted while help was open: %+v", m.confirm)
	}
	if f.Called("Apply") {
		t.Fatalf("apply ran while help was open: %v", f.Calls)
	}
	flowUpdate(m, flowKey("esc"))
	if m.help {
		t.Fatal("esc did not close help")
	}
}

func TestProfileCreateCloneDelete(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = settingsDoc()
	f.Set.Profiles = api.ProfilesList{
		Active: "work",
		Items: []api.ProfileSummary{
			{Name: "work", Core: "sing-box-lx", Active: true},
			{Name: "other", Core: "sing-box-lx"},
		},
	}
	m := flowModel(f)
	m.profiles = f.Set.Profiles
	m.tab = tabSettings
	m.settingsPage = settingsProfiles

	flowUpdate(m, flowKey("n"))
	if m.form == nil {
		t.Fatal("new profile form not open")
	}
	typeText(m, "test")
	msg := runCmd(m.formKey("ctrl+s"))
	flowUpdate(m, msg)
	if countCalls(f, "CreateProfile:test:") == 0 {
		t.Fatalf("CreateProfile not called, calls: %v", f.Calls)
	}
	if m.form == nil {
		t.Fatal("settings form for the created profile not open")
	}
	if !strings.Contains(m.form.title, "Settings: ") {
		t.Fatalf("form title = %q, want Settings", m.form.title)
	}
	m.formKey("esc")
	// esc on the inline Settings form goes back to Status; return to the
	// Profiles page for the clone.
	m.tab = tabSettings
	m.settingsPage = settingsProfiles

	flowUpdate(m, flowKey("c"))
	if m.form == nil {
		t.Fatal("clone form not open")
	}
	if got := m.form.value("Name"); got != "work-copy" {
		t.Fatalf("clone name = %q, want work-copy", got)
	}
	msg = runCmd(m.formKey("ctrl+s"))
	flowUpdate(m, msg)
	if !f.Called("CreateProfile:work-copy") {
		t.Fatalf("clone CreateProfile not called, calls: %v", f.Calls)
	}
	m.formKey("esc")
	// The cloned profile opens its inline Settings form; esc goes back to
	// Status, so return to the Profiles page before deleting.
	m.tab = tabSettings
	m.settingsPage = settingsProfiles

	flowUpdate(m, flowKey("j"))
	flowUpdate(m, flowKey("x"))
	if m.confirm == nil || !strings.Contains(m.confirm.text, "Delete profile other?") {
		t.Fatalf("delete confirmation = %+v", m.confirm)
	}
	msg = runCmd(flowUpdate(m, flowKey("y")))
	flowUpdate(m, msg)
	if !f.Called("DeleteProfile:other") {
		t.Fatalf("DeleteProfile not called, calls: %v", f.Calls)
	}

	before := countCalls(f, "DeleteProfile:")
	flowUpdate(m, flowKey("x"))
	flowUpdate(m, flowKey("n"))
	if got := countCalls(f, "DeleteProfile:"); got != before {
		t.Fatalf("DeleteProfile ran after n: %v", f.Calls)
	}
}

func TestSettingsSave(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = settingsDoc()
	f.Set.Cores = api.CoresList{Items: []api.CoreInfo{
		{Name: "sing-box-lx", Installed: []string{"1.14.7"}, Current: "1.14.7"},
	}}
	m := flowModel(f)
	openSettings(t, m)

	m.form.set("Mode", "proxy")
	m.form.set("DNS strategy", "ipv4_only")
	m.form.set("Mixed proxy port", "1234")

	msg := runCmd(flowUpdate(m, flowKey("ctrl+s")))
	if msg == nil {
		t.Fatal("save command returned no message")
	}
	flowUpdate(m, msg)

	if !f.Called("ValidateProfile") {
		t.Fatalf("ValidateProfile not called, calls: %v", f.Calls)
	}
	if len(f.Saved) != 1 {
		t.Fatalf("saved %d documents, want 1 (calls: %v)", len(f.Saved), f.Calls)
	}
	if f.Saved[0].IfMatch != "etag-1" {
		t.Fatalf("If-Match = %q, want etag-1", f.Saved[0].IfMatch)
	}
	p, err := profile.Parse([]byte(f.Saved[0].YAML), "work", "saved")
	if err != nil {
		t.Fatalf("parse saved yaml: %v", err)
	}
	if p.Engine.Mode != profile.ModeProxy {
		t.Fatalf("saved mode = %q, want proxy", p.Engine.Mode)
	}
	if p.Inbounds.Mixed.Port != 1234 || !p.Inbounds.Mixed.Enabled {
		t.Fatalf("saved mixed inbound = %+v, want port 1234 enabled", p.Inbounds.Mixed)
	}
	if p.DNS.Strategy != "ipv4_only" {
		t.Fatalf("saved dns strategy = %q, want ipv4_only", p.DNS.Strategy)
	}
	if m.form != nil {
		t.Fatal("form still open after a successful save")
	}
	if m.confirm == nil || m.confirm.kind != "apply" {
		t.Fatalf("apply confirmation = %+v", m.confirm)
	}
	if !strings.Contains(m.confirm.text, "Apply the saved profile now?") {
		t.Fatalf("confirmation text = %q", m.confirm.text)
	}

	runCmd(flowUpdate(m, flowKey("y")))
	if !f.Called("Apply") {
		t.Fatalf("Apply not called, calls: %v", f.Calls)
	}
}

func TestSettingsValidationAndConflict(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = settingsDoc()
	m := flowModel(f)
	openSettings(t, m)

	f.Set.Validate = api.ValidateResult{Errors: []string{"engine mode is invalid"}}
	msg := runCmd(flowUpdate(m, flowKey("ctrl+s")))
	flowUpdate(m, msg)
	if m.form == nil {
		t.Fatal("form closed on validation errors")
	}
	if !strings.Contains(m.form.errText, "engine mode is invalid") {
		t.Fatalf("form error = %q", m.form.errText)
	}
	if f.Called("SaveProfile") {
		t.Fatalf("SaveProfile ran with validation errors: %v", f.Calls)
	}

	// A save conflict keeps the form open with the reload hint.
	f2 := &Fake{}
	f2.Set.Doc = settingsDoc()
	m2 := flowModel(f2)
	openSettings(t, m2)
	f2.Err = &api.APIError{Status: 409, Code: "conflict", Message: "revision mismatch"}
	msg = runCmd(flowUpdate(m2, flowKey("ctrl+s")))
	flowUpdate(m2, msg)
	if m2.form == nil {
		t.Fatal("form closed on a 409")
	}
	if !strings.Contains(m2.form.errText, "The profile changed on disk; press ctrl+r to reload.") {
		t.Fatalf("conflict error = %q", m2.form.errText)
	}
	if f2.Called("SaveProfile") {
		t.Fatalf("SaveProfile ran on a conflict: %v", f2.Calls)
	}
}

func TestStatusSpaceTogglesConnection(t *testing.T) {
	f := &Fake{}
	m := flowModel(f)
	m.tab = tabStatus
	m.status.State = "stopped"
	runCmd(flowUpdate(m, flowKey("space")))
	if !f.Called("Up") {
		t.Fatalf("space did not connect a stopped core, calls: %v", f.Calls)
	}
	if m.confirm != nil {
		t.Fatal("connecting asked for a confirmation")
	}

	m.status.State = "running"
	flowUpdate(m, flowKey("space"))
	if m.confirm == nil || m.confirm.kind != "disconnect" {
		t.Fatalf("space on a running core = %+v, want the disconnect confirmation", m.confirm)
	}
	msg := runCmd(flowUpdate(m, flowKey("y")))
	flowUpdate(m, msg)
	if !f.Called("Down") {
		t.Fatalf("the confirmed disconnect did not run, calls: %v", f.Calls)
	}

	// The released s and u keys do nothing on Status.
	m.confirm = nil
	m.status.State = "stopped"
	flowUpdate(m, flowKey("s"))
	flowUpdate(m, flowKey("u"))
	if m.confirm != nil {
		t.Fatalf("s or u still acts on Status: %+v", m.confirm)
	}
}

func TestSubscriptionFlows(t *testing.T) {
	f := &Fake{}
	f.Set.Subs = []api.SubscriptionInfo{{ID: "sub-1", URL: "https://old.example"}}
	m := flowModel(f)
	m.subs = f.Set.Subs
	m.tab = tabSettings
	m.settingsPage = settingsSources

	flowUpdate(m, flowKey("n"))
	if m.form == nil {
		t.Fatal("add subscription form not open")
	}
	typeText(m, "https://example.com/sub")
	msg := runCmd(m.formKey("ctrl+s"))
	flowUpdate(m, msg)
	if !f.Called("AddSubscription:https://example.com/sub:") {
		t.Fatalf("AddSubscription not called with the URL and an empty id, calls: %v", f.Calls)
	}

	runCmd(flowUpdate(m, flowKey("r")))
	if !f.Called("UpdateSubscription:sub-1") {
		t.Fatalf("UpdateSubscription not called, calls: %v", f.Calls)
	}

	flowUpdate(m, flowKey("x"))
	if m.confirm == nil || !strings.Contains(m.confirm.text, "Remove subscription sub-1?") {
		t.Fatalf("remove confirmation = %+v", m.confirm)
	}
	msg = runCmd(flowUpdate(m, flowKey("y")))
	flowUpdate(m, msg)
	if !f.Called("DeleteSubscription:sub-1") {
		t.Fatalf("DeleteSubscription not called, calls: %v", f.Calls)
	}
}

func TestManualNodeAndCoreSwitch(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = settingsDoc()
	m := flowModel(f)
	m.tab = tabStatus

	flowUpdate(m, flowKey("n"))
	if m.form == nil {
		t.Fatal("add source form not open")
	}
	// One field takes anything: the node name comes from the link fragment,
	// the kind is detected, not chosen.
	typeText(m, "vless://example#nl-1")
	msg := runCmd(m.formKey("ctrl+s"))
	flowUpdate(m, msg)
	if len(f.Saved) != 1 {
		t.Fatalf("saved %d documents, want 1 (calls: %v)", len(f.Saved), f.Calls)
	}
	p, err := profile.Parse([]byte(f.Saved[0].YAML), "work", "saved")
	if err != nil {
		t.Fatalf("parse saved yaml: %v", err)
	}
	found := false
	for _, n := range p.Nodes {
		if n.Name == "nl-1" && n.URI == "vless://example#nl-1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("saved nodes = %+v, want nl-1", p.Nodes)
	}

	f.Set.Cores = api.CoresList{Items: []api.CoreInfo{
		{Name: "sing-box-lx", Installed: []string{"1.14.7"}, Current: "1.14.7"},
		{Name: "xray", Installed: []string{"25.1"}, Current: "25.1"},
	}}
	f.Set.Profiles = api.ProfilesList{
		Active: "work",
		Items:  []api.ProfileSummary{{Name: "work", Core: "sing-box-lx", Active: true}},
	}
	m.cores = f.Set.Cores
	m.profiles = f.Set.Profiles
	m.tab = tabSettings
	m.settingsPage = settingsCores
	m.cursorCores = 0

	flowUpdate(m, flowKey("j"))
	flowUpdate(m, flowKey("enter"))
	if m.confirm == nil || m.confirm.kind != "usecore" {
		t.Fatalf("core switch confirmation = %+v", m.confirm)
	}
	if !strings.Contains(m.confirm.text, "Use core xray for profile work?") {
		t.Fatalf("confirmation text = %q", m.confirm.text)
	}

	msg = runCmd(flowUpdate(m, flowKey("y")))
	next := flowUpdate(m, msg)
	execCmds(next)

	if len(f.Saved) != 2 {
		t.Fatalf("saved %d documents, want 2 (calls: %v)", len(f.Saved), f.Calls)
	}
	switched, err := profile.Parse([]byte(f.Saved[1].YAML), "work", "saved")
	if err != nil {
		t.Fatalf("parse switched yaml: %v", err)
	}
	if switched.Core != "xray" {
		t.Fatalf("saved core = %q, want xray", switched.Core)
	}
	if !f.Called("Apply") {
		t.Fatalf("Apply not called after the core switch, calls: %v", f.Calls)
	}
}
