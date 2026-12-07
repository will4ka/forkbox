package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
