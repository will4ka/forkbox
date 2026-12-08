package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"forkbox/internal/api"
	"forkbox/internal/profile"
)

// settingsModel is a model with the fixture data loaded and one subscription
// and one manual node for the Sources page.
func settingsModel(t *testing.T) (*Model, *Fake) {
	t.Helper()
	f := fixtureFake(t)
	m := New(f, Options{PollEvery: time.Second, Now: fixedNow})
	m.width, m.height = 120, 34
	m.resize()
	update(m, apiMsg{key: "status", val: f.Set.Status})
	update(m, apiMsg{key: "nodes", val: f.Set.Nodes})
	update(m, apiMsg{key: "groups", val: f.Set.Groups})
	update(m, apiMsg{key: "profiles", val: f.Set.Profiles})
	update(m, apiMsg{key: "cores", val: f.Set.Cores})
	m.subs = []api.SubscriptionInfo{{ID: "sub-1", URL: "https://example.com/sub", NodeCount: 3}}
	return m, f
}

// TestSettingsSidebarPages: the sidebar lists every sub-page and left/right
// switch between them, wrapping at both ends.
func TestSettingsSidebarPages(t *testing.T) {
	m, _ := settingsModel(t)
	m.tab = tabSettings
	m.settingsPage = settingsProfile
	m.form = nil

	view := ansi.Strip(m.View())
	for _, page := range settingsPageTitles {
		if !strings.Contains(view, page) {
			t.Fatalf("sidebar does not list %q:\n%s", page, view)
		}
	}
	if !strings.Contains(view, "■ Profile") {
		t.Fatalf("the selected page lacks its square marker:\n%s", view)
	}

	update(m, flowKey("right"))
	if m.settingsPage != settingsRouting {
		t.Fatalf("page = %d, want Routing", m.settingsPage)
	}
	update(m, flowKey("left"))
	if m.settingsPage != settingsProfile {
		t.Fatalf("page = %d, want Profile", m.settingsPage)
	}
	update(m, flowKey("left"))
	if m.settingsPage != settingsLayout {
		t.Fatalf("left at the first page did not wrap: %d", m.settingsPage)
	}
}

// TestProfileFormHasNoSourceActions: the Profile form no longer carries the
// Add source and Subscriptions buttons.
func TestProfileFormHasNoSourceActions(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = settingsDoc()
	m := flowModel(f)
	openSettings(t, m)

	for _, fl := range m.form.fields {
		if fl.Kind == fAction {
			t.Fatalf("the Profile form still has the action %q", fl.Label)
		}
		if fl.Label == "Add source..." || fl.Label == "Subscriptions..." {
			t.Fatalf("the Profile form still names %q", fl.Label)
		}
	}
	view := ansi.Strip(m.View())
	if strings.Contains(view, "Add source...") || strings.Contains(view, "Subscriptions...") {
		t.Fatalf("the Profile page still shows a source action:\n%s", view)
	}
	if !strings.Contains(view, "Mixed proxy port") || !strings.Contains(view, "Description") {
		t.Fatalf("the Profile page does not render the form fields:\n%s", view)
	}
}

// TestGroupTestFieldsInProfileForm: the probe url, interval and tolerance of
// every group are edited on the Profile page, land in the saved profile and a
// bare number is refused as an interval.
func TestGroupTestFieldsInProfileForm(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = settingsDoc()
	f.Set.Cores = api.CoresList{Items: []api.CoreInfo{
		{Name: "sing-box-lx", Installed: []string{"1.14.7"}, Current: "1.14.7"},
	}}
	m := flowModel(f)
	openSettings(t, m)
	for _, label := range []string{"Group proxy test URL", "Group proxy test interval", "Group proxy test tolerance"} {
		found := false
		for _, fl := range m.form.fields {
			if fl.Label == label {
				found = true
			}
		}
		if !found {
			t.Fatalf("the Profile form lacks %q", label)
		}
	}

	m.form.set("Group proxy test URL", "https://example.com/204")
	m.form.set("Group proxy test interval", "45s")
	m.form.set("Group proxy test tolerance", "30")
	msg := runCmd(flowUpdate(m, flowKey("ctrl+s")))
	if msg == nil {
		t.Fatal("save returned no message")
	}
	flowUpdate(m, msg)
	if len(f.Saved) != 1 {
		t.Fatalf("saved %d documents, want 1 (calls: %v)", len(f.Saved), f.Calls)
	}
	p, err := profile.Parse([]byte(f.Saved[0].YAML), "work", "saved")
	if err != nil {
		t.Fatal(err)
	}
	test := p.Groups[0].Test
	if test.URL != "https://example.com/204" || test.Interval != profile.Duration(45*time.Second) || test.Tolerance != 30 {
		t.Fatalf("saved test options = %+v", test)
	}

	flowUpdate(m, flowKey("n")) // keep the saved profile unapplied
	openSettings(t, m)
	m.form.set("Group proxy test interval", "45")
	flowUpdate(m, flowKey("ctrl+s"))
	if len(f.Saved) != 1 {
		t.Fatal("a unit-less interval was saved")
	}
	if m.form == nil || !strings.Contains(m.form.errText, "not a duration") {
		t.Fatalf("the form did not report the interval: %+v", m.form)
	}
}

// TestProfileFormArrowsSwitchPages: left/right switch the Settings page even
// while the cursor sits on a text field (the footer promises it everywhere).
func TestProfileFormArrowsSwitchPages(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = settingsDoc()
	m := flowModel(f)
	openSettings(t, m)
	text := -1
	for i, fl := range m.form.fields {
		if fl.Kind == fText {
			text = i
			break
		}
	}
	if text < 0 {
		t.Fatal("the Profile form has no text field")
	}
	m.form.cursor = text
	m.form.textIn.SetValue("unchanged")
	form := m.form

	update(m, flowKey("right"))
	if m.settingsPage != settingsRouting {
		t.Fatalf("page = %d, want Routing after right on a text field", m.settingsPage)
	}
	if m.form != nil {
		t.Fatal("the Profile form is still active on another page and would eat its keys")
	}
	if got := form.textIn.Value(); got != "unchanged" {
		t.Fatalf("right changed the text field: %q", got)
	}
}

// TestRoutingPageDigitsSwitchPanes: on the Routing page 1-3 switch the panes
// instead of the tabs, and the arrows still switch the page.
func TestRoutingPageDigitsSwitchPanes(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = routingDoc()
	m := flowModel(f)
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	m.routing.loaded = true

	update(m, flowKey("2"))
	if m.routing.pane != routingPaneRule {
		t.Fatalf("pane = %d, want Rule", m.routing.pane)
	}
	update(m, flowKey("1"))
	if m.routing.pane != routingPaneRules {
		t.Fatalf("pane = %d, want Rules", m.routing.pane)
	}
	update(m, flowKey("right"))
	if m.settingsPage != settingsSources {
		t.Fatalf("page = %d, want Sources", m.settingsPage)
	}
}

// TestSourcesDeleteManualNode: x in the manual node section asks first, then
// deletes the node through the same API as the Status list.
func TestSourcesDeleteManualNode(t *testing.T) {
	f := &Fake{}
	m := flowModel(f)
	m.nodes = []api.Node{
		{Tag: "home:51820", Name: "Home", Protocol: "wireguard", Source: "manual:Home"},
	}
	m.tab = tabSettings
	m.settingsPage = settingsSources
	m.sourcesFocus = 1
	m.cursorManual = 0

	flowUpdate(m, flowKey("x"))
	if m.confirm == nil || m.confirm.kind != "delnode" || m.confirm.arg != "Home" {
		t.Fatalf("confirm = %+v, want delnode Home", m.confirm)
	}
	msg := runCmd(flowUpdate(m, flowKey("y")))
	flowUpdate(m, msg)
	if !f.Called("DeleteNode:Home") {
		t.Fatalf("DeleteNode not called: %v", f.Calls)
	}
}

// TestSourcesPageSections: the Sources page renders the subscriptions on top
// and the manual nodes below.
func TestSourcesPageSections(t *testing.T) {
	m, _ := settingsModel(t)
	m.nodes = []api.Node{
		{Tag: "home:51820", Name: "Home", Protocol: "wireguard", Source: "manual:Home"},
		{Tag: "nl-1", Name: "Amsterdam", Protocol: "vless", Source: "sub:sub-1"},
	}
	m.tab = tabSettings
	m.settingsPage = settingsSources
	view := ansi.Strip(m.View())
	for _, want := range []string{"Subscriptions", "Manual nodes", "sub-1", "Home", "wireguard"} {
		if !strings.Contains(view, want) {
			t.Fatalf("Sources page lacks %q:\n%s", want, view)
		}
	}
}

// sourcesDoc is the settings profile plus one subscription and one manual
// node for the Sources page.
func sourcesDoc() api.ProfileDoc {
	doc := routingDoc()
	doc.YAML = strings.Replace(doc.YAML, "groups:\n", `subscriptions:
  - id: sub-1
    url: https://example.com/sub
nodes:
  - name: Home
    uri: vless://33333333-3333-3333-3333-333333333333@example.com:443?security=tls#Home
groups:
`, 1)
	return doc
}

// lineWith returns the view lines that contain every given text.
func lineWith(view string, wants ...string) []string {
	var out []string
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "switched") { // the flash line is not a table row
			continue
		}
		ok := true
		for _, w := range wants {
			ok = ok && strings.Contains(line, w)
		}
		if ok {
			out = append(out, line)
		}
	}
	return out
}

// TestSourceToggle: space switches the entry under the Sources cursor off
// and on again. A switched-off node stays listed with state off and leaves
// the node list; a switched-off subscription keeps its profile entry.
func TestSourceToggle(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = sourcesDoc()
	m := flowModel(f)
	m.resize()
	m.subs = []api.SubscriptionInfo{{ID: "sub-1", URL: "https://example.com/sub", NodeCount: 3}}
	m.nodes = []api.Node{
		{Tag: "home:51820", Name: "Home", Protocol: "wireguard", Source: "manual:Home"},
		{Tag: "nl-1", Name: "Amsterdam", Protocol: "vless", Source: "sub:sub-1"},
	}
	m.tab = tabSettings
	m.settingsPage = settingsSources
	flowUpdate(m, runCmd(m.cmdProfileNodes()))
	if len(m.profileNodes) != 1 {
		t.Fatalf("profile nodes not loaded: %+v", m.profileNodes)
	}
	m.sourcesFocus = 1
	m.cursorManual = 0

	flowUpdate(m, runCmd(flowUpdate(m, flowKey(" "))))
	if len(f.Saved) != 1 {
		t.Fatalf("saved %d documents, want 1", len(f.Saved))
	}
	p, err := profile.Parse([]byte(f.Saved[0].YAML), "work", "saved")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Nodes) != 1 || !p.Nodes[0].Disabled || len(p.Subscriptions) != 1 {
		t.Fatalf("saved profile = %+v", p)
	}
	// The daemon drops the node from the applied build and keeps the entry.
	f.Set.Doc.YAML = f.Saved[0].YAML
	m.nodes = m.nodes[1:]
	flowUpdate(m, runCmd(m.cmdProfileNodes()))
	view := ansi.Strip(m.View())
	if lines := lineWith(view, "Home", "off"); len(lines) != 1 {
		t.Fatalf("switched-off node is not listed as off:\n%s", view)
	}
	for _, n := range m.visibleNodes() {
		if n.Name == "Home" {
			t.Fatalf("switched-off node is still selectable: %+v", m.visibleNodes())
		}
	}

	flowUpdate(m, runCmd(flowUpdate(m, flowKey(" "))))
	if len(f.Saved) != 2 {
		t.Fatalf("saved %d documents, want 2", len(f.Saved))
	}
	if p, err = profile.Parse([]byte(f.Saved[1].YAML), "work", "saved"); err != nil {
		t.Fatal(err)
	}
	if p.Nodes[0].Disabled || strings.Contains(f.Saved[1].YAML, "disabled: true") {
		t.Fatalf("node not switched back on: %s", f.Saved[1].YAML)
	}

	m.sourcesFocus = 0
	m.cursorSubs = 0
	flowUpdate(m, runCmd(flowUpdate(m, flowKey(" "))))
	if len(f.Saved) != 3 {
		t.Fatalf("saved %d documents, want 3", len(f.Saved))
	}
	if p, err = profile.Parse([]byte(f.Saved[2].YAML), "work", "saved"); err != nil {
		t.Fatal(err)
	}
	if len(p.Subscriptions) != 1 || !p.Subscriptions[0].Disabled {
		t.Fatalf("subscription not switched off: %+v", p.Subscriptions)
	}
	m.subs[0].Disabled = true
	view = ansi.Strip(m.View())
	if lines := lineWith(view, "sub-1", "off"); len(lines) != 1 {
		t.Fatalf("switched-off subscription is not listed as off:\n%s", view)
	}
}

// TestProfileActivateConfirm: enter on another profile asks first; n keeps the
// current profile, y activates.
func TestProfileActivateConfirm(t *testing.T) {
	f := &Fake{}
	f.Set.Profiles = api.ProfilesList{
		Active: "work",
		Items: []api.ProfileSummary{
			{Name: "work", Core: "sing-box-lx", Active: true},
			{Name: "other", Core: "sing-box-lx"},
		},
	}
	m := flowModel(f)
	m.tab = tabSettings
	m.settingsPage = settingsProfiles
	m.profiles = f.Set.Profiles
	m.cursorProfiles = 1

	flowUpdate(m, flowKey("enter"))
	if m.confirm == nil || m.confirm.kind != "activate" {
		t.Fatalf("confirm = %+v, want an activation confirmation", m.confirm)
	}
	if !strings.Contains(m.confirm.text, "Activate profile other?") {
		t.Fatalf("confirm text = %q", m.confirm.text)
	}
	flowUpdate(m, flowKey("n"))
	if m.confirm != nil {
		t.Fatalf("n did not close the confirmation: %+v", m.confirm)
	}
	if f.Called("ActivateProfile") {
		t.Fatalf("n still activated: %v", f.Calls)
	}

	flowUpdate(m, flowKey("enter"))
	msg := runCmd(flowUpdate(m, flowKey("y")))
	flowUpdate(m, msg)
	if !f.Called("ActivateProfile:other") {
		t.Fatalf("y did not activate other: %v", f.Calls)
	}

	// The already active profile asks nothing.
	m.confirm = nil
	m.cursorProfiles = 0
	flowUpdate(m, flowKey("enter"))
	if m.confirm != nil {
		t.Fatalf("activating the active profile asked: %+v", m.confirm)
	}
}

// TestGeoCursorXDeletesRuleSet: x on the Geo pane removes the installed
// rule-set under the cursor, exactly like d.
func TestGeoCursorXDeletesRuleSet(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = routingDoc()
	f.Set.RuleSets = []api.RuleSetInfo{{ID: "geoip-cn"}}
	m := flowModel(f)
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	loadRouting(t, m)
	m.routing.pane = routingPaneGeo
	m.routing.geoCursor = 0

	flowUpdate(m, flowKey("x"))
	if m.confirm == nil || m.confirm.kind != "delruleset" || m.confirm.arg != "geoip-cn" {
		t.Fatalf("confirm = %+v, want delruleset geoip-cn", m.confirm)
	}
	msg := runCmd(flowUpdate(m, flowKey("y")))
	flowUpdate(m, msg)
	if !f.Called("DeleteRuleSet:geoip-cn") {
		t.Fatalf("DeleteRuleSet not called: %v", f.Calls)
	}
}
