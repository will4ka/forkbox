package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// cyrKey builds the key message a terminal produces for one Cyrillic rune.
func cyrKey(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

func TestUsKeyMapsRussianLayout(t *testing.T) {
	cases := map[string]string{
		"т": "n", "к": "r", "ф": "a", "Т": "N", "К": "R", "Ф": "A",
		"ж": ";", "б": ",", "ю": ".", "ы": "s", "[": "[", "1": "1",
		"enter": "enter", "esc": "esc", "ctrl+s": "ctrl+s", " ": " ",
	}
	for in, want := range cases {
		if got := usKey(in); got != want {
			t.Errorf("usKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestCyrillicKeyOpensAddSource: the n key of the Russian layout (т) must open
// the add-source form on Status exactly like n.
func TestCyrillicKeyOpensAddSource(t *testing.T) {
	m, _ := statusTabModel(t)
	flowUpdate(m, cyrKey('т'))
	if m.form == nil {
		t.Fatal("т did not open the add-source form")
	}
	if m.form.title != "Add source" {
		t.Fatalf("form title = %q, want Add source", m.form.title)
	}
}

// TestCyrillicTextStaysInTheInput: a rune that is a command key in another
// screen must not be translated once it is typed into a text field.
func TestCyrillicTextStaysInTheInput(t *testing.T) {
	m, _ := statusTabModel(t)
	flowUpdate(m, cyrKey('т')) // opens Add source with the text field focused
	const text = "Привет"
	for _, r := range text {
		flowUpdate(m, cyrKey(r))
	}
	if got := m.form.textIn.Value(); got != text {
		t.Fatalf("input = %q, want %q", got, text)
	}
}
