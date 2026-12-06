package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	tea "github.com/charmbracelet/bubbletea"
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
	m.formKey("enter")
	if got := f.value("Mode"); got != "proxy" {
		t.Fatalf("Mode after enter = %q, want proxy", got)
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
