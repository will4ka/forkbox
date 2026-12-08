package tui

import (
	"strings"
	"testing"

	"forkbox/internal/api"
	"forkbox/internal/profile"
	"forkbox/internal/routing"
)

// routingDoc is a profile document with an empty routing section.
func routingDoc() api.ProfileDoc {
	return api.ProfileDoc{
		Name: "work", YAML: settingsYAML(), Revision: "rev-1", ETag: "etag-1", Active: true,
	}
}

// loadRouting runs the Routing tab load and folds the response in.
func loadRouting(t *testing.T, m *Model) {
	t.Helper()
	msg := runCmd(flowUpdate(m, flowKey("R")))
	flowUpdate(m, msg)
	if !m.routing.loaded {
		t.Fatalf("routing tab not loaded, calls: %v", m.api.(*Fake).Calls)
	}
}

// routingTypeText types into the open rule form.
func routingTypeText(m *Model, s string) {
	for _, r := range s {
		m.formKey(string(r))
	}
}

// TestRoutingAddRuleSavesYAML adds a rule through the form and checks that the
// saved YAML parses back into the same rule.
func TestRoutingAddRuleSavesYAML(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = routingDoc()
	f.Set.Validate = api.ValidateResult{OK: true}
	m := flowModel(f)
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	loadRouting(t, m)

	flowUpdate(m, flowKey("n")) // open the add form
	if m.form == nil {
		t.Fatal("rule form not open")
	}
	routingTypeText(m, "example.com") // Domain suffixes
	for i := 0; i < 8; i++ {          // walk down to the Target select
		m.formKey("tab")
	}
	m.formKey("right") // proxy -> direct
	msg := runCmd(m.formKey("ctrl+s"))
	flowUpdate(m, msg) // the form closes and the rule lands in the profile
	if m.form != nil {
		t.Fatal("the form stayed open after the save")
	}

	flowUpdate(m, flowKey("s")) // save the profile: validate, then write
	msg = runCmd(flowUpdate(m, flowKey("s")))
	flowUpdate(m, msg)

	fake := m.api.(*Fake)
	if len(fake.Saved) != 1 {
		t.Fatalf("saved %d documents, want 1 (calls: %v)", len(fake.Saved), fake.Calls)
	}
	if !fake.Called("ValidateProfile") {
		t.Fatal("the profile was saved without validation")
	}
	p, err := profile.Parse([]byte(fake.Saved[0].YAML), "work", "saved")
	if err != nil {
		t.Fatalf("parse saved yaml: %v", err)
	}
	if len(p.Routing.Rules) != 1 {
		t.Fatalf("saved rules = %d, want 1", len(p.Routing.Rules))
	}
	r := p.Routing.Rules[0]
	if len(r.DomainSuffix) != 1 || r.DomainSuffix[0] != "example.com" {
		t.Fatalf("domain_suffix = %v", r.DomainSuffix)
	}
	if r.Target != "direct" {
		t.Fatalf("target = %q, want direct", r.Target)
	}
	if r.ID == "" {
		t.Fatal("the saved rule has no id")
	}
}

// TestRoutingMoveRuleReorders moves a rule down and up with J and K and
// refuses to move it past either end.
func TestRoutingMoveRuleReorders(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = routingDoc()
	m := flowModel(f)
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	loadRouting(t, m)
	p := m.routing.prof
	p.Routing.Rules = []routing.Rule{
		{ID: "r1", DomainSuffix: []string{"one.example"}, Target: "proxy"},
		{ID: "r2", DomainSuffix: []string{"two.example"}, Target: "direct"},
	}

	flowUpdate(m, flowKey("J")) // move the first rule down
	if got := ruleIDs(p.Routing.Rules); got[0] != "r2" || got[1] != "r1" {
		t.Fatalf("after J the order is %v", got)
	}
	if m.routing.cursor != 1 {
		t.Fatalf("cursor = %d, want 1", m.routing.cursor)
	}

	flowUpdate(m, flowKey("K")) // move it back up
	if got := ruleIDs(p.Routing.Rules); got[0] != "r1" || got[1] != "r2" {
		t.Fatalf("after K the order is %v", got)
	}
	if m.routing.cursor != 0 {
		t.Fatalf("cursor = %d, want 0", m.routing.cursor)
	}

	flowUpdate(m, flowKey("K")) // already first
	if got := ruleIDs(p.Routing.Rules); got[0] != "r1" {
		t.Fatalf("the first rule moved past the top: %v", got)
	}
	m.routing.cursor = 1
	flowUpdate(m, flowKey("J")) // already last
	if got := ruleIDs(p.Routing.Rules); got[1] != "r2" {
		t.Fatalf("the last rule moved past the end: %v", got)
	}
	if !m.routing.dirty {
		t.Fatal("a move did not mark the profile dirty")
	}
}

// TestRoutingDeleteRule removes the selected rule after a confirmation.
func TestRoutingDeleteRule(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = routingDoc()
	m := flowModel(f)
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	loadRouting(t, m)
	p := m.routing.prof
	p.Routing.Rules = []routing.Rule{
		{ID: "r1", DomainSuffix: []string{"one.example"}, Target: "proxy"},
		{ID: "r2", DomainSuffix: []string{"two.example"}, Target: "direct"},
	}

	flowUpdate(m, flowKey("d"))
	if m.confirm == nil || m.confirm.kind != "delrule" {
		t.Fatalf("delete rule did not ask for a confirmation: %+v", m.confirm)
	}
	flowUpdate(m, flowKey("y"))
	if got := ruleIDs(p.Routing.Rules); len(got) != 1 || got[0] != "r2" {
		t.Fatalf("rules after the delete = %v", got)
	}
	if !m.routing.dirty {
		t.Fatal("a delete did not mark the profile dirty")
	}
}

// TestRoutingGeoDownload starts a download from a catalog entry.
func TestRoutingGeoDownload(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = routingDoc()
	f.Set.Catalog = api.GeoCatalog{
		Countries: []api.GeoItem{{ID: "geoip-cn", Code: "cn", Kind: "ips", Title: "China"}},
	}
	f.Set.RuleSets = []api.RuleSetInfo{}
	m := flowModel(f)
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	loadRouting(t, m)

	flowUpdate(m, flowKey("2")) // the Geo pane
	cmd := flowUpdate(m, flowKey("enter"))
	msg := runCmd(cmd)
	flowUpdate(m, msg)

	fake := m.api.(*Fake)
	if !fake.Called("GeoDownload:geoip-cn") {
		t.Fatalf("GeoDownload not called with the catalog id, calls: %v", fake.Calls)
	}
	if !strings.Contains(m.routing.status, "Downloading geoip-cn") {
		t.Fatalf("status = %q", m.routing.status)
	}
}

// TestRoutingFinalCycles walks proxy, direct and block with f.
func TestRoutingFinalCycles(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = routingDoc()
	m := flowModel(f)
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	loadRouting(t, m)
	p := m.routing.prof

	for _, want := range []string{"direct", "block", "proxy"} {
		flowUpdate(m, flowKey("f"))
		if string(p.Routing.Final) != want {
			t.Fatalf("final = %q, want %q", p.Routing.Final, want)
		}
	}
	if !m.routing.dirty {
		t.Fatal("a final change did not mark the profile dirty")
	}
}

// TestRoutingSaveRejectsInvalidRule shows the validation errors instead of
// saving a rule that matches nothing.
func TestRoutingSaveRejectsInvalidRule(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = routingDoc()
	m := flowModel(f)
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	loadRouting(t, m)

	m.openRoutingRuleForm(-1)
	flowUpdate(m, flowKey("enter")) // target proxy, still no matcher
	msg := runCmd(m.formKey("ctrl+s"))
	flowUpdate(m, msg)

	fake := m.api.(*Fake)
	if fake.Called("SaveProfile") {
		t.Fatal("an invalid profile was saved")
	}
	// The form checks the matchers itself: the profile is not even validated
	// while a rule would match nothing.
	if fake.Called("ValidateProfile") {
		t.Fatal("a rule without matchers reached the validator")
	}
	if m.form == nil || !strings.Contains(m.form.errText, "matcher") {
		t.Fatalf("the form did not show the validation error: %+v", m.form)
	}
}

// TestRoutingPaneKeysMovePane switches the panes with 1/2; the arrows
// always switch the Settings page.
func TestRoutingPaneKeysMovePane(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = routingDoc()
	m := flowModel(f)
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	loadRouting(t, m)

	flowUpdate(m, flowKey("2"))
	if m.routing.pane != routingPaneGeo {
		t.Fatalf("pane = %d, want %d", m.routing.pane, routingPaneGeo)
	}
	flowUpdate(m, flowKey("1"))
	if m.routing.pane != routingPaneRules {
		t.Fatalf("pane = %d, want %d", m.routing.pane, routingPaneRules)
	}
}

func ruleIDs(rules []routing.Rule) []string {
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		out = append(out, r.ID)
	}
	return out
}
