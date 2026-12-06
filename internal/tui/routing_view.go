package tui

import (
	"fmt"
	"strconv"
	"strings"

	"forklient/internal/api"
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
			"Press r to load it.",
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
		"a adds, enter edits, d deletes, J/K move the rule; the list is evaluated top to bottom."),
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
	if avail < 1 {
		avail = 1
	}
	table := textTable([]string{"#", "Matchers", "Target"}, []int{3, 52, 12}, rows, r.cursor, w)
	if len(table) > avail {
		table = table[:avail]
	}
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
			"Press a to add one, or pick a rule in the Rules pane and press enter.",
		}, w, h)
	}
	rule := rules[i]
	lines := []string{
		styleFocused.Render(fmt.Sprintf("Rule %d of %d", i+1, len(rules))),
		fieldLine("Matchers", ruleSummary(rule)),
		fieldLine("Target", string(rule.Target)),
		"",
		styleDim.Render("Press enter to edit this rule, a to add one, s to save the profile."),
	}
	return fitLines(lines, w, h)
}

// routingGeoPane lists the installed rule-sets on top and the catalog entries
// that are not installed below; enter downloads a catalog entry.
func (m *Model) routingGeoPane(w, h int) []string {
	r := &m.routing
	installed := r.sets
	catalog := r.missingCatalog()

	head := []string{
		styleDim.Render(fmt.Sprintf("Installed rule-sets: %d", len(installed))),
		"",
	}
	var rows [][]string
	for _, s := range installed {
		rows = append(rows, []string{s.ID, r.geoKind(s.ID), formatBytes(s.Size), s.ModTime.Local().Format("02 Jan 15:04")})
	}
	if len(rows) == 0 {
		head = append(head, styleDim.Render("None installed: pick an entry below to download one."))
		head = append(head, "")
	}
	catalogHead := []string{
		"",
		styleDim.Render(fmt.Sprintf("Catalog: %d available, enter downloads", len(catalog))),
		"",
	}
	var crows [][]string
	for _, it := range catalog {
		crows = append(crows, []string{it.ID, string(it.Kind), orDash(it.Title), formatBytes(it.Size)})
	}
	if len(crows) == 0 {
		catalogHead = append(catalogHead, styleDim.Render("Everything is installed."))
		catalogHead = append(catalogHead, "")
	}

	// Split the room: the installed table gets at most half of the pane, the
	// catalog the rest.
	avail := h - len(catalogHead)
	if avail < 2 {
		avail = 2
	}
	instH := min(len(head)+len(rows), max(1, avail/2))
	catalogH := max(1, avail-instH)

	out := append([]string{}, head...)
	if len(rows) > 0 {
		t := textTable([]string{"ID", "Kind", "Size", "Updated"}, []int{20, 9, 10, 14}, rows, r.geoCursor, w)
		if len(t) > instH-len(head) {
			t = t[:instH-len(head)]
		}
		out = append(out, t...)
	}
	out = append(out, catalogHead...)
	if len(crows) > 0 {
		t := textTable([]string{"ID", "Kind", "Title", "Size"}, []int{20, 9, 26, 10}, crows, r.geoCursor-len(installed), w)
		if len(t) > catalogH {
			t = t[:catalogH]
		}
		out = append(out, t...)
	}
	out = append(out, "", styleDim.Render("d removes an installed rule-set, u updates every one of them."))
	return fitLines(out, w, h)
}

// missingCatalog returns the catalog entries that are not installed.
func (r *routingModel) missingCatalog() []api.GeoItem {
	var out []api.GeoItem
	for _, it := range r.catalogItems() {
		if !it.Installed {
			out = append(out, it)
		}
	}
	return out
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

// geoRows returns the installed rule-sets followed by the downloadable
// catalog entries, in the order the cursor walks them.
func (r *routingModel) geoRows() []geoRow {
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
		rows = append(rows, geoRow{id: it.ID, kind: it.Kind, title: it.Title, size: it.Size})
	}
	return rows
}

// geoRow returns the row under the Geo pane cursor.
func (r *routingModel) geoRow() (geoRow, bool) {
	rows := r.geoRows()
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
