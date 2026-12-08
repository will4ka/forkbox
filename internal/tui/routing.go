package tui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"forkbox/internal/api"
	"forkbox/internal/profile"
	"forkbox/internal/routing"
)

// Panes of the Routing tab, in header order.
const (
	routingPaneRules = iota
	routingPaneRule
	routingPaneGeo
)

// routingPaneTitles are the pane names in pane order.
var routingPaneTitles = []string{"Rules", "Rule editor", "Geo & rule-sets"}

// routingModel is the state of the Routing tab. The profile is loaded as a
// document, edited locally and written back on 's', so a half-finished edit
// never reaches the daemon.
type routingModel struct {
	doc    api.ProfileDoc
	prof   *profile.Profile
	loaded bool
	dirty  bool
	pane   int
	// cursor selects a rule in the Rules pane and, in the Geo pane, a row of
	// the installed list followed by the catalog list.
	cursor    int
	geoCursor int
	// editing is the index of the rule the open form writes, -1 for a new one.
	editing int
	saveErr string
	status  string
	catalog api.GeoCatalog
	sets    []api.RuleSetInfo
	// geoSearch narrows the catalog list of the Geo pane to the entries
	// matching it; installed rule-sets are never filtered.
	geoSearch    string
	geoSearching bool
	geoSearchIn  textinput.Model
}

// routingLoad is the payload of a finished Routing tab load.
type routingLoad struct {
	doc     api.ProfileDoc
	catalog api.GeoCatalog
	sets    []api.RuleSetInfo
}

// routingSaveResult reports what a profile save did; validation errors keep
// the local edits and are shown in the pane.
type routingSaveResult struct {
	doc      api.ProfileDoc
	errors   []string
	warnings []string
}

// finalOrder is the cycle of the routing final on 'f'.
var finalOrder = []string{"proxy", "direct", "block"}

// routingRules returns the rule list of the loaded profile.
func (m *Model) routingRules() []routing.Rule {
	if m.routing.prof == nil {
		return nil
	}
	return m.routing.prof.Routing.Rules
}

// routingRule returns the rule under the Rules pane cursor.
func (m *Model) routingRule() (routing.Rule, bool) {
	rules := m.routingRules()
	if len(rules) == 0 {
		return routing.Rule{}, false
	}
	return rules[clamp(m.routing.cursor, 0, len(rules)-1)], true
}

// routingFinal is the routing final as it will be saved.
func (m *Model) routingFinal() string {
	if m.routing.prof == nil {
		return ""
	}
	return string(m.routing.prof.Routing.Final)
}

// routingTargets are the outbound tags a rule may point at: the built-in
// direct and block, the proxy group and any other group of the profile.
func (m *Model) routingTargets() []string {
	out := []string{}
	seen := map[string]bool{}
	add := func(tag string) {
		if tag == "" || seen[tag] {
			return
		}
		seen[tag] = true
		out = append(out, tag)
	}
	for _, tag := range []string{"proxy", "direct", "block"} {
		add(tag)
	}
	if m.routing.prof != nil {
		for _, g := range m.routing.prof.Groups {
			add(g.Tag)
		}
	}
	return out
}

// Commands.

// cmdRoutingLoad fetches the active profile document, the geo catalog and the
// installed rule-sets; unsaved local edits win over a reload.
func (m *Model) cmdRoutingLoad() tea.Cmd {
	if m.routing.dirty {
		return nil
	}
	return func() tea.Msg {
		doc, err := m.api.ActiveProfileDoc(m.ctx)
		if err != nil {
			return apiMsg{"routingload", nil, err}
		}
		cat, err := m.api.GeoCatalog(m.ctx)
		if err != nil {
			return apiMsg{"routingload", nil, err}
		}
		sets, err := m.api.RuleSets(m.ctx)
		if err != nil {
			return apiMsg{"routingload", nil, err}
		}
		return apiMsg{"routingload", routingLoad{doc: doc, catalog: cat, sets: sets}, nil}
	}
}

// cmdRoutingSave validates the edited profile and writes it back with the
// ETag of the loaded document.
func (m *Model) cmdRoutingSave() tea.Cmd {
	if m.routing.prof == nil {
		return nil
	}
	doc := m.routing.doc
	p := m.routing.prof
	return func() tea.Msg {
		profile.Normalize(p)
		data, err := profile.Canonical(p)
		if err != nil {
			return apiMsg{"routingsave", nil, err}
		}
		yamlText := string(data)
		res, err := m.api.ValidateProfile(m.ctx, yamlText)
		if err != nil {
			return apiMsg{"routingsave", nil, err}
		}
		if len(res.Errors) > 0 {
			return apiMsg{"routingsave", routingSaveResult{errors: res.Errors}, nil}
		}
		saved, err := m.api.SaveProfile(m.ctx, doc.Name, yamlText, doc.ETag)
		if err != nil {
			return apiMsg{"routingsave", nil, err}
		}
		return apiMsg{"routingsave", routingSaveResult{doc: saved, warnings: res.Warnings}, nil}
	}
}

// cmdGeoDownload downloads one catalog rule-set.
func (m *Model) cmdGeoDownload(id string) tea.Cmd {
	return func() tea.Msg {
		ref, err := m.api.GeoDownload(m.ctx, []string{id})
		return apiMsg{"geodownload", geoResult{id: id, job: ref}, err}
	}
}

// cmdUpdateRuleSets updates every installed rule-set.
func (m *Model) cmdUpdateRuleSets() tea.Cmd {
	return func() tea.Msg {
		ref, err := m.api.UpdateRuleSets(m.ctx, nil)
		return apiMsg{"ruleupdate", ref, err}
	}
}

// cmdDeleteRuleSet removes one installed rule-set.
func (m *Model) cmdDeleteRuleSet(id string) tea.Cmd {
	return func() tea.Msg {
		err := m.api.DeleteRuleSet(m.ctx, id)
		return apiMsg{"rulesetdelete", id, err}
	}
}

// geoResult carries the id of a requested geo download and its job.
type geoResult struct {
	id  string
	job api.JobRef
}

// applyRoutingMsg folds the response of a Routing tab request into the model.
func (m *Model) applyRoutingMsg(msg apiMsg) tea.Cmd {
	switch msg.key {
	case "routingload":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		r, ok := msg.val.(routingLoad)
		if !ok {
			return nil
		}
		m.routing.load(r.doc, r.catalog, r.sets)
		return nil
	case "routingsave":
		if msg.err != nil {
			var ae *api.APIError
			if errors.As(msg.err, &ae) && ae.Status == 409 {
				m.routing.saveErr = "The profile changed on disk; press R to reload and lose these edits."
				return nil
			}
			return m.setErr(msg.err)
		}
		r, _ := msg.val.(routingSaveResult)
		if len(r.errors) > 0 {
			m.routing.saveErr = strings.Join(r.errors, "; ")
			m.routing.status = ""
			return nil
		}
		m.routing.saveErr = ""
		m.routing.dirty = false
		if r.doc.ETag != "" || r.doc.YAML != "" {
			m.routing.doc = r.doc
			if r.doc.YAML != "" {
				if p, err := profile.Parse([]byte(r.doc.YAML), r.doc.Name, r.doc.Name); err == nil {
					m.routing.prof = p
					m.routing.clampCursors()
				}
			}
		}
		m.routing.status = fmt.Sprintf("Profile %s saved; press A on Status to apply it.", r.doc.Name)
		m.flash(m.routing.status)
		return nil
	case "geodownload":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		r, _ := msg.val.(geoResult)
		if r.job.JobID != "" {
			m.jobs[r.job.JobID] = api.Job{ID: r.job.JobID, Kind: api.JobGeoDownload, State: api.JobRunning}
		}
		m.routing.status = "Downloading " + r.id + "…"
		m.flash(m.routing.status)
		return m.cmdRoutingLoad()
	case "ruleupdate":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		if ref, ok := msg.val.(api.JobRef); ok && ref.JobID != "" {
			m.jobs[ref.JobID] = api.Job{ID: ref.JobID, Kind: api.JobRuleSetsUpdate, State: api.JobRunning}
		}
		m.routing.status = "Updating every installed rule-set…"
		m.flash(m.routing.status)
		return m.cmdRoutingLoad()
	case "rulesetdelete":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		id, _ := msg.val.(string)
		m.routing.status = fmt.Sprintf("Rule-set %s removed.", id)
		m.flash(m.routing.status)
		return m.cmdRoutingLoad()
	}
	return nil
}

// load replaces the tab state with a fetched document.
func (r *routingModel) load(doc api.ProfileDoc, catalog api.GeoCatalog, sets []api.RuleSetInfo) {
	r.catalog, r.sets = catalog, sets
	if doc.YAML == "" {
		return
	}
	p, err := profile.Parse([]byte(doc.YAML), doc.Name, doc.Name)
	if err != nil {
		r.saveErr = err.Error()
		return
	}
	r.doc = doc
	r.prof = p
	r.loaded = true
	r.dirty = false
	r.clampCursors()
}

func (r *routingModel) clampCursors() {
	r.cursor = clamp(r.cursor, 0, len(r.rules())-1)
	r.geoCursor = clamp(r.geoCursor, 0, len(r.geoVisibleRows())-1)
}

// startGeoSearch opens the inline catalog search input.
func (r *routingModel) startGeoSearch() {
	if r.geoSearchIn.Placeholder == "" {
		r.geoSearchIn = textinput.New()
		r.geoSearchIn.Placeholder = "search rule-sets"
		r.geoSearchIn.Prompt = ""
	}
	r.geoSearching = true
	r.geoSearchIn.Focus()
}

// geoSearchKey handles a key while the catalog search input is open. enter
// keeps the filter with the cursor on the first match, esc clears it and
// restores the full catalog, every other key edits the query and moves the
// cursor onto the first match.
func (r *routingModel) geoSearchKey(msg tea.KeyMsg, k string) tea.Cmd {
	switch k {
	case "enter":
		r.geoSearching = false
		r.geoSearchIn.Blur()
		return nil
	case "esc":
		r.geoSearching = false
		r.geoSearchIn.Blur()
		r.geoSearchIn.SetValue("")
		r.geoSearch = ""
		r.clampCursors()
		return nil
	}
	var cmd tea.Cmd
	r.geoSearchIn, cmd = r.geoSearchIn.Update(msg)
	r.geoSearch = r.geoSearchIn.Value()
	r.geoCursor = len(r.sets) // the first catalog match
	r.clampCursors()
	return cmd
}

func (r *routingModel) rules() []routing.Rule {
	if r.prof == nil {
		return nil
	}
	return r.prof.Routing.Rules
}

// putRule writes a rule at idx, or appends it when idx is negative.
func (r *routingModel) putRule(idx int, rule routing.Rule) {
	if r.prof == nil {
		return
	}
	rules := r.prof.Routing.Rules
	if idx < 0 || idx >= len(rules) {
		rules = append(rules, rule)
		r.cursor = len(rules) - 1
	} else {
		rules[idx] = rule
		r.cursor = idx
	}
	r.prof.Routing.Rules = rules
	r.dirty = true
}

// deleteRule removes the rule at idx.
func (r *routingModel) deleteRule(idx int) bool {
	if r.prof == nil || idx < 0 || idx >= len(r.prof.Routing.Rules) {
		return false
	}
	rules := r.prof.Routing.Rules
	r.prof.Routing.Rules = append(rules[:idx:idx], rules[idx+1:]...)
	r.dirty = true
	r.clampCursors()
	return true
}

// moveRule shifts the rule at idx by delta, keeping the order the daemon
// evaluates: earlier rules win.
func (r *routingModel) moveRule(idx, delta int) bool {
	rules := r.rules()
	to := idx + delta
	if idx < 0 || idx >= len(rules) || to < 0 || to >= len(rules) {
		return false
	}
	rules[idx], rules[to] = rules[to], rules[idx]
	r.cursor = to
	r.dirty = true
	return true
}

// cycleFinal walks proxy, direct and block.
func (r *routingModel) cycleFinal() string {
	if r.prof == nil {
		return ""
	}
	cur := string(r.prof.Routing.Final)
	i := 0
	for j, v := range finalOrder {
		if v == cur {
			i = j
		}
	}
	next := finalOrder[(i+1)%len(finalOrder)]
	r.prof.Routing.Final = routing.Target(next)
	r.dirty = true
	return next
}

// Keys.

// handleRoutingKeys dispatches the keys of the Routing tab to its pane.
func (m *Model) handleRoutingKeys(k string) tea.Cmd {
	switch k {
	case "left", "[":
		return m.setRoutingPane((m.routing.pane + len(routingPaneTitles) - 1) % len(routingPaneTitles))
	case "right", "]":
		return m.setRoutingPane((m.routing.pane + 1) % len(routingPaneTitles))
	case "1", "2", "3":
		return m.setRoutingPane(int(k[0] - '1'))
	}
	if !m.routing.loaded && k != "R" {
		m.flash("Loading the active profile…")
		return nil
	}
	switch m.routing.pane {
	case routingPaneRules:
		return m.handleRoutingRulesKeys(k)
	case routingPaneRule:
		return m.handleRoutingRulePaneKeys(k)
	case routingPaneGeo:
		return m.handleRoutingGeoKeys(k)
	}
	return nil
}

// setRoutingPane switches pane; the rule pane opens the form of the selected
// rule, so moving into it is the same as pressing enter in the rules list.
func (m *Model) setRoutingPane(n int) tea.Cmd {
	m.routing.pane = n
	if n == routingPaneRule && m.routing.loaded && m.form == nil {
		m.openRoutingRuleForm(m.routing.cursor)
	}
	return nil
}

func (m *Model) handleRoutingRulesKeys(k string) tea.Cmd {
	r := &m.routing
	switch k {
	case "j", "down":
		r.cursor = clamp(r.cursor+1, 0, len(r.rules())-1)
	case "k", "up":
		r.cursor = clamp(r.cursor-1, 0, len(r.rules())-1)
	case "g":
		r.cursor = 0
	case "G":
		r.cursor = clamp(len(r.rules())-1, 0, len(r.rules())-1)
	case "n":
		m.openRoutingRuleForm(-1)
	case "enter":
		m.openRoutingRuleForm(r.cursor)
	case "d":
		if rule, ok := m.routingRule(); ok {
			m.confirm = &confirmState{
				kind: "delrule",
				text: fmt.Sprintf("Delete rule %d (%s)?", r.cursor+1, ruleSummary(rule)),
				arg:  strconv.Itoa(r.cursor),
			}
		}
	case "J":
		if !r.moveRule(r.cursor, 1) {
			m.flash("The rule is already last.")
		}
	case "K":
		if !r.moveRule(r.cursor, -1) {
			m.flash("The rule is already first.")
		}
	case "f":
		m.flash("Final route: " + r.cycleFinal())
	case "s":
		return m.cmdRoutingSave()
	case "u":
		return nil
	case "r":
		return m.cmdUpdateRuleSets()
	case "D":
		m.routing.pane = routingPaneGeo
		m.flash("Geo pane: enter downloads the highlighted catalog entry.")
	case "R":
		return m.cmdRoutingLoad()
	}
	return nil
}

func (m *Model) handleRoutingRulePaneKeys(k string) tea.Cmd {
	switch k {
	case "n":
		m.openRoutingRuleForm(-1)
	case "enter", "e":
		m.openRoutingRuleForm(m.routing.cursor)
	}
	return nil
}

func (m *Model) handleRoutingGeoKeys(k string) tea.Cmd {
	r := &m.routing
	rows := r.geoVisibleRows()
	switch k {
	case "j", "down":
		r.geoCursor = clamp(r.geoCursor+1, 0, len(rows)-1)
	case "k", "up":
		r.geoCursor = clamp(r.geoCursor-1, 0, len(rows)-1)
	case "g":
		r.geoCursor = 0
	case "G":
		r.geoCursor = clamp(len(rows)-1, 0, len(rows)-1)
	case "/":
		r.startGeoSearch()
	case "enter":
		row, ok := r.geoRow()
		if !ok {
			return nil
		}
		if row.installed {
			m.flash(row.id + " is already installed; r updates it.")
			return nil
		}
		return m.cmdGeoDownload(row.id)
	case "d", "x":
		row, ok := r.geoRow()
		if !ok || !row.installed {
			m.flash("Only an installed rule-set can be removed.")
			return nil
		}
		m.confirm = &confirmState{
			kind: "delruleset",
			text: "Delete rule-set " + row.id + "?",
			arg:  row.id,
		}
	case "u":
		return m.cmdUpdateRuleSets()
	case "r":
		return m.cmdRoutingLoad()
	}
	return nil
}

// confirmDeleteRule performs a confirmed rule deletion; the arg is the index
// as stored in the confirmation.
func (m *Model) confirmDeleteRule(arg string) tea.Cmd {
	idx, err := strconv.Atoi(arg)
	if err != nil || !m.routing.deleteRule(idx) {
		return nil
	}
	m.flash(fmt.Sprintf("Rule %d removed; press s to save the profile.", idx+1))
	return nil
}

// Rule form.

// openRoutingRuleForm opens the add or edit form. idx is -1 for a new rule.
func (m *Model) openRoutingRuleForm(idx int) {
	if m.routing.prof == nil {
		m.flash("The profile is not loaded yet.")
		return
	}
	rule := routing.Rule{Target: routing.Target("proxy")}
	if idx >= 0 {
		rules := m.routingRules()
		if idx >= len(rules) {
			return
		}
		rule = routing.Clone(rules[idx])
	}
	m.routing.editing = idx

	targets := m.routingTargets()
	target := string(rule.Target)
	if target == "" {
		target = "proxy"
	}
	targets = appendMissing(targets, target)

	title := "Add rule"
	if idx >= 0 {
		title = fmt.Sprintf("Edit rule %d", idx+1)
	}
	fields := []field{
		{Kind: fInfo, Label: "Matchers", Note: "one value per line; empty fields are skipped"},
		{Kind: fText, Label: "Domain suffixes", Note: "example.com and its subdomains", Value: joinValues(rule.DomainSuffix)},
		{Kind: fText, Label: "Domain keywords", Note: "plain substring of the domain", Value: joinValues(rule.DomainKeyword)},
		{Kind: fText, Label: "Domain regex", Note: "regular expression on the domain", Value: joinValues(rule.DomainRegex)},
		{Kind: fText, Label: "IP CIDR", Note: "10.0.0.0/8, one per line", Value: joinValues(rule.IPCIDR)},
		{Kind: fMulti, Label: "Rule sets", Note: "enter opens the catalog", Value: joinValues(rule.RuleSet), Choices: m.ruleSetChoices()},
		{Kind: fMulti, Label: "Protocols", Note: "sniffed protocols", Value: strings.Join(rule.Protocol, ", "), Split: ", ", Options: sniffProtocols},
		{Kind: fMulti, Label: "Apps", Note: "binary name, path or dir/ prefix; enter opens the picker", Value: joinValues(rule.Process), Choices: m.appChoices(), Free: true},
		{Kind: fToggle, Label: "Private IP", Note: "match private and loopback addresses", Value: yesNo(rule.IPIsPrivate)},
		{Kind: fInfo, Label: "Action"},
		{Kind: fSelect, Label: "Target", Note: "proxy group, direct or block", Value: target, Options: targets},
	}
	f := newForm(title, fields)
	f.Save = func(m *Model) tea.Cmd {
		next := routing.Rule{
			ID:            rule.ID,
			Disabled:      rule.Disabled,
			Preset:        rule.Preset,
			Geo:           rule.Geo,
			DNS:           rule.DNS,
			DomainSuffix:  splitValues(f.value("Domain suffixes")),
			DomainKeyword: splitValues(f.value("Domain keywords")),
			DomainRegex:   splitValues(f.value("Domain regex")),
			IPCIDR:        splitValues(f.value("IP CIDR")),
			Protocol:      splitList(f.value("Protocols")),
			Process:       splitValues(f.value("Apps")),
			IPIsPrivate:   f.value("Private IP") == "yes",
			RuleSet:       splitValues(f.value("Rule sets")),
			Target:        routing.Target(f.value("Target")),
		}
		if next.ID == "" {
			next.ID = routing.NewID()
		}
		if !ruleHasMatcher(next) {
			f.errText = "A rule needs at least one matcher: a domain, an IP range, a rule-set, a protocol, an app or private IP."
			return nil
		}
		m.routing.putRule(idx, next)
		m.routing.pane = routingPaneRules
		m.form = nil
		m.flash(fmt.Sprintf("Rule %d ready; press s to save the profile.", m.routing.cursor+1))
		return nil
	}
	m.form = f
}

// sniffProtocols are the sniffed protocol names a rule may match; the list
// follows the sniffers sing-box offers.
var sniffProtocols = []string{"dns", "http", "tls", "quic", "grpc", "stuns", "dtls", "ssh", "rar", "bittorrent"}

// ruleSetChoices are the rows of the Rule sets picker: the installed
// rule-sets first, then every catalog entry that is not installed yet, in the
// order the Geo pane lists them. An entry that is not installed is downloaded
// when the profile is applied, so the whole catalog is offered.
func (m *Model) ruleSetChoices() []pickerItem {
	rows := m.routing.geoRows()
	out := make([]pickerItem, 0, len(rows))
	for _, row := range rows {
		parts := make([]string, 0, 3)
		for _, s := range []string{row.kind, row.title} {
			if s = strings.TrimSpace(s); s != "" {
				parts = append(parts, s)
			}
		}
		if row.size > 0 {
			parts = append(parts, formatBytes(row.size))
		}
		it := pickerItem{id: row.id, text: strings.Join(parts, " · "), note: "downloaded on apply"}
		if row.installed {
			it.note = "installed"
		}
		out = append(out, it)
	}
	return out
}

// ruleHasMatcher reports whether a rule would match anything.
func ruleHasMatcher(r routing.Rule) bool {
	return r.Geo != nil || r.IPIsPrivate || len(r.DomainSuffix) > 0 || len(r.DomainKeyword) > 0 ||
		len(r.DomainRegex) > 0 || len(r.IPCIDR) > 0 || len(r.RuleSet) > 0 || len(r.Protocol) > 0 ||
		len(r.Process) > 0
}

// ruleSummary renders the matchers of a rule on one line.
func ruleSummary(r routing.Rule) string {
	var parts []string
	if len(r.DomainSuffix) > 0 {
		parts = append(parts, "domain_suffix: "+strings.Join(r.DomainSuffix, ", "))
	}
	if len(r.DomainKeyword) > 0 {
		parts = append(parts, "domain_keyword: "+strings.Join(r.DomainKeyword, ", "))
	}
	if len(r.DomainRegex) > 0 {
		parts = append(parts, "domain_regex: "+strings.Join(r.DomainRegex, ", "))
	}
	if len(r.IPCIDR) > 0 {
		parts = append(parts, "ip_cidr: "+strings.Join(r.IPCIDR, ", "))
	}
	if r.IPIsPrivate {
		parts = append(parts, "ip_is_private")
	}
	if len(r.RuleSet) > 0 {
		parts = append(parts, "rule_set: "+strings.Join(r.RuleSet, ", "))
	}
	if len(r.Protocol) > 0 {
		parts = append(parts, "protocol: "+strings.Join(r.Protocol, ", "))
	}
	if len(r.Process) > 0 {
		parts = append(parts, "process: "+strings.Join(r.Process, ", "))
	}
	if r.Geo != nil {
		geo := "geo: " + r.Geo.Code
		if len(r.Geo.Kinds) > 0 {
			geo += " (" + strings.Join(r.Geo.Kinds, ", ") + ")"
		}
		parts = append(parts, geo)
	}
	if len(parts) == 0 {
		return "no matcher"
	}
	out := strings.Join(parts, ", ")
	if r.Disabled {
		out += " (disabled)"
	}
	return out
}
