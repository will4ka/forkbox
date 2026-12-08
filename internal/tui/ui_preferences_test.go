package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestLayoutPreferencesSurviveASecondLaunch(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	m := New(&Fake{}, Options{PersistLayout: true})
	openLayout(m)
	update(m, flowKey("space")) // hide the main status block
	update(m, flowKey("down"))
	update(m, flowKey("K")) // move the banner after the proxies

	path := filepath.Join(config, "forkbox", "ui.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"id: status", "enabled: false", "order: 3"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("missing %q from %s:\n%s", want, path, data)
		}
	}
	m = New(&Fake{}, Options{PersistLayout: true})
	openLayout(m)
	view := ansi.Strip(m.View())
	for _, want := range []string{"□ 1. Connection status", "■ 2. Proxies", "■ 3. FORKBOX banner"} {
		if !strings.Contains(view, want) {
			t.Fatalf("reloaded layout lacks %q:\n%s", want, view)
		}
	}
}

// TestLayoutHidesActionBar: the last row of Layout switches the action bar
// off; the keys still work, ? still shows them, and the choice survives a
// second launch.
func TestLayoutHidesActionBar(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	m := New(&Fake{}, Options{PersistLayout: true})
	openLayout(m)
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "■ Action bar") || !strings.Contains(view, "[q] Quit") {
		t.Fatalf("the Layout page must list the action bar and show the keys:\n%s", view)
	}
	for range len(m.dashboardLayout) {
		update(m, flowKey("down"))
	}
	update(m, flowKey("space"))
	if strings.Contains(ansi.Strip(m.View()), "[q] Quit") {
		t.Fatalf("the action bar is still drawn:\n%s", m.View())
	}
	path := filepath.Join(config, "forkbox", "ui.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "hide_hints: true") {
		t.Fatalf("missing hide_hints from %s:\n%s", path, data)
	}

	m = New(&Fake{}, Options{PersistLayout: true})
	openLayout(m)
	view = ansi.Strip(m.View())
	if !strings.Contains(view, "□ Action bar") {
		t.Fatalf("the hidden action bar must survive a second launch:\n%s", view)
	}
	if strings.Contains(view, "[q] Quit") {
		t.Fatalf("the action bar is drawn after a second launch:\n%s", view)
	}
	update(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
	if !strings.Contains(ansi.Strip(m.View()), "Everywhere") {
		t.Fatalf("? must still open the help screen:\n%s", m.View())
	}
	update(m, flowKey("esc"))
	for range len(m.dashboardLayout) {
		update(m, flowKey("down"))
	}
	update(m, flowKey("enter"))
	if !strings.Contains(ansi.Strip(m.View()), "[q] Quit") {
		t.Fatalf("the action bar is not back:\n%s", m.View())
	}
}
