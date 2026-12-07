package tui

import (
	"strings"
	"testing"

	"forkbox/internal/api"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func openLayout(m *Model) {
	update(m, flowKey("4"))
	update(m, flowKey("left"))
}

func TestLayoutCanHideProxiesWithoutActingOnHiddenRows(t *testing.T) {
	m, f := statusTabModel(t)
	openLayout(m)
	view := ansi.Strip(m.View())
	for _, want := range []string{"■ Layout", "Connection status", "FORKBOX banner", "Proxies", "Live traffic", "Active connections"} {
		if !strings.Contains(view, want) {
			t.Fatalf("layout is missing %q:\n%s", want, view)
		}
	}
	update(m, flowKey("down"))
	update(m, flowKey("down"))
	update(m, flowKey("enter"))
	update(m, flowKey("1"))
	view = ansi.Strip(m.View())
	if strings.Contains(view, "Amsterdam") || strings.Contains(view, "Use proxy") {
		t.Fatalf("hidden proxies remain visible or advertised:\n%s", view)
	}
	if cmd := flowUpdate(m, flowKey("enter")); cmd != nil || f.Called("SelectNode") {
		t.Fatal("enter acted on a hidden proxy row")
	}
}

func TestLayoutMovesTrafficBeforeStatus(t *testing.T) {
	m := flowModel(&Fake{})
	openLayout(m)
	for range 3 {
		update(m, flowKey("down"))
	}
	for range 3 {
		update(m, flowKey("J"))
	}
	update(m, flowKey("1"))
	view := ansi.Strip(m.View())
	traffic, status := strings.Index(view, "Live traffic"), strings.Index(view, "Connection status")
	if traffic < 0 || status < 0 || traffic >= status {
		t.Fatalf("traffic must appear before connection status:\n%s", view)
	}
}

func TestCompactDashboardRevealsProxiesBeforeSelection(t *testing.T) {
	m, f := statusTabModel(t)
	update(m, tea.WindowSizeMsg{Width: 60, Height: 16})
	m.cursorNodes = 1
	if strings.Contains(ansi.Strip(m.View()), "Proxies") {
		t.Fatal("test requires an initially off-screen proxy list")
	}
	if cmd := flowUpdate(m, flowKey("enter")); cmd != nil || f.Called("SelectNode") {
		t.Fatal("off-screen node was selected")
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Proxies") || !strings.Contains(view, "nl-1") {
		t.Fatalf("proxy list did not reveal the selected row:\n%s", view)
	}
	update(m, runCmd(flowUpdate(m, flowKey("enter"))))
	if !f.Called("SelectNode:proxy:nl-1") {
		t.Fatalf("visible proxy cannot be selected: %v", f.Calls)
	}
	update(m, tea.KeyMsg{Type: tea.KeyPgDown})
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Live traffic") {
		t.Fatalf("Page Down did not reveal the traffic panel:\n%s", view)
	}
}

func TestDashboardAtUsualSizeShowsBannerAndTraffic(t *testing.T) {
	m := fixtureModel(t) // 120x34, with TUN details and pending changes
	view := ansi.Strip(m.View())
	for _, want := range []string{"███████  ██████  ██████", "TUN       on", "Live traffic", "Unapplied changes"} {
		if !strings.Contains(view, want) {
			t.Fatalf("dashboard at 120x34 is missing %q:\n%s", want, view)
		}
	}
	for _, line := range asciiBanner {
		if ansi.StringWidth(line) != ansi.StringWidth(asciiBanner[0]) {
			t.Fatalf("banner rows must share one width: %q is %d, want %d",
				line, ansi.StringWidth(line), ansi.StringWidth(asciiBanner[0]))
		}
	}
}

func TestDashboardListsHostsByTotalTraffic(t *testing.T) {
	m := flowModel(&Fake{})
	update(m, apiMsg{key: "status", val: api.Status{State: "running"}})
	update(m, apiMsg{key: "connections", val: []api.Connection{
		{Host: "two.example", Upload: 150},
		{Host: "one.example", Download: 2024},
		{Host: "one.example", Upload: 24},
	}})
	view := ansi.Strip(m.View())
	a, b := strings.Index(view, "one.example  2.0 KiB"), strings.Index(view, "two.example  150 B")
	if !strings.Contains(view, "Active connections · 3") || a < 0 || b < 0 || a >= b {
		t.Fatalf("expected active count and hosts ranked by traffic:\n%s", view)
	}
}

func TestLayoutStaysActiveWhenProfileLoadFinishes(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = settingsDoc()
	m := flowModel(f)
	cmd := flowUpdate(m, flowKey("4"))
	update(m, flowKey("left"))
	update(m, runCmd(cmd))
	if m.settingsPage != settingsLayout || m.form != nil {
		t.Fatal("a late Profile response must not intercept keys on Layout")
	}
}
