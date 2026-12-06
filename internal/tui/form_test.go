package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	tea "github.com/charmbracelet/bubbletea"

	"forkbox/internal/api"
)

func testForm() (*Model, *form) {
	f := newForm("Settings", []field{
		{Kind: fInfo, Label: "Profile"},
		{Kind: fText, Label: "Name", Value: "e2e"},
		{Kind: fSelect, Label: "Mode", Value: "tun", Options: []string{"tun", "proxy"}},
		{Kind: fToggle, Label: "TUN enabled", Value: "yes"},
		{Kind: fAction, Label: "Remove node"},
	})
	m := &Model{width: 100, height: 40}
	m.form = f
	return m, f
}

// The cursor skips info rows, enter cycles selects and toggles, and the text
// editor content lands in the field.
func TestFormNavigationAndValues(t *testing.T) {
	m, f := testForm()
	if f.cursor != 1 {
		t.Fatalf("first focus = %d, want 1", f.cursor)
	}
	m.formKey("enter") // text field: enter is a new line, the cursor stays
	if f.cursor != 1 {
		t.Fatalf("after enter cursor = %d, want 1", f.cursor)
	}
	if got := f.textIn.Value(); got != "e2e\n" {
		t.Fatalf("editor after enter = %q, want \"e2e\\n\"", got)
	}
	m.formKey("tab")
	if f.cursor != 2 {
		t.Fatalf("after enter cursor = %d, want 2", f.cursor)
	}
	m.formKey("right")
	if got := f.value("Mode"); got != "proxy" {
		t.Fatalf("Mode after right = %q, want proxy", got)
	}
	m.formKey("left")
	if got := f.value("Mode"); got != "tun" {
		t.Fatalf("Mode after left = %q, want tun", got)
	}
	m.formKey(" ")
	if got := f.value("TUN enabled"); got != "yes" {
		t.Fatalf("TUN enabled after space = %q, want no", got)
	}
	m.formKey("shift+tab")
	m.formKey("shift+tab")
	if f.cursor != 1 {
		t.Fatalf("after two shift+tab cursor = %d, want 1", f.cursor)
	}
}

// ctrl+s runs Save with the edited values; esc runs Cancel or closes.
func TestFormSaveAndCancel(t *testing.T) {
	m, f := testForm()
	f.textIn.SetValue("renamed")
	saved := ""
	f.Save = func(m *Model) tea.Cmd {
		saved = f.value("Name")
		return nil
	}
	m.formKey("ctrl+s")
	if saved != "renamed" {
		t.Fatalf("Save saw Name %q, want renamed", saved)
	}
	m.formKey("esc")
	if m.form != nil {
		t.Fatal("esc without Cancel must close the form")
	}
	m, f = testForm()
	f.Cancel = func(m *Model) tea.Cmd { return nil }
	m.formKey("esc")
	if m.form == nil {
		t.Fatal("Cancel must decide whether the form closes")
	}
}

// The form renders as a dialog of a known width with the marker on the
// focused row and no rounded corners.
func TestFormView(t *testing.T) {
	m, _ := testForm()
	v := m.formView(120)
	if !strings.Contains(v, "■ Name") {
		t.Fatalf("focused row not marked:\n%s", v)
	}
	for _, line := range strings.Split(v, "\n") {
		if n := ansi.StringWidth(line); n != formWidth {
			t.Fatalf("line width %d, want %d: %q", n, formWidth, line)
		}
	}
	if strings.ContainsAny(v, "╭╮╰╯") {
		t.Fatal("rounded corners in the form")
	}
}

// TestSettingsSearchFiltersFields types a query into the Settings form, checks
// only matching labels stay, the cursor sits on the first match, and that esc
// restores every field with the cursor where it was, values intact.
func TestSettingsSearchFiltersFields(t *testing.T) {
	m := flowModel(&Fake{})
	m.openSettingsForm(api.ProfileDoc{Name: "work", YAML: settingsYAML()})
	if m.form == nil {
		t.Fatal("the settings form did not open")
	}
	f := m.form
	if !f.searchable {
		t.Fatal("the settings form is not searchable")
	}

	// Select Mode and change it, then edit a text field: filtering must not
	// lose either edit.
	for i := range f.fields {
		if f.fields[i].Label == "Mode" {
			f.focus(i)
		}
	}
	m.formKey("enter") // open the Mode picker
	for _, r := range "proxy" {
		m.formKey(string(r))
	}
	m.formKey("enter") // pick proxy
	if got := f.value("Mode"); got != "proxy" {
		t.Fatalf("Mode = %q, want proxy", got)
	}
	f.set("Description", "edited")
	before := f.cursor

	m.formKey("/")
	if !f.searching {
		t.Fatal("'/' did not open the field filter")
	}
	for _, r := range "port" {
		m.formKey(string(r))
	}
	if f.searchQ != "port" {
		t.Fatalf("filter = %q, want port", f.searchQ)
	}
	want := 0
	for i := range f.fields {
		if f.fields[i].focusable() && contains(lower(f.fields[i].Label), "port") {
			want++
		}
	}
	if want == 0 || len(f.shown) != want {
		t.Fatalf("shown fields = %d, want %d", len(f.shown), want)
	}
	if got := f.fields[f.cursor].Label; got != "Mixed proxy port" {
		t.Fatalf("cursor on %q, want the first match", got)
	}
	if got := f.value("Mode"); got != "proxy" {
		t.Fatalf("Mode while filtered = %q, want proxy", got)
	}

	view := ansi.Strip(m.formView(120))
	if strings.Contains(view, "Log level") {
		t.Fatalf("a non-matching field is still drawn:\n%s", view)
	}
	if !strings.Contains(view, "Mixed proxy port") {
		t.Fatalf("the matching field is not drawn:\n%s", view)
	}

	m.formKey("esc")
	if f.searching || f.shown != nil || f.searchQ != "" {
		t.Fatalf("esc did not clear the filter: searching=%v shown=%v q=%q", f.searching, f.shown, f.searchQ)
	}
	if f.cursor != before {
		t.Fatalf("after esc cursor = %d, want %d", f.cursor, before)
	}
	if got := f.value("Mode"); got != "proxy" {
		t.Fatalf("esc lost the Mode edit: %q", got)
	}
	if got := f.value("Description"); got != "edited" {
		t.Fatalf("esc lost the Description edit: %q", got)
	}
	if !strings.Contains(ansi.Strip(m.formView(120)), "Log level") {
		t.Fatal("esc did not restore every field")
	}
}
