package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"forkbox/internal/api"
	"forkbox/internal/routing"
)

// focusLabel puts the form cursor on the field with the given label.
func focusLabel(t *testing.T, f *form, label string) {
	t.Helper()
	for i := range f.fields {
		if f.fields[i].Label == label {
			f.focus(i)
			return
		}
	}
	t.Fatalf("field %q not found", label)
}

// TestPickerFiltersAndChooses opens the option list of a select field on
// enter, filters it by typed text, chooses a row and, on a second run, leaves
// the value alone on esc.
func TestPickerFiltersAndChooses(t *testing.T) {
	f := newForm("Engine", []field{
		{Kind: fInfo, Label: "Engine"},
		{Kind: fSelect, Label: "Mode", Value: "tun", Options: []string{"tun", "proxy"}},
	})
	m := &Model{width: 100, height: 40}
	m.form = f
	if f.cursor != 1 {
		t.Fatalf("cursor = %d, want 1", f.cursor)
	}

	m.formKey("enter")
	if f.picker == nil {
		t.Fatal("enter did not open the picker")
	}
	p := f.picker
	if p.title != "Mode" || p.multi {
		t.Fatalf("picker = title %q multi %v", p.title, p.multi)
	}
	if len(p.shown) != 2 {
		t.Fatalf("shown rows = %d, want 2", len(p.shown))
	}
	if got := p.items[p.shown[p.cursor]].id; got != "tun" {
		t.Fatalf("preselected row = %q, want the current value tun", got)
	}

	m.formKey("p") // proxy
	if p.query != "p" {
		t.Fatalf("filter = %q, want p", p.query)
	}
	if len(p.shown) != 1 || p.items[p.shown[0]].id != "proxy" {
		t.Fatalf("filtered rows = %v", p.shown)
	}
	m.formKey("enter")
	if f.picker != nil {
		t.Fatal("enter did not close the picker")
	}
	if got := f.value("Mode"); got != "proxy" {
		t.Fatalf("Mode = %q, want proxy", got)
	}

	m.formKey("enter")
	m.formKey("esc")
	if f.picker != nil {
		t.Fatal("esc did not close the picker")
	}
	if got := f.value("Mode"); got != "proxy" {
		t.Fatalf("esc changed Mode to %q", got)
	}

	m.formKey("enter")
	view := ansi.Strip(m.form.pickerView(120))
	if !strings.Contains(view, "Type to filter the list.") {
		t.Fatalf("the picker has no filter hint:\n%s", view)
	}
	if !strings.Contains(view, "enter chooses") || !strings.Contains(view, "esc cancels") {
		t.Fatalf("the picker has no key hints:\n%s", view)
	}
	if !strings.Contains(view, "■ proxy") && !strings.Contains(view, "■ tun") {
		t.Fatalf("the picker has no square marker:\n%s", view)
	}
	for _, line := range strings.Split(view, "\n") {
		if n := ansi.StringWidth(line); n != formWidth {
			t.Fatalf("picker line width %d, want %d: %q", n, formWidth, line)
		}
	}
	m.formKey("esc")
}

// TestRuleSetsMultiPicker toggles rule-set ids in the rule form, keeps the set
// on esc and saves the ids in the chosen order, with a pre-existing id that is
// not in the catalog still there.
func TestRuleSetsMultiPicker(t *testing.T) {
	fake := &Fake{}
	fake.Set.Doc = routingDoc()
	fake.Set.RuleSets = []api.RuleSetInfo{{ID: "geosite-ru", Size: 1024}, {ID: "geoip-ru", Size: 2048}}
	fake.Set.Catalog = api.GeoCatalog{Countries: []api.GeoItem{
		{ID: "geoip-cn", Kind: "ips", Title: "China", Size: 4096},
		{ID: "geoip-ru", Kind: "ips", Title: "Russia", Installed: true},
	}}
	m := flowModel(fake)
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	loadRouting(t, m)
	m.routing.prof.Routing.Rules = []routing.Rule{{ID: "r1", RuleSet: []string{"legacy-id"}, Target: "proxy"}}

	m.openRoutingRuleForm(0)
	f := m.form
	if f == nil {
		t.Fatal("the rule form did not open")
	}
	focusLabel(t, f, "Rule sets")
	m.formKey("enter")
	p := f.picker
	if p == nil || !p.multi {
		t.Fatalf("Rule sets did not open a multi picker: %+v", p)
	}
	if len(p.shown) != 4 {
		t.Fatalf("rows = %d, want legacy-id plus three catalog rows", len(p.shown))
	}
	if !p.checked["legacy-id"] {
		t.Fatal("the pre-existing id is not checked")
	}
	if p.items[p.shown[0]].id != "legacy-id" || p.items[p.shown[0]].note != "not in the list" {
		t.Fatalf("first row = %+v, want the extra id", p.items[p.shown[0]])
	}
	if p.items[p.shown[3]].id != "geoip-cn" || p.items[p.shown[3]].note != "downloaded on apply" {
		t.Fatalf("last row = %+v", p.items[p.shown[3]])
	}

	m.formKey("down") // geosite-ru
	m.formKey(" ")
	m.formKey("down") // geoip-ru
	if got := p.items[p.shown[p.cursor]].id; got != "geoip-ru" {
		t.Fatalf("cursor row = %q, want geoip-ru", got)
	}
	m.formKey("down") // geoip-cn
	m.formKey("enter")
	if !p.checked["geoip-cn"] {
		t.Fatal("enter did not check geoip-cn")
	}
	m.formKey("esc")
	if f.picker != nil {
		t.Fatal("esc did not close the picker")
	}
	if got := f.value("Rule sets"); got != "legacy-id\ngeosite-ru\ngeoip-cn" {
		t.Fatalf("field value = %q", got)
	}
	view := ansi.Strip(m.formView(120))
	if !strings.Contains(view, "3 selected: legacy-id, geosite-ru, geoip-cn") {
		t.Fatalf("the closed field has no summary:\n%s", view)
	}

	m.formKey("ctrl+s")
	rules := m.routing.prof.Routing.Rules
	if len(rules) != 1 {
		t.Fatalf("rules = %d, want 1", len(rules))
	}
	want := []string{"legacy-id", "geosite-ru", "geoip-cn"}
	if strings.Join(rules[0].RuleSet, ",") != strings.Join(want, ",") {
		t.Fatalf("rule_set = %v, want %v", rules[0].RuleSet, want)
	}
}

// TestProtocolsMultiPicker saves the chosen sniff protocols as the comma list
// the rule loader splits.
func TestProtocolsMultiPicker(t *testing.T) {
	fake := &Fake{}
	fake.Set.Doc = routingDoc()
	m := flowModel(fake)
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	loadRouting(t, m)
	m.routing.prof.Routing.Rules = []routing.Rule{{ID: "r1", Protocol: []string{"dns"}, Target: "proxy"}}

	m.openRoutingRuleForm(0)
	f := m.form
	focusLabel(t, f, "Protocols")
	m.formKey("enter")
	p := f.picker
	if p == nil || !p.multi || len(p.shown) != len(sniffProtocols) {
		t.Fatalf("Protocols picker = %+v, shown %d", p, len(p.shown))
	}
	if !p.checked["dns"] {
		t.Fatal("dns is not checked")
	}
	for _, r := range "bit" {
		m.formKey(string(r))
	}
	if len(p.shown) != 1 || p.items[p.shown[0]].id != "bittorrent" {
		t.Fatalf("filtered rows = %v", p.shown)
	}
	m.formKey("enter")
	m.formKey("esc")
	if got := f.value("Protocols"); got != "dns, bittorrent" {
		t.Fatalf("field value = %q, want dns, bittorrent", got)
	}
	m.formKey("ctrl+s")
	if got := strings.Join(m.routing.prof.Routing.Rules[0].Protocol, ","); got != "dns,bittorrent" {
		t.Fatalf("protocol = %q, want dns,bittorrent", got)
	}
}
