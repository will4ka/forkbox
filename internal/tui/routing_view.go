package tui

import (
	"fmt"
	"strconv"
	"strings"

	"forkbox/internal/api"
)

// Routing tab: three panes switched with left/right or 1/2/3.

// routingContent renders the inside of the body frame: the pane bar, the pane
// body and the status line.
func (m *Model) routingContent(w, h int) []string {
	head := m.routingPaneBar(w)
	body := m.routingPaneBody(w, max(3, h-len(head)-1))
	out := append([]string{}, head...)
	out = append(out, body...)
	out = append(out, m.routingStatusLine(w))
	return fitLines(out, w, h)
}

// routingPaneBar is the pane switcher: one bracketed pane name per pane, the
// active one accented.
func (m *Model) routingPaneBar(w int) []string {
	parts := make([]string, 0, len(routingPaneTitles))
	for i, t := range routingPaneTitles {
		seg := fmt.Sprintf("[%d %s]", i+1, t)
		if i == m.routing.pane {
			seg = styleTabOn.Render(seg)
		} else {
			seg = styleTab.Render(seg)
		}
		parts = append(parts, seg)
	}
	return []string{fitWidth(strings.Join(parts, "  "), w)}
}

// routingStatusLine reports unsaved changes, a validation error or the last
// action, in that order.
func (m *Model) routingStatusLine(w int) string {
	r := &m.routing
	switch {
	case r.saveErr != "":
		return styleErr.Render("Validation: " + r.saveErr)
	case r.dirty:
		return styleWarn.Render("Unsaved changes: press [s] to validate and save.")
	case r.status != "":
		return styleDim.Render(r.status)
	}
	return ""
}

// routingPaneBody renders the pane under the cursor.
func (m *Model) routingPaneBody(w, h int) []string {
	if !m.routing.loaded {
		return fitLines([]string{
			styleDim.Render("The active profile is not loaded yet."),
			"",
			"Press R to load it.",
		}, w, h)
	}
	switch m.routing.pane {
	case routingPaneRules:
		return m.routingRulesPane(w, h)
	case routingPaneRule:
		return m.routingRulePane(w, h)
	case routingPaneGeo:
		return m.routingGeoPane(w, h)
	}
	return nil
}

// routingRulesPane is the ordered rule table plus the routing final.
func (m *Model) routingRulesPane(w, h int) []string {
	r := &m.routing
	final := orDash(m.routingFinal())
	head := []string{
		fieldLine("Final route", final),
		styleDim.Render("Press [f] to cycle: proxy, direct, block."),
		"",
	}
	tail := []string{"", styleDim.Render(
		"n adds, enter edits, d deletes, J/K move the rule; the list is evaluated top to bottom."),
	}
	rows := make([][]string, 0, len(r.rules()))
	for i, rule := range r.rules() {
		rows = append(rows, []string{strconv.Itoa(i + 1), ruleSummary(rule), string(rule.Target)})
	}
	if len(rows) == 0 {
		head = append(head, styleDim.Render("No rules yet: every connection follows the final route."))
		head = append(head, "")
	}
	avail := h - len(head) - len(tail)
	if avail < 2 {
		avail = 2
	}
	table, _ := textTableWindow([]string{"#", "Matchers", "Target"}, []int{3, 52, 12}, rows, r.cursor, w, avail)
	out := append([]string{}, head...)
	out = append(out, table...)
	out = append(out, tail...)
	return fitLines(out, w, h)
}

// routingRulePane is the editor pane: it shows the rule the form will write.
func (m *Model) routingRulePane(w, h int) []string {
	r := &m.routing
	if m.form != nil {
		return fitLines([]string{
			styleDim.Render("The form is open above: ctrl+s saves, esc cancels."),
		}, w, h)
	}
	i := r.cursor
	rules := r.rules()
	if i < 0 || i >= len(rules) {
		return fitLines([]string{
			styleDim.Render("No rule selected."),
			"",
			"Press n to add one, or pick a rule in the Rules pane and press enter.",
		}, w, h)
	}
	rule := rules[i]
	lines := []string{
		styleFocused.Render(fmt.Sprintf("Rule %d of %d", i+1, len(rules))),
		fieldLine("Matchers", ruleSummary(rule)),
		fieldLine("Target", string(rule.Target)),
		"",
		styleDim.Render("Press enter to edit this rule, n to add one, s to save the profile."),
	}
	return fitLines(lines, w, h)
}

// routingGeoPane lists the installed rule-sets on top and the catalog entries
// that are not installed below; enter downloads a catalog entry. Both lists
// are windowed so the highlighted row is always inside the pane, and '/' / a
// query narrow the catalog to the entries whose id, kind or title match.
func (m *Model) routingGeoPane(w, h int) []string {
	r := &m.routing
	installed := r.sets
	rows := r.geoVisibleRows()

	var instRows, catRows [][]string
	for i, row := range rows {
		if i < len(installed) {
			instRows = append(instRows, []string{row.id, row.kind, formatBytes(row.size), row.updated})
			continue
		}
		catRows = append(catRows, []string{row.id, row.kind, orDash(row.title), formatBytes(row.size)})
	}

	head := []string{styleDim.Render(fmt.Sprintf("Installed rule-sets: %d", len(installed)))}
	if r.geoSearching {
		head = append(head, "Search: "+r.geoSearchIn.View())
	} else if r.geoSearch != "" {
		head = append(head, styleDim.Render("Search: "+r.geoSearch+" · esc clears"))
	}
	head = append(head, "")

	total := len(r.geoRowsMatching("")) - len(installed)
	summary := fmt.Sprintf("Catalog: %d available, enter downloads", len(catRows))
	if r.geoSearch != "" {
		summary = fmt.Sprintf("Catalog: %d of %d match %q, enter downloads", len(catRows), total, r.geoSearch)
	}
	catalogHead := []string{"", styleDim.Render(summary), ""}
	footer := []string{"", styleDim.Render("x or d removes an installed rule-set, r updates every one of them.")}

	// The installed list gets at most half of the room left; the catalog
	// takes whatever is left over, minus its own headings and the footer.
	avail := h - len(head) - len(catalogHead) - len(footer)
	if avail < 2 {
		avail = 2
	}
	instH := min(len(instRows)+1, max(2, avail/2))

	out := append([]string{}, head...)
	if len(instRows) > 0 {
		t, _ := textTableWindow([]string{"ID", "Kind", "Size", "Updated"},
			[]int{20, 9, 10, 14}, instRows, r.geoCursor, w, instH)
		out = append(out, t...)
	} else {
		out = append(out, styleDim.Render("None installed: pick an entry below to download one."), "")
	}
	out = append(out, catalogHead...)
	catH := h - len(out) - len(footer)
	if catH < 2 {
		catH = 2
	}
	if len(catRows) > 0 {
		t, _ := textTableWindow([]string{"ID", "Kind", "Title", "Size"},
			[]int{20, 9, 26, 10}, catRows, r.geoCursor-len(installed), w, catH)
		out = append(out, t...)
	} else {
		out = append(out, styleDim.Render("No catalog entry matches the search."))
	}
	out = append(out, footer...)
	return fitLines(out, w, h)
}

// geoItemMatches reports whether q, already lowercased, is a substring of the
// id, kind or title of a catalog entry.
func geoItemMatches(it api.GeoItem, q string) bool {
	return contains(lower(it.ID), q) || contains(lower(it.Kind), q) || contains(lower(it.Title), q)
}

// catalogItems flattens the catalog into one list: countries first, then
// categories.
func (r *routingModel) catalogItems() []api.GeoItem {
	out := make([]api.GeoItem, 0, len(r.catalog.Countries)+len(r.catalog.Categories))
	out = append(out, r.catalog.Countries...)
	out = append(out, r.catalog.Categories...)
	return out
}

// geoRow is one selectable row of the Geo pane: an installed rule-set or a
// catalog entry that is not installed.
type geoRow struct {
	id        string
	kind      string
	title     string
	size      int64
	updated   string
	installed bool
}

// geoRows returns the installed rule-sets followed by every downloadable
// catalog entry, in the order the cursor walks them.
func (r *routingModel) geoRows() []geoRow {
	return r.geoRowsMatching("")
}

// geoVisibleRows is geoRows narrowed to the catalog entries that match the
// geo search; installed rows are always listed.
func (r *routingModel) geoVisibleRows() []geoRow {
	return r.geoRowsMatching(r.geoSearch)
}

// geoRowsMatching builds the cursor order: installed rule-sets first, then
// the catalog entries that are not installed and whose id, kind or title
// contains query.
func (r *routingModel) geoRowsMatching(query string) []geoRow {
	q := lower(strings.TrimSpace(query))
	rows := make([]geoRow, 0, len(r.sets))
	for _, s := range r.sets {
		rows = append(rows, geoRow{
			id:        s.ID,
			kind:      r.geoKind(s.ID),
			title:     r.geoTitle(s.ID),
			size:      s.Size,
			updated:   s.ModTime.Local().Format("02 Jan 15:04"),
			installed: true,
		})
	}
	for _, it := range r.catalogItems() {
		if it.Installed {
			continue
		}
		if q != "" && !geoItemMatches(it, q) {
			continue
		}
		rows = append(rows, geoRow{id: it.ID, kind: it.Kind, title: it.Title, size: it.Size})
	}
	return rows
}

// geoRow returns the row under the Geo pane cursor.
func (r *routingModel) geoRow() (geoRow, bool) {
	rows := r.geoVisibleRows()
	if len(rows) == 0 {
		return geoRow{}, false
	}
	return rows[clamp(r.geoCursor, 0, len(rows)-1)], true
}

// geoItem returns the catalog entry with the given id.
func (r *routingModel) geoItem(id string) (api.GeoItem, bool) {
	for _, it := range r.catalogItems() {
		if it.ID == id {
			return it, true
		}
	}
	return api.GeoItem{}, false
}

// geoKind names what a rule-set matches: ips, domains or a custom set.
func (r *routingModel) geoKind(id string) string {
	if it, ok := r.geoItem(id); ok && it.Kind != "" {
		return it.Kind
	}
	switch {
	case strings.HasPrefix(id, "geoip-"):
		return "ips"
	case strings.HasPrefix(id, "geosite-"):
		return "domains"
	}
	return "custom"
}

// geoTitle is the human name of a catalog entry, empty when unknown.
func (r *routingModel) geoTitle(id string) string {
	if it, ok := r.geoItem(id); ok {
		return it.Title
	}
	return ""
}

// Small helpers.

// splitValues splits a textarea value into trimmed non-empty lines.
func splitValues(s string) []string {
	out := []string{}
	for _, line := range strings.Split(s, "\n") {
		if v := strings.TrimSpace(line); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// splitList splits a comma or space separated list.
func splitList(s string) []string {
	out := []string{}
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if v := strings.TrimSpace(f); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// joinValues renders a value list as one entry per line for the form.
func joinValues(v []string) string { return strings.Join(v, "\n") }

// appendMissing adds want to list unless it is already there.
func appendMissing(list []string, want string) []string {
	for _, v := range list {
		if v == want {
			return list
		}
	}
	return append(list, want)
}
