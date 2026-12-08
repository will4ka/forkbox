package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"forkbox/internal/api"
)

// numberRows builds a table of n numbered rows.
func numberRows(n int) [][]string {
	rows := make([][]string, n)
	for i := range rows {
		rows[i] = []string{fmt.Sprintf("row-%03d", i)}
	}
	return rows
}

// TestTextTableWindowKeepsSelectionVisible checks that a 500-row table in a
// ten-line window always shows the selected row, at the top, the middle and
// the end, with the "more above"/"more below" counts around it.
func TestTextTableWindowKeepsSelectionVisible(t *testing.T) {
	rows := numberRows(500)
	headers, widths := []string{"ID"}, []int{12}
	const height = 10

	for _, sel := range []int{0, 250, 499} {
		lines, first := textTableWindow(headers, widths, rows, sel, 40, height)
		if len(lines) > height {
			t.Fatalf("selected %d: %d lines, want at most %d", sel, len(lines), height)
		}
		if first < 0 || first >= len(rows) {
			t.Fatalf("selected %d: first visible row %d is outside the table", sel, first)
		}
		if sel < first {
			t.Fatalf("selected %d above the first visible row %d", sel, first)
		}
		want := styleOK.Render(cells(rows[sel], widths))
		found := false
		for _, l := range lines[1:] {
			if l == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("selected %d is not highlighted inside the window:\n%s",
				sel, ansi.Strip(strings.Join(lines, "\n")))
		}
		if !strings.Contains(strings.Join(lines, "\n"), fmt.Sprintf("row-%03d", sel)) {
			t.Fatalf("selected %d is not drawn", sel)
		}
	}

	// The top of the list has no context above, the middle has both, the end
	// only above.
	top, _ := textTableWindow(headers, widths, rows, 0, 40, height)
	if strings.Contains(ansi.Strip(top[1]), "more above") {
		t.Fatalf("the top window claims rows above: %q", ansi.Strip(top[1]))
	}
	if !strings.Contains(ansi.Strip(top[len(top)-1]), "more below") {
		t.Fatalf("the top window has no 'more below': %q", ansi.Strip(top[len(top)-1]))
	}
	mid, _ := textTableWindow(headers, widths, rows, 250, 40, height)
	if !strings.Contains(ansi.Strip(mid[1]), "more above") {
		t.Fatalf("the middle window has no 'more above': %q", ansi.Strip(mid[1]))
	}
	if !strings.Contains(ansi.Strip(mid[len(mid)-1]), "more below") {
		t.Fatalf("the middle window has no 'more below': %q", ansi.Strip(mid[len(mid)-1]))
	}
	end, first := textTableWindow(headers, widths, rows, 499, 40, height)
	if !strings.Contains(ansi.Strip(end[1]), "more above") {
		t.Fatalf("the end window has no 'more above': %q", ansi.Strip(end[1]))
	}
	if strings.Contains(ansi.Strip(strings.Join(end, "\n")), "more below") {
		t.Fatal("the end window claims rows below")
	}
	if !strings.Contains(ansi.Strip(end[len(end)-1]), "row-499") {
		t.Fatalf("the last row is not the last visible line: %q", ansi.Strip(end[len(end)-1]))
	}
	if first+len(end)-3 != 499 { // header, "more above" line, then the rows
		t.Fatalf("the end window starts at %d with %d lines", first, len(end))
	}

	// The old textTable keeps rendering every row.
	if got := len(textTable(headers, widths, rows, 3, 40)); got != len(rows)+1 {
		t.Fatalf("textTable returned %d lines, want %d", got, len(rows)+1)
	}
}

// geoFake has one installed rule-set and a small catalog around it.
func geoFake() *Fake {
	f := &Fake{}
	f.Set.Doc = routingDoc()
	f.Set.Catalog = api.GeoCatalog{
		Countries: []api.GeoItem{
			{ID: "geoip-ru", Code: "ru", Kind: "ips", Title: "Russia", Installed: true},
			{ID: "geoip-cn", Code: "cn", Kind: "ips", Title: "China"},
		},
		Categories: []api.GeoItem{
			{ID: "geosite-category-ads-all", Kind: "domains", Title: "Advertising"},
			{ID: "geosite-ru", Kind: "domains", Title: "Russia domains"},
		},
	}
	f.Set.RuleSets = []api.RuleSetInfo{{ID: "geoip-ru", Size: 1024, ModTime: fixedNow()}}
	return f
}

// TestRoutingGeoSearchFiltersCatalog types a query into the Geo panel search,
// checks the filter landed on the first match, then enter keeps it and esc
// restores the full catalog.
func TestRoutingGeoSearchFiltersCatalog(t *testing.T) {
	m := flowModel(geoFake())
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	loadRouting(t, m)
	flowUpdate(m, flowKey("2"))

	if got := len(m.routing.geoVisibleRows()); got != 4 { // installed plus three
		t.Fatalf("geo rows = %d, want 4", got)
	}

	flowUpdate(m, flowKey("/"))
	if !m.routing.geoSearching {
		t.Fatal("'/' did not open the geo search")
	}
	for _, r := range "ads" {
		flowUpdate(m, flowKey(string(r)))
	}
	if got := m.routing.geoSearch; got != "ads" {
		t.Fatalf("geo search = %q, want ads", got)
	}
	if got := len(m.routing.geoVisibleRows()); got != 2 { // installed plus the match
		t.Fatalf("filtered rows = %d, want 2", got)
	}
	row, ok := m.routing.geoRow()
	if !ok || row.id != "geosite-category-ads-all" {
		t.Fatalf("cursor row = %+v, want the ads entry", row)
	}

	pane := ansi.Strip(strings.Join(m.routingGeoPane(100, 24), "\n"))
	if strings.Contains(pane, "geoip-cn") {
		t.Fatalf("a non-matching catalog row is still listed:\n%s", pane)
	}
	if !strings.Contains(pane, "geosite-category-ad") || !strings.Contains(pane, "geoip-ru") {
		t.Fatalf("the pane lost a matching or an installed row:\n%s", pane)
	}
	if !strings.Contains(pane, `1 of 3 match "ads"`) {
		t.Fatalf("the pane does not report the filter:\n%s", pane)
	}

	flowUpdate(m, flowKey("enter"))
	if m.routing.geoSearching {
		t.Fatal("enter did not accept the filter")
	}
	if m.routing.geoSearch != "ads" {
		t.Fatalf("enter cleared the filter: %q", m.routing.geoSearch)
	}
	if row, _ := m.routing.geoRow(); row.id != "geosite-category-ads-all" {
		t.Fatalf("after enter the cursor sits on %q", row.id)
	}

	// A second '/' reopens the search so esc can drop the accepted filter.
	flowUpdate(m, flowKey("/"))
	if !m.routing.geoSearching {
		t.Fatal("'/' did not reopen the geo search on a filtered list")
	}
	if got := m.routing.geoSearchIn.Value(); got != "ads" {
		t.Fatalf("the search input does not start from the filter: %q", got)
	}
	flowUpdate(m, flowKey("esc"))
	if m.routing.geoSearch != "" {
		t.Fatalf("esc kept the filter: %q", m.routing.geoSearch)
	}
	if got := len(m.routing.geoVisibleRows()); got != 4 {
		t.Fatalf("after esc there are %d rows, want 4", got)
	}
	if pane := ansi.Strip(strings.Join(m.routingGeoPane(100, 24), "\n")); !strings.Contains(pane, "geoip-cn") {
		t.Fatalf("esc did not restore the catalog:\n%s", pane)
	}
}

// TestRoutingGeoPaneKeepsCursorVisible scrolls a 100-entry catalog to the end
// with G and checks the highlighted last row is inside the rendered pane.
func TestRoutingGeoPaneKeepsCursorVisible(t *testing.T) {
	f := &Fake{}
	f.Set.Doc = routingDoc()
	items := make([]api.GeoItem, 100)
	for i := range items {
		items[i] = api.GeoItem{ID: fmt.Sprintf("geoip-c%03d", i), Kind: "ips", Title: fmt.Sprintf("Country %03d", i)}
	}
	f.Set.Catalog = api.GeoCatalog{Countries: items}
	m := flowModel(f)
	m.tab = tabSettings
	m.settingsPage = settingsRouting
	loadRouting(t, m)
	flowUpdate(m, flowKey("2"))
	flowUpdate(m, flowKey("G"))

	if got := m.routing.geoCursor; got != 99 {
		t.Fatalf("cursor = %d, want 99", got)
	}
	lines := m.routingGeoPane(110, 30)
	joined := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "geoip-c099") {
		t.Fatalf("the last catalog row is not inside the pane:\n%s", joined)
	}
	if strings.Contains(joined, "more below") {
		t.Fatal("the window claims rows below the cursor at the end of the list")
	}
	if !strings.Contains(joined, "more above") {
		t.Fatal("the window has no 'more above' count at the end of the list")
	}
	okPrefix := strings.SplitN(styleOK.Render("x"), "x", 2)[0]
	highlighted := false
	for _, l := range lines {
		if strings.HasPrefix(l, okPrefix) && strings.Contains(ansi.Strip(l), "geoip-c099") {
			highlighted = true
			break
		}
	}
	if !highlighted {
		t.Fatalf("the last row is not the highlighted one:\n%s", joined)
	}

	// g returns to the top and nothing is cut off above.
	flowUpdate(m, flowKey("g"))
	if got := m.routing.geoCursor; got != 0 {
		t.Fatalf("after g cursor = %d, want 0", got)
	}
	joined = ansi.Strip(strings.Join(m.routingGeoPane(110, 30), "\n"))
	if strings.Contains(joined, "more above") {
		t.Fatalf("after g the pane claims rows above:\n%s", joined)
	}
	if !strings.Contains(joined, "geoip-c000") {
		t.Fatalf("after g the first row is not visible:\n%s", joined)
	}
}
