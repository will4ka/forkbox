package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"forkbox/internal/api"
)

func TestCleanNameReplacesFlagsAndDropsEmoji(t *testing.T) {
	cases := map[string]string{
		"🇫🇮 Finland 3":   "[FI] Finland 3",
		"Finland 🇫🇮":     "Finland [FI]",
		"🇫🇮🇸🇪 Mix ⚡️":    "[FI] [SE] Mix",
		"🇩🇪":             "[DE]",
		"✅ DE 1":         "DE 1",
		"🚀":              "",
		"plain  vless-1": "plain vless-1",
		"日本 1":           "日本 1",
	}
	for in, want := range cases {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProxyCardsCarryNoEmoji(t *testing.T) {
	m := flowModel(&Fake{})
	m.nodes = []api.Node{
		{Tag: "nl", Name: "🇳🇱 Amsterdam ⚡", Protocol: "vless"},
		{Tag: "ie", Name: "Ireland ✅", Protocol: "vless"},
	}
	m.cursorNodes = 0
	view := ansi.Strip(strings.Join(m.proxyListLines(90, 10), "\n"))
	for _, want := range []string{"[NL] Amsterdam", "Ireland"} {
		if !strings.Contains(view, want) {
			t.Fatalf("card is missing %q:\n%s", want, view)
		}
	}
	if strings.ContainsAny(view, "🇳⚡✅") || strings.Contains(view, "\x1b[48;5;") {
		t.Fatalf("flags, emoji or colored cells leaked into the cards:\n%q", view)
	}
	if m.nodes[0].Name != "🇳🇱 Amsterdam ⚡" {
		t.Fatalf("render mutated stored name: %q", m.nodes[0].Name)
	}
}

func TestGroupTableShowsCountryCodesAsText(t *testing.T) {
	m := flowModel(&Fake{})
	m.groups = []api.Group{{Tag: "🇳🇱 NL", Selected: "🇿🇿 Custom"}}
	// The proxy list card names go through the same cleaner.
	view := strings.Join(m.proxyListLines(90, 10), "\n")
	if !strings.Contains(ansi.Strip(view), "[NL]") {
		t.Fatalf("missing readable country codes: %q", view)
	}
}
