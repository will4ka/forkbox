package tui

import (
	"strings"
	"testing"

	"forkbox/internal/api"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestProxyRowsRenderCountryFlagsInFixedWidth(t *testing.T) {
	profile := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	lipgloss.SetColorProfile(termenv.ANSI256)

	m := flowModel(&Fake{})
	m.nodes = []api.Node{
		{Tag: "one", Name: "🇫🇮 Finland", Protocol: "vless"},
		{Tag: "two", Name: "Ireland", Protocol: "vless"},
	}
	m.cursorNodes = 0
	var rows []string
	for _, row := range m.proxyListLines(90, 10) {
		if strings.Contains(row, "vless") {
			rows = append(rows, row)
		}
	}
	if len(rows) != 2 {
		t.Fatalf("want two proxy rows, got %q", rows)
	}
	if strings.Contains(rows[0], "🇫🇮") || !strings.Contains(rows[0], "\x1b[48;5;") {
		t.Fatalf("flag must render as colored terminal cells, got %q", rows[0])
	}
	if a, b := strings.Index(ansi.Strip(rows[0]), "vless"), strings.Index(ansi.Strip(rows[1]), "vless"); a != b || ansi.StringWidth(rows[0]) != ansi.StringWidth(rows[1]) {
		t.Fatalf("protocol cells do not align: %q", rows)
	}
	if m.nodes[0].Name != "🇫🇮 Finland" {
		t.Fatalf("render mutated stored name: %q", m.nodes[0].Name)
	}
}

func TestCountryFlagsRemainReadableWithoutColor(t *testing.T) {
	profile := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	lipgloss.SetColorProfile(termenv.Ascii)

	m := flowModel(&Fake{})
	m.groups = []api.Group{{Tag: "🇳🇱 NL", Selected: "🇿🇿 Custom"}}
	view := strings.Join(m.groupsContent(90, 10), "\n")
	if !strings.Contains(view, "[NL] NL") || !strings.Contains(view, "[ZZ] Custom") {
		t.Fatalf("missing readable country codes: %q", view)
	}
}
