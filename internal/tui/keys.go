package tui

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"forkbox/internal/subscription"

	"forkbox/internal/api"
	"forkbox/internal/profile"
	"forkbox/internal/routing"
)

// handleKey dispatches a key that is not consumed by a text input.
func (m *Model) handleKey(k string) tea.Cmd {
	if m.help {
		switch k {
		case "?", "esc":
			m.help = false
		case "q", "ctrl+c":
			return tea.Quit
		}
		return nil
	}
	if m.confirm != nil {
		return m.handleConfirm(k)
	}
	if m.groupDetail {
		return m.handleGroupDetail(k)
	}

	switch k {
	case "?":
		m.help = true
		return nil
	case ",":
		return m.openSettingsPage(settingsProfile)
	case "ctrl+c", "q":
		return tea.Quit
	case "[":
		return m.setTab((m.tab + tabCount - 1) % tabCount)
	case "]":
		return m.setTab((m.tab + 1) % tabCount)
	case "esc":
		if m.tab != tabStatus {
			return m.setTab(tabStatus)
		}
		return nil
	}

	if m.tab == tabSettings && m.settingsPage == settingsRouting && len(k) == 1 && k[0] >= '1' && k[0] <= '2' {
		return m.handleRoutingKeys(k) // the routing panes own 1-2
	}
	if len(k) == 1 && k[0] >= '1' && k[0] < '1'+byte(tabCount) {
		return m.setTab(int(k[0] - '1'))
	}

	switch m.tab {
	case tabStatus:
		return m.handleStatusKeys(k)
	case tabLogs:
		return m.handleLogKeys(k)
	case tabConnections:
		return m.handleConnectionKeys(k)
	case tabSettings:
		return m.handleSettingsKeys(k)
	}
	return nil
}

func (m *Model) setTab(n int) tea.Cmd {
	m.tab = n
	m.confirm = nil
	m.groupDetail = false
	switch n {
	case tabStatus:
		m.dashboardOffset = 0
		// The nodes event is only published on change: pull both lists on
		// entry.
		return tea.Batch(m.cmdNodes(), m.cmdGroups())
	case tabLogs:
		m.refreshLogs()
		return m.cmdLogs()
	case tabConnections:
		return m.cmdConnections()
	case tabSettings:
		return m.settingsLoad()
	}
	return nil
}

// openSettingsPage enters the Settings tab on the given sub-page and loads
// what that page shows.
func (m *Model) openSettingsPage(page int) tea.Cmd {
	m.tab = tabSettings
	if page >= 0 && page < settingsPageCount {
		m.settingsPage = page
	}
	m.confirm = nil
	m.groupDetail = false
	return m.settingsLoad()
}

// setSettingsPage switches the Settings sub-page with left/right; every page
// keeps its own cursor and loaded data.
func (m *Model) setSettingsPage(n int) tea.Cmd {
	if n < 0 || n >= settingsPageCount {
		return nil
	}
	m.settingsPage = n
	m.groupDetail = false
	// The inline Profile form must not keep eating keys on the other pages.
	if n != settingsProfile {
		m.form = nil
	}
	return m.settingsLoad()
}

// settingsLoad fetches what the selected sub-page needs.
func (m *Model) settingsLoad() tea.Cmd {
	switch m.settingsPage {
	case settingsProfile:
		return m.cmdOpenSettings()
	case settingsSources:
		return tea.Batch(m.cmdSubs(), m.cmdNodes(), m.cmdProfileNodes())
	case settingsProfiles:
		return m.cmdProfiles()
	case settingsCores:
		return m.cmdCores()
	case settingsRouting:
		return m.cmdRoutingLoad()
	case settingsGroups:
		return tea.Batch(m.cmdGroups(), m.cmdNodes())
	}
	return nil
}

// handleSettingsKeys dispatches a key inside the Settings tab. The Profile
// page is a form: its keys are handled by formUpdate while m.form is set.
func (m *Model) handleSettingsKeys(k string) tea.Cmd {
	switch k {
	case "left":
		return m.setSettingsPage((m.settingsPage + settingsPageCount - 1) % settingsPageCount)
	case "right":
		return m.setSettingsPage((m.settingsPage + 1) % settingsPageCount)
	}
	switch m.settingsPage {
	case settingsProfile:
		if k == "ctrl+r" {
			return m.cmdReloadSettings()
		}
		return nil
	case settingsRouting:
		return m.handleRoutingKeys(k)
	case settingsSources:
		return m.handleSourcesKeys(k)
	case settingsProfiles:
		return m.handleProfileKeys(k)
	case settingsCores:
		return m.handleCoreKeys(k)
	case settingsGroups:
		return m.handleGroupKeys(k)
	case settingsLayout:
		return m.editDashboard(k)
	}
	return nil
}

func (m *Model) setLogSource(n int) {
	switch n {
	case 0:
		m.logSource = ""
	case 1:
		m.logSource = api.SourceDaemon
	case 2:
		m.logSource = api.SourceCore
	case 3:
		m.logSource = api.SourceAPI
	}
	m.refreshLogs()
}

// cycleLogSource walks all, daemon, core and api in order.
func (m *Model) cycleLogSource() {
	order := []string{"", api.SourceDaemon, api.SourceCore, api.SourceAPI}
	i := 0
	for j, s := range order {
		if s == m.logSource {
			i = j
		}
	}
	m.logSource = order[(i+1)%len(order)]
	m.refreshLogs()
}

func (m *Model) handleStatusKeys(k string) tea.Cmd {
	switch k {
	case "A":
		m.confirm = &confirmState{kind: "apply", text: "Apply the active profile now? The core restarts."}
	case " ":
		// Space is the connection switch: up when the core is stopped, down
		// when it runs, with the same confirmation the down flow uses.
		if m.coreStopped() {
			return func() tea.Msg {
				v, err := m.api.Up(m.ctx)
				return apiMsg{"up", v, err}
			}
		}
		m.confirm = &confirmState{kind: "disconnect", text: "Disconnect and stop the core?"}
	case "r":
		m.confirm = &confirmState{kind: "restart", text: "Restart the core now?"}
	case "e":
		return m.openSettingsPage(settingsProfile)
	case "g":
		return m.openSettingsPage(settingsGroups)
	case "pgup":
		m.moveDashboard(-1)
	case "pgdown":
		m.moveDashboard(1)
	case "n":
		return m.handleNodeKeys(k)
	case "j", "k", "up", "down", "enter", "b", "/", "o", "t", "T", "x":
		if m.focusDashboardProxies() {
			return m.handleNodeKeys(k)
		}
	}
	return nil
}

// coreStopped reports whether the core is down or has not reported yet.
func (m *Model) coreStopped() bool {
	return m.status.State == "" || m.status.State == "stopped"
}

func (m *Model) handleNodeKeys(k string) tea.Cmd {
	switch k {
	case "j", "down":
		m.cursorNodes = clamp(m.cursorNodes+1, 0, len(m.nodeIndex)-1)
	case "k", "up":
		m.cursorNodes = clamp(m.cursorNodes-1, 0, len(m.nodeIndex)-1)
	case "enter":
		ref, ok := m.selectedNodeRow()
		return m.selectRow(ref, ok)
	case "b":
		return m.selectBalancer()
	case "/":
		m.filtering = true
		m.filterIn.Focus()
	case "o":
		m.sortByDelay = !m.sortByDelay
		if m.sortByDelay {
			m.sortNodes()
		} else {
			sort.SliceStable(m.nodes, func(i, j int) bool { return m.nodes[i].Tag < m.nodes[j].Tag })
		}
		m.refreshNodeRows()
	case "n":
		m.openAddSourceForm()
	case "x":
		return m.deleteSelectedNode()
	case "t":
		ref, ok := m.selectedNodeRow()
		if !ok {
			return nil
		}
		if ref.Kind == nodeRowBalancer {
			return m.cmdTest(m.groupMemberTags(ref.Group))
		}
		return m.cmdTest([]string{ref.Tag})
	case "T":
		tags := make([]string, 0, len(m.visibleNodes()))
		for _, n := range m.visibleNodes() {
			tags = append(tags, n.Tag)
		}
		if len(tags) > 0 {
			return m.cmdTest(tags)
		}
	}
	return nil
}

// selectRow picks the row under the cursor: a proxy pins the group that
// contains it, the Balancer row hands the choice back to the group strategy.
func (m *Model) selectRow(ref nodeRowRef, ok bool) tea.Cmd {
	if !ok {
		return nil
	}
	if ref.Kind == nodeRowBalancer {
		return m.cmdSelect(ref.Group, ref.Tag)
	}
	group, found := m.selectGroupFor(ref.Tag)
	if !found {
		if ref.Group != "" {
			m.flash(fmt.Sprintf("%s is only reachable through group %s and cannot be selected here.", m.rowName(ref.Tag), ref.Group))
		} else {
			m.flash(fmt.Sprintf("%s is not in a group.", m.rowName(ref.Tag)))
		}
		return nil
	}
	return m.cmdSelect(group, ref.Tag)
}

// deleteSelectedNode asks for confirmation before deleting a manual node of the
// profile. Subscription nodes are owned by their subscription and are refused.
func (m *Model) deleteSelectedNode() tea.Cmd {
	ref, ok := m.selectedNodeRow()
	if !ok {
		return nil
	}
	if ref.Kind == nodeRowBalancer {
		m.flash("The Balancer row is not a node.")
		return nil
	}
	n, found := m.nodeByTag(ref.Tag)
	if !found {
		return nil
	}
	if id, isSub := strings.CutPrefix(n.Source, "sub:"); isSub {
		m.flash(fmt.Sprintf("Node comes from subscription %s; update or remove the subscription instead.", id))
		return nil
	}
	if n.Source != "" && !strings.HasPrefix(n.Source, "manual:") {
		m.flash(fmt.Sprintf("%s is not a manual node; it cannot be deleted here.", m.rowName(n.Tag)))
		return nil
	}
	name := n.Name
	if name == "" {
		name = n.Tag
	}
	m.confirm = &confirmState{
		kind: "delnode",
		text: fmt.Sprintf("Delete node %s from the profile?", name),
		arg:  name,
	}
	return nil
}

// selectGroupFor picks the group the daemon accepts for a node: the main proxy
// group when it contains the node, otherwise the first group that does. A node
// shared by several groups is selected in the group the user acts on first.
func (m *Model) selectGroupFor(tag string) (string, bool) {
	var ordered []api.Group
	if main, ok := m.mainProxyGroup(); ok {
		ordered = append(ordered, main)
	}
	for _, g := range m.proxyGroups() {
		if len(ordered) > 0 && ordered[0].Tag == g.Tag {
			continue
		}
		ordered = append(ordered, g)
	}
	for _, g := range ordered {
		if m.groupHasNode(g.Tag, tag) {
			return g.Tag, true
		}
	}
	return "", false
}

// groupHasNode reports whether the group lists the node as a direct member.
func (m *Model) groupHasNode(group, tag string) bool {
	for _, g := range m.groups {
		if g.Tag != group {
			continue
		}
		for _, t := range g.Outbounds {
			if t == tag {
				return true
			}
		}
		if len(g.Outbounds) == 0 {
			// Older daemons report membership only on the node.
			if n, ok := m.nodeByTag(tag); ok {
				return n.Group == group
			}
		}
		return false
	}
	return false
}

// selectBalancer picks the Balancer row of the main proxy group.
func (m *Model) selectBalancer() tea.Cmd {
	g, ok := m.mainProxyGroup()
	if !ok {
		m.flash("No group yet: start the core first.")
		return nil
	}
	return m.cmdSelect(g.Tag, balancerTag(g.Tag))
}

// rowName is the node name to talk about in a message, its tag as fallback.
func (m *Model) rowName(tag string) string {
	if n, ok := m.nodeByTag(tag); ok && n.Name != "" {
		return n.Name
	}
	return tag
}

// groupMemberTags lists the proxies of a group for a test run.
func (m *Model) groupMemberTags(group string) []string {
	members := m.groupMembers(group)
	tags := make([]string, 0, len(members))
	for _, n := range members {
		tags = append(tags, n.Tag)
	}
	return tags
}

func (m *Model) handleGroupKeys(k string) tea.Cmd {
	switch k {
	case "j", "down":
		m.cursorGroups = clamp(m.cursorGroups+1, 0, len(m.groups)-1)
	case "k", "up":
		m.cursorGroups = clamp(m.cursorGroups-1, 0, len(m.groups)-1)
	case "enter":
		if len(m.groups) > 0 {
			m.groupDetail = true
			m.cursorDetail = 0
		}
	case "+", "=":
		return m.cmdGroupTolerance(25)
	case "-":
		return m.cmdGroupTolerance(-25)
	}
	return nil
}

// cmdGroupTolerance shifts the fastest-strategy tolerance of the selected
// group in the active profile by delta ms (floor 0) and saves it. Tolerance
// holds the currently picked node until another one beats it by that margin.
func (m *Model) cmdGroupTolerance(delta int) tea.Cmd {
	if len(m.groups) == 0 {
		return nil
	}
	g := m.groups[clamp(m.cursorGroups, 0, len(m.groups)-1)]
	return func() tea.Msg {
		doc, err := m.api.ActiveProfileDoc(m.ctx)
		if err != nil {
			return apiMsg{"grouptolerance", nil, err}
		}
		p, err := profile.Parse([]byte(doc.YAML), doc.Name, doc.Name)
		if err != nil {
			return apiMsg{"grouptolerance", nil, err}
		}
		target := -1
		for i := range p.Groups {
			if p.Groups[i].Tag == g.Tag {
				target = i
				break
			}
		}
		if target < 0 {
			return apiMsg{"grouptolerance", nil, fmt.Errorf("group %q is not in the profile", g.Tag)}
		}
		tol := p.Groups[target].Test.Tolerance + delta
		if tol < 0 {
			tol = 0
		}
		p.Groups[target].Test.Tolerance = tol
		p, res, yamlText, err := m.prepareProfile(p)
		if err != nil {
			return apiMsg{"grouptolerance", nil, err}
		}
		if len(res.Errors) > 0 {
			return apiMsg{"grouptolerance", nil, fmt.Errorf("%s", strings.Join(res.Errors, "; "))}
		}
		if _, err := m.api.SaveProfile(m.ctx, doc.Name, yamlText, doc.ETag); err != nil {
			return apiMsg{"grouptolerance", nil, err}
		}
		return apiMsg{"grouptolerance", formSaveResult{name: g.Tag, profile: p.Name, warnings: res.Warnings}, nil}
	}
}

func (m *Model) handleGroupDetail(k string) tea.Cmd {
	tags := m.groupOutbounds()
	switch k {
	case "esc":
		m.groupDetail = false
	case "j", "down":
		m.cursorDetail = clamp(m.cursorDetail+1, 0, len(tags)-1)
	case "k", "up":
		m.cursorDetail = clamp(m.cursorDetail-1, 0, len(tags)-1)
	case "enter":
		if len(tags) > 0 {
			g := m.groups[m.cursorGroups]
			return m.cmdSelect(g.Tag, tags[m.cursorDetail])
		}
	}
	return nil
}

func (m *Model) handleProfileKeys(k string) tea.Cmd {
	switch k {
	case "j", "down":
		m.cursorProfiles = clamp(m.cursorProfiles+1, 0, len(m.profiles.Items)-1)
	case "k", "up":
		m.cursorProfiles = clamp(m.cursorProfiles-1, 0, len(m.profiles.Items)-1)
	case "enter":
		if len(m.profiles.Items) > 0 {
			p := m.profiles.Items[clamp(m.cursorProfiles, 0, len(m.profiles.Items)-1)]
			if p.Active || p.Name == m.activeProfileName() {
				m.flash(fmt.Sprintf("Profile %s is already active.", p.Name))
				return nil
			}
			m.confirm = &confirmState{
				kind: "activate",
				text: fmt.Sprintf("Activate profile %s? The running core restarts.", p.Name),
				arg:  p.Name,
			}
		}
	case "n":
		m.openNewProfileForm()
	case "e":
		return m.setSettingsPage(settingsProfile)
	case "c":
		if len(m.profiles.Items) > 0 {
			m.openCloneProfileForm(m.profiles.Items[m.cursorProfiles].Name)
		}
	case "x":
		if len(m.profiles.Items) > 0 {
			p := m.profiles.Items[m.cursorProfiles]
			if p.Active {
				m.flash(fmt.Sprintf("Profile %s is active; it cannot be deleted.", p.Name))
				return nil
			}
			m.confirm = &confirmState{
				kind: "deleteprofile",
				text: "Delete profile " + p.Name + "?",
				arg:  p.Name,
			}
		}
	}
	return nil
}

// manualNodes are the manual nodes of the active profile, sorted by tag; the
// subscription nodes belong to their subscription and are not listed here.
// A switched-off node is no longer among the API nodes (the running core
// does not have it), so it is added from the profile entries to stay
// reachable for switching it back on.
func (m *Model) manualNodes() []api.Node {
	out := make([]api.Node, 0, len(m.nodes)+len(m.profileNodes))
	for _, n := range m.nodes {
		if n.Source == "" || strings.HasPrefix(n.Source, "manual:") {
			out = append(out, n)
		}
	}
	for _, entry := range m.profileNodes {
		if !entry.Disabled {
			continue
		}
		known := false
		for _, n := range out {
			if n.Name == entry.Name || n.Source == "manual:"+entry.Name {
				known = true
				break
			}
		}
		if !known {
			out = append(out, api.Node{Name: entry.Name, Source: "manual:" + entry.Name})
		}
	}
	sortKey := func(n api.Node) string {
		if n.Tag != "" {
			return n.Tag
		}
		return n.Name
	}
	sort.SliceStable(out, func(i, j int) bool { return sortKey(out[i]) < sortKey(out[j]) })
	return out
}

// manualNodeOff reports whether a manual node of the active profile is
// switched off in the saved profile.
func (m *Model) manualNodeOff(name string) bool {
	for _, entry := range m.profileNodes {
		if entry.Name == name {
			return entry.Disabled
		}
	}
	return false
}

// cmdProfileNodes loads the manual node entries of the active profile.
func (m *Model) cmdProfileNodes() tea.Cmd {
	return func() tea.Msg {
		doc, err := m.api.ActiveProfileDoc(m.ctx)
		if err != nil {
			return apiMsg{"profilenodes", nil, err}
		}
		p, err := profile.Parse([]byte(doc.YAML), doc.Name, doc.Name)
		if err != nil {
			return apiMsg{"profilenodes", nil, err}
		}
		return apiMsg{"profilenodes", p.Nodes, nil}
	}
}

// sourceToggle names the entry a toggle switched and its new state.
type sourceToggle struct {
	label string
	off   bool
}

// cmdToggleSource switches one subscription (by id) or one manual node (by
// name, when subID is empty) of the active profile on or off. The entry and
// its group references stay in the profile; the saved text is produced the
// same way as for every other profile edit.
func (m *Model) cmdToggleSource(subID, nodeName string) tea.Cmd {
	return func() tea.Msg {
		doc, err := m.api.ActiveProfileDoc(m.ctx)
		if err != nil {
			return apiMsg{"sourcetoggle", nil, err}
		}
		p, err := profile.Parse([]byte(doc.YAML), doc.Name, doc.Name)
		if err != nil {
			return apiMsg{"sourcetoggle", nil, err}
		}
		r := sourceToggle{}
		if subID != "" {
			r.label = "Subscription " + subID
			for i := range p.Subscriptions {
				if p.Subscriptions[i].ID == subID {
					p.Subscriptions[i].Disabled = !p.Subscriptions[i].Disabled
					r.off = p.Subscriptions[i].Disabled
				}
			}
		} else {
			r.label = "Node " + nodeName
			for i := range p.Nodes {
				if p.Nodes[i].Name == nodeName {
					p.Nodes[i].Disabled = !p.Nodes[i].Disabled
					r.off = p.Nodes[i].Disabled
				}
			}
		}
		_, res, yamlText, err := m.prepareProfile(p)
		if err != nil {
			return apiMsg{"sourcetoggle", nil, err}
		}
		if len(res.Errors) > 0 {
			return apiMsg{"sourcetoggle", nil, fmt.Errorf("%s", strings.Join(res.Errors, "; "))}
		}
		if _, err := m.api.SaveProfile(m.ctx, doc.Name, yamlText, doc.ETag); err != nil {
			return apiMsg{"sourcetoggle", nil, err}
		}
		return apiMsg{"sourcetoggle", r, nil}
	}
}

// toggleSelectedSource switches the entry under the Sources cursor.
func (m *Model) toggleSelectedSource() tea.Cmd {
	if m.sourcesFocus == 0 {
		if len(m.subs) == 0 {
			return nil
		}
		return m.cmdToggleSource(m.subs[clamp(m.cursorSubs, 0, len(m.subs)-1)].ID, "")
	}
	nodes := m.manualNodes()
	if len(nodes) == 0 {
		return nil
	}
	n := nodes[clamp(m.cursorManual, 0, len(nodes)-1)]
	name := n.Name
	if name == "" {
		name = strings.TrimPrefix(n.Source, "manual:")
	}
	return m.cmdToggleSource("", name)
}

// handleSourcesKeys drives the Sources page: up/down walk the subscriptions,
// then cross into the manual node list, and back up again.
func (m *Model) handleSourcesKeys(k string) tea.Cmd {
	nodes := m.manualNodes()
	switch k {
	case "j", "down":
		if m.sourcesFocus == 0 {
			if m.cursorSubs+1 < len(m.subs) {
				m.cursorSubs++
			} else if len(nodes) > 0 {
				m.sourcesFocus = 1
				m.cursorManual = 0
			}
			return nil
		}
		m.cursorManual = clamp(m.cursorManual+1, 0, len(nodes)-1)
	case "k", "up":
		if m.sourcesFocus == 1 {
			if m.cursorManual > 0 {
				m.cursorManual--
			} else if len(m.subs) > 0 {
				m.sourcesFocus = 0
				m.cursorSubs = len(m.subs) - 1
			}
			return nil
		}
		m.cursorSubs = clamp(m.cursorSubs-1, 0, len(m.subs)-1)
	case "n":
		m.openAddSourceForm()
	case "r":
		if m.sourcesFocus == 0 && len(m.subs) > 0 {
			return m.cmdUpdateSub(m.subs[clamp(m.cursorSubs, 0, len(m.subs)-1)].ID)
		}
	case " ":
		return m.toggleSelectedSource()
	case "x":
		if m.sourcesFocus == 0 {
			if len(m.subs) > 0 {
				id := m.subs[clamp(m.cursorSubs, 0, len(m.subs)-1)].ID
				m.confirm = &confirmState{
					kind: "delsub",
					text: "Remove subscription " + id + "?",
					arg:  id,
				}
			}
			return nil
		}
		return m.deleteManualNode()
	}
	return nil
}

// deleteManualNode asks for confirmation before deleting the manual node
// under the Sources cursor; it is the Status page 'x' with the same wording.
func (m *Model) deleteManualNode() tea.Cmd {
	nodes := m.manualNodes()
	if len(nodes) == 0 {
		return nil
	}
	n := nodes[clamp(m.cursorManual, 0, len(nodes)-1)]
	name := n.Name
	if name == "" {
		name = n.Tag
	}
	m.confirm = &confirmState{
		kind: "delnode",
		text: fmt.Sprintf("Delete node %s from the profile?", name),
		arg:  name,
	}
	return nil
}

func (m *Model) handleCoreKeys(k string) tea.Cmd {
	if len(m.cores.Items) == 0 {
		return nil
	}
	c := m.cores.Items[m.cursorCores]
	switch k {
	case "j", "down":
		m.cursorCores = clamp(m.cursorCores+1, 0, len(m.cores.Items)-1)
	case "k", "up":
		m.cursorCores = clamp(m.cursorCores-1, 0, len(m.cores.Items)-1)
	case "enter":
		if len(c.Installed) == 0 {
			m.flash(fmt.Sprintf("Core %s is not installed; press i to install.", c.Name))
			return nil
		}
		active := m.activeProfileName()
		if active == "" {
			m.flash("No active profile to switch the core for.")
			return nil
		}
		if m.activeProfileCore(active) == c.Name {
			m.flash(fmt.Sprintf("Profile %s already uses core %s.", active, c.Name))
			return nil
		}
		m.confirm = &confirmState{
			kind: "usecore",
			text: fmt.Sprintf("Use core %s for profile %s? The core restarts.", c.Name, active),
			arg:  c.Name,
		}
	case "i":
		return m.cmdInstall(c.Name)
	case "r":
		return m.cmdUpdate(c.Name)
	case "d":
		m.confirm = &confirmState{
			kind: "defaultcore",
			text: fmt.Sprintf("Use core %s as the default for new profiles?", c.Name),
			arg:  c.Name,
		}
	case "x":
		version := c.Current
		if version == "" && len(c.Installed) > 0 {
			version = c.Installed[len(c.Installed)-1]
		}
		if version != "" {
			m.confirm = &confirmState{
				kind: "removecore",
				text: fmt.Sprintf("Remove core %s version %s?", c.Name, version),
				arg:  c.Name, arg2: version,
			}
		}
	}
	return nil
}

func (m *Model) handleLogKeys(k string) tea.Cmd {
	switch k {
	case "j", "down":
		m.logFollow = false
		m.logVP.LineDown(1)
	case "k", "up":
		m.logFollow = false
		m.logVP.LineUp(1)
	case "g":
		m.logVP.GotoTop()
		m.logFollow = false
	case "G":
		m.logVP.GotoBottom()
		m.logFollow = true
	case "f":
		m.logFollow = !m.logFollow
		if m.logFollow {
			m.logVP.GotoBottom()
		}
	case "l":
		m.cycleLogSource()
	case "/":
		m.searching = true
		m.searchIn.Focus()
	}
	return nil
}

func (m *Model) handleConnectionKeys(k string) tea.Cmd {
	switch k {
	case "j", "down":
		m.cursorConnections = clamp(m.cursorConnections+1, 0, len(m.connections)-1)
	case "k", "up":
		m.cursorConnections = clamp(m.cursorConnections-1, 0, len(m.connections)-1)
	case "x":
		if len(m.connections) > 0 {
			c := m.connections[m.cursorConnections]
			m.confirm = &confirmState{
				kind: "closeconn",
				text: "Close connection " + c.ID + "?",
				arg:  c.ID,
			}
		}
	}
	return nil
}

func (m *Model) handleConfirm(k string) tea.Cmd {
	c := m.confirm
	switch k {
	case "y", "Y", "enter":
		m.confirm = nil
		switch c.kind {
		case "apply":
			return m.cmdApply()
		case "activate":
			return m.cmdActivate(c.arg)
		case "removecore":
			return m.cmdRemoveCore(c.arg, c.arg2)
		case "closeconn":
			return m.cmdCloseConn(c.arg)
		case "deleteprofile":
			return m.cmdDeleteProfile(c.arg)
		case "delsub":
			return m.cmdDeleteSub(c.arg)
		case "delnode":
			return m.cmdDeleteNode(c.arg)
		case "usecore":
			return m.cmdUseCore(c.arg)
		case "defaultcore":
			return m.cmdSetDefaultCore(c.arg)
		case "restart":
			return m.cmdRestart()
		case "disconnect":
			return m.cmdDown()
		case "delrule":
			return m.confirmDeleteRule(c.arg)
		case "delruleset":
			return m.cmdDeleteRuleSet(c.arg)
		}
	case "n", "N", "esc":
		m.confirm = nil
	}
	return nil
}

// activeProfileName is the name of the active profile as the lists know it.
func (m *Model) activeProfileName() string {
	if m.profiles.Active != "" {
		return m.profiles.Active
	}
	if m.status.ActiveProfile != "" {
		return m.status.ActiveProfile
	}
	for _, p := range m.profiles.Items {
		if p.Active {
			return p.Name
		}
	}
	return ""
}

// activeProfileCore is the core the named profile is configured with.
func (m *Model) activeProfileCore(name string) string {
	for _, p := range m.profiles.Items {
		if p.Name == name {
			return p.Core
		}
	}
	return ""
}

// Commands behind the editing flows.

func (m *Model) cmdOpenSettings() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.ActiveProfileDoc(m.ctx)
		return apiMsg{"settingsopen", v, err}
	}
}

func (m *Model) cmdReloadSettings() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.ActiveProfileDoc(m.ctx)
		return apiMsg{"settingsreload", v, err}
	}
}

func (m *Model) cmdSaveSettings(name, yamlText, ifMatch string) tea.Cmd {
	return func() tea.Msg {
		res, err := m.api.ValidateProfile(m.ctx, yamlText)
		if err != nil {
			return apiMsg{"settingsave", nil, err}
		}
		if len(res.Errors) > 0 {
			return apiMsg{"settingsave", formSaveResult{name: name, errors: res.Errors, warnings: res.Warnings}, nil}
		}
		if _, err := m.api.SaveProfile(m.ctx, name, yamlText, ifMatch); err != nil {
			return apiMsg{"settingsave", nil, err}
		}
		return apiMsg{"settingsave", formSaveResult{name: name, warnings: res.Warnings}, nil}
	}
}

func (m *Model) cmdCreateProfile(name, clone string) tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.CreateProfile(m.ctx, name, clone)
		return apiMsg{"profilecreated", v, err}
	}
}

func (m *Model) cmdDeleteProfile(name string) tea.Cmd {
	return func() tea.Msg {
		err := m.api.DeleteProfile(m.ctx, name)
		return apiMsg{"profiledelete", name, err}
	}
}

func (m *Model) cmdAddNode(name, uri string) tea.Cmd {
	return func() tea.Msg {
		doc, err := m.api.ActiveProfileDoc(m.ctx)
		if err != nil {
			return apiMsg{"nodeadd", nil, err}
		}
		p, err := profile.Parse([]byte(doc.YAML), doc.Name, doc.Name)
		if err != nil {
			return apiMsg{"nodeadd", nil, err}
		}
		replaced := false
		for i := range p.Nodes {
			if p.Nodes[i].Name == name {
				p.Nodes[i].URI = uri
				replaced = true
			}
		}
		if !replaced {
			p.Nodes = append(p.Nodes, profile.ManualNode{Name: name, URI: uri})
		}
		p, res, yamlText, err := m.prepareProfile(p)
		if err != nil {
			return apiMsg{"nodeadd", nil, err}
		}
		if len(res.Errors) > 0 {
			return apiMsg{"nodeadd", formSaveResult{name: name, profile: p.Name, errors: res.Errors, warnings: res.Warnings}, nil}
		}
		if _, err := m.api.SaveProfile(m.ctx, doc.Name, yamlText, doc.ETag); err != nil {
			return apiMsg{"nodeadd", nil, err}
		}
		return apiMsg{"nodeadd", formSaveResult{name: name, profile: p.Name, warnings: res.Warnings}, nil}
	}
}

func (m *Model) cmdUseCore(core string) tea.Cmd {
	return func() tea.Msg {
		doc, err := m.api.ActiveProfileDoc(m.ctx)
		if err != nil {
			return apiMsg{"coreused", "", err}
		}
		p, err := profile.Parse([]byte(doc.YAML), doc.Name, doc.Name)
		if err != nil {
			return apiMsg{"coreused", "", err}
		}
		p.Core = core
		p, res, yamlText, err := m.prepareProfile(p)
		if err != nil {
			return apiMsg{"coreused", "", err}
		}
		if len(res.Errors) > 0 {
			return apiMsg{"coreused", "", fmt.Errorf("%s", strings.Join(res.Errors, "; "))}
		}
		if _, err := m.api.SaveProfile(m.ctx, doc.Name, yamlText, doc.ETag); err != nil {
			return apiMsg{"coreused", "", err}
		}
		return apiMsg{"coreused", core, nil}
	}
}

// prepareProfile normalizes, canonicalizes and validates a profile before a
// save, so every editing flow shares the same checks.
func (m *Model) prepareProfile(p *profile.Profile) (*profile.Profile, api.ValidateResult, string, error) {
	profile.Normalize(p)
	data, err := profile.Canonical(p)
	if err != nil {
		return p, api.ValidateResult{}, "", err
	}
	yamlText := string(data)
	res, err := m.api.ValidateProfile(m.ctx, yamlText)
	if err != nil {
		return p, api.ValidateResult{}, "", err
	}
	return p, res, yamlText, nil
}

func (m *Model) cmdAddSub(url, id string) tea.Cmd {
	return func() tea.Msg {
		_, err := m.api.AddSubscription(m.ctx, url, id)
		return apiMsg{"subadd", nil, err}
	}
}

func (m *Model) cmdUpdateSub(id string) tea.Cmd {
	return func() tea.Msg {
		_, err := m.api.UpdateSubscription(m.ctx, id)
		return apiMsg{"subupdate", id, err}
	}
}

func (m *Model) cmdDeleteSub(id string) tea.Cmd {
	return func() tea.Msg {
		err := m.api.DeleteSubscription(m.ctx, id)
		return apiMsg{"subdelete", id, err}
	}
}

func (m *Model) cmdDeleteNode(name string) tea.Cmd {
	return func() tea.Msg {
		err := m.api.DeleteNode(m.ctx, name)
		return apiMsg{"nodedel", name, err}
	}
}

// formSaveResult is what the settings and node flows report: validation
// errors keep the form open, a clean result closes it.
type formSaveResult struct {
	name     string
	profile  string
	errors   []string
	warnings []string
}

// Settings form.

func (m *Model) openSettingsForm(doc api.ProfileDoc) {
	p, err := profile.Parse([]byte(doc.YAML), doc.Name, doc.Name)
	if err != nil {
		m.setErrText(err.Error())
		return
	}
	name := doc.Name
	if name == "" {
		name = p.Name
	}

	coreOpts := make([]string, 0, len(m.cores.Items)+1)
	hasCore := false
	for _, c := range m.cores.Items {
		coreOpts = append(coreOpts, c.Name)
		if c.Name == p.Core {
			hasCore = true
		}
	}
	if p.Core != "" && !hasCore {
		coreOpts = append([]string{p.Core}, coreOpts...)
	}
	if len(coreOpts) == 0 {
		coreOpts = []string{p.Core}
	}

	fields := []field{
		{Kind: fInfo, Label: "Profile"},
		{Kind: fInfo, Label: "Name", Value: p.Name},
		{Kind: fText, Label: "Description", Value: p.Description},
		{Kind: fInfo, Label: "Core"},
		{Kind: fSelect, Label: "Core", Value: p.Core, Options: coreOpts},
		{Kind: fInfo, Label: "Engine"},
		{Kind: fSelect, Label: "Mode", Value: string(p.Engine.Mode), Options: []string{"tun", "proxy"}},
		{Kind: fSelect, Label: "Log level", Value: p.Engine.LogLevel, Options: []string{"trace", "debug", "info", "warn", "error"}},
		{Kind: fInfo, Label: "Inbounds"},
		{Kind: fToggle, Label: "TUN enabled", Value: yesNo(p.Inbounds.TUN.Enabled)},
		{Kind: fText, Label: "TUN MTU", Value: strconv.Itoa(p.Inbounds.TUN.MTU)},
		{Kind: fSelect, Label: "TUN stack", Value: p.Inbounds.TUN.Stack, Options: []string{"mixed", "system", "gvisor"}},
		{Kind: fToggle, Label: "TUN auto route", Value: yesNo(p.Inbounds.TUN.AutoRoute)},
		{Kind: fInfo, Label: "Local proxy ports"},
		{Kind: fText, Label: "Mixed proxy port", Note: "HTTP and SOCKS on one port, 0 = off", Value: portValue(p.Inbounds.Mixed)},
		{Kind: fText, Label: "HTTP proxy port", Note: "0 = off", Value: portValue(p.Inbounds.HTTP)},
		{Kind: fText, Label: "SOCKS proxy port", Note: "0 = off", Value: portValue(p.Inbounds.Socks)},
		{Kind: fInfo, Label: "DNS"},
		{Kind: fSelect, Label: "DNS strategy", Value: strategyValue(p.DNS.Strategy),
			Options: []string{"prefer_ipv4", "prefer_ipv6", "ipv4_only", "ipv6_only"}},
	}

	remoteIdx, directIdx := dnsIndexes(p)
	remoteAddr, directAddr := "", ""
	if remoteIdx >= 0 {
		remoteAddr = dnsAddress(p.DNS.Servers[remoteIdx])
	}
	if directIdx >= 0 {
		directAddr = dnsAddress(p.DNS.Servers[directIdx])
	}
	fields = append(fields,
		field{Kind: fText, Label: "Remote server", Value: remoteAddr, Note: "through the proxy"},
		field{Kind: fText, Label: "Direct server", Value: directAddr},
		field{Kind: fInfo, Label: "Routing"},
		field{Kind: fSelect, Label: "Default route", Value: string(p.Routing.Final), Options: []string{"proxy", "direct"}},
	)
	if len(p.Groups) > 0 {
		fields = append(fields, field{Kind: fInfo, Label: "Groups"})
	}
	for _, g := range p.Groups {
		strategy := string(g.Strategy)
		if strategy == "" {
			strategy = string(profile.Fastest)
		}
		fields = append(fields, field{
			Kind: fSelect, Label: "Group " + g.Tag, Value: strategy,
			Options: []string{"fastest", "round-robin", "sticky", "failover"},
		})
		fields = append(fields,
			field{Kind: fText, Label: "Group " + g.Tag + " test URL", Value: g.Test.URL,
				Note: "empty = https://www.gstatic.com/generate_204"},
			field{Kind: fText, Label: "Group " + g.Tag + " test interval", Value: durationText(g.Test.Interval),
				Note: "30s, 3m, 1h; empty = 3m"},
			field{Kind: fText, Label: "Group " + g.Tag + " test tolerance", Value: intText(g.Test.Tolerance),
				Note: "ms, fastest only"},
		)
	}
	f := newForm("Settings: "+name, fields)
	f.inline = true     // shown in the Settings sidebar, not as a dialog
	f.searchable = true // '/' filters the field list by label
	f.Save = func(_ *Model) tea.Cmd {
		p.Description = f.value("Description")
		if core := f.value("Core"); core != "" {
			p.Core = core
		}
		p.Engine.Mode = profile.Mode(f.value("Mode"))
		p.Engine.LogLevel = f.value("Log level")
		p.DNS.Strategy = f.value("DNS strategy")
		p.Inbounds.TUN.Enabled = f.value("TUN enabled") == "yes"
		p.Inbounds.TUN.MTU = atoiOr(f.value("TUN MTU"), p.Inbounds.TUN.MTU)
		p.Inbounds.TUN.Stack = f.value("TUN stack")
		p.Inbounds.TUN.AutoRoute = f.value("TUN auto route") == "yes"
		setPort(&p.Inbounds.Mixed, f.value("Mixed proxy port"))
		setPort(&p.Inbounds.HTTP, f.value("HTTP proxy port"))
		setPort(&p.Inbounds.Socks, f.value("SOCKS proxy port"))
		if remoteIdx >= 0 {
			setDNSAddress(&p.DNS.Servers[remoteIdx], f.value("Remote server"))
		}
		if directIdx >= 0 {
			setDNSAddress(&p.DNS.Servers[directIdx], f.value("Direct server"))
		}
		p.Routing.Final = routing.Target(f.value("Default route"))
		for i := range p.Groups {
			g := &p.Groups[i]
			g.Strategy = profile.Strategy(f.value("Group " + g.Tag))
			g.Test.URL = strings.TrimSpace(f.value("Group " + g.Tag + " test URL"))
			g.Test.Interval = 0
			if v := strings.TrimSpace(f.value("Group " + g.Tag + " test interval")); v != "" {
				d, err := time.ParseDuration(v)
				if err != nil || d <= 0 {
					f.errText = fmt.Sprintf("Group %s test interval: %q is not a duration like 30s, 3m or 1h", g.Tag, v)
					return nil
				}
				g.Test.Interval = profile.Duration(d)
			}
			g.Test.Tolerance = 0
			if v := strings.TrimSpace(f.value("Group " + g.Tag + " test tolerance")); v != "" {
				n, err := strconv.Atoi(v)
				if err != nil || n < 0 {
					f.errText = fmt.Sprintf("Group %s tolerance: %q is not a number of milliseconds", g.Tag, v)
					return nil
				}
				g.Test.Tolerance = n
			}
		}
		label := name
		if label == "" {
			label = p.Name
		}
		profile.Normalize(p)
		data, err := profile.Canonical(p)
		if err != nil {
			f.errText = err.Error()
			return nil
		}
		return m.cmdSaveSettings(label, string(data), doc.ETag)
	}
	f.Reload = func(m *Model) tea.Cmd {
		return m.cmdReloadSettings()
	}
	m.form = f
}

func dnsIndexes(p *profile.Profile) (remote, direct int) {
	remote, direct = -1, -1
	for i, s := range p.DNS.Servers {
		switch {
		case remote < 0 && (s.Detour == "proxy" || s.Tag == "proxy-dns"):
			remote = i
		case direct < 0 && (s.Tag == "direct-dns" || (s.Detour == "" && s.Tag != "proxy-dns")):
			direct = i
		}
	}
	return remote, direct
}

func dnsAddress(s profile.DNSServer) string {
	if s.ServerPort > 0 {
		return net.JoinHostPort(s.Server, strconv.Itoa(s.ServerPort))
	}
	return s.Server
}

func setDNSAddress(s *profile.DNSServer, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if host, port, err := net.SplitHostPort(text); err == nil {
		s.Server = host
		if n, err := strconv.Atoi(port); err == nil {
			s.ServerPort = n
		}
		return
	}
	if i := strings.LastIndex(text, ":"); i > 0 && strings.Count(text, ":") == 1 {
		if n, err := strconv.Atoi(text[i+1:]); err == nil {
			s.Server = text[:i]
			s.ServerPort = n
			return
		}
	}
	s.Server = text
}

func portValue(in profile.PortInbound) string {
	if in.Port > 0 {
		return strconv.Itoa(in.Port)
	}
	return "0"
}

// setPort maps the text to a port; zero disables the inbound.
func setPort(in *profile.PortInbound, text string) {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 0 {
		n = 0
	}
	in.Port = n
	in.Enabled = n > 0
}

// strategyValue shows an unset DNS strategy as the default the core gets.
func strategyValue(s string) string {
	if s == "" {
		return "prefer_ipv4"
	}
	return s
}

// durationText is the form representation of a probe interval: 3m0s is
// written as 3m, an unset interval as an empty field.
func durationText(d profile.Duration) string {
	if d == 0 {
		return ""
	}
	s := time.Duration(d).String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// intText is the form representation of a number: zero is an empty field.
func intText(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func atoiOr(text string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return fallback
	}
	return n
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// New profile and clone forms.

func (m *Model) profileNames() []string {
	names := make([]string, 0, len(m.profiles.Items))
	for _, p := range m.profiles.Items {
		names = append(names, p.Name)
	}
	return names
}

func (m *Model) openNewProfileForm() {
	cloneOpts := append([]string{"empty"}, m.profileNames()...)
	f := newForm("New profile", []field{
		{Kind: fText, Label: "Name"},
		{Kind: fSelect, Label: "Clone from", Value: "empty", Options: cloneOpts},
		{Kind: fText, Label: "Description"},
	})
	f.Save = func(_ *Model) tea.Cmd {
		name := strings.TrimSpace(f.value("Name"))
		if err := profile.ValidateName(name); err != nil {
			f.errText = err.Error()
			return nil
		}
		clone := f.value("Clone from")
		if clone == "empty" || clone == name {
			clone = ""
		}
		return m.cmdCreateProfile(name, clone)
	}
	m.form = f
}

func (m *Model) openCloneProfileForm(src string) {
	opts := m.profileNames()
	if len(opts) == 0 {
		opts = []string{src}
	}
	f := newForm("Clone profile", []field{
		{Kind: fText, Label: "Name", Value: src + "-copy"},
		{Kind: fSelect, Label: "Clone from", Value: src, Options: opts},
	})
	f.Save = func(_ *Model) tea.Cmd {
		name := strings.TrimSpace(f.value("Name"))
		if err := profile.ValidateName(name); err != nil {
			f.errText = err.Error()
			return nil
		}
		clone := f.value("Clone from")
		if clone == "" || clone == name {
			clone = ""
		}
		return m.cmdCreateProfile(name, clone)
	}
	m.form = f
}

// openAddSourceForm is the one entry point for everything the user can paste:
// a node share link, a subscription URL or a whole subscription body. The
// input is classified on save, so the user never chooses a kind up front.
func (m *Model) openAddSourceForm() {
	f := newForm("Add source", []field{
		{Kind: fInfo, Label: "Paste a node link, a subscription URL,", Note: "a subscription body or a WireGuard .conf"},
		{Kind: fText, Label: "Paste here", Note: "several items: one per line"},
	})
	f.Save = func(_ *Model) tea.Cmd {
		text := strings.TrimSpace(f.value("Paste here"))
		if text == "" {
			f.errText = "Paste a link, a URL, a subscription body or a WireGuard .conf."
			return nil
		}
		nodes, subs, skipped := classifyInput(text)
		if len(nodes) == 0 && len(subs) == 0 {
			f.errText = "Nothing recognizable: expected a node link, an http(s) subscription URL or a base64 subscription body."
			return nil
		}
		if skipped > 0 {
			m.flash(fmt.Sprintf("%d unparseable line(s) skipped.", skipped))
		}
		return tea.Batch(m.cmdAddSource(nodes, subs))
	}
	m.form = f
}

// cmdAddSource stores classified nodes as manual nodes and subscriptions by
// URL, then refreshes the lists.
func (m *Model) cmdAddSource(nodes []subscription.Node, subs []string) tea.Cmd {
	return func() tea.Msg {
		added, err := m.addManualNodes(nodes)
		subErr := m.addSubscriptions(subs)
		switch {
		case err != nil:
			return apiMsg{"nodeadd", nil, err}
		case subErr != nil:
			return apiMsg{"subadd", nil, subErr}
		}
		if len(subs) > 0 {
			return apiMsg{"sourceadd", sourceResult{nodes: added, subs: len(subs)}, nil}
		}
		return apiMsg{"nodeadd", sourceResult{nodes: added}, nil}
	}
}

// sourceResult reports what an Add source save stored.
type sourceResult struct {
	nodes []string
	subs  int
}

// addManualNodes appends nodes to the active profile, replacing a manual node
// of the same name. Names come from the node tags.
func (m *Model) addManualNodes(nodes []subscription.Node) ([]string, error) {
	if len(nodes) == 0 {
		return nil, nil
	}
	doc, err := m.api.ActiveProfileDoc(m.ctx)
	if err != nil {
		return nil, err
	}
	p, err := profile.Parse([]byte(doc.YAML), doc.Name, doc.Name)
	if err != nil {
		return nil, err
	}
	added := make([]string, 0, len(nodes))
	for _, n := range nodes {
		name := n.Tag
		if name == "" {
			name = n.Name
		}
		if name == "" {
			continue
		}
		replaced := false
		for i := range p.Nodes {
			if p.Nodes[i].Name == name {
				p.Nodes[i].URI = n.Raw
				replaced = true
			}
		}
		if !replaced {
			p.Nodes = append(p.Nodes, profile.ManualNode{Name: name, URI: n.Raw})
			profile.AttachSource(p, "manual:"+name)
		}
		added = append(added, name)
	}
	_, res, yamlText, err := m.prepareProfile(p)
	if err != nil {
		return nil, err
	}
	if len(res.Errors) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(res.Errors, "; "))
	}
	if _, err := m.api.SaveProfile(m.ctx, doc.Name, yamlText, doc.ETag); err != nil {
		return nil, err
	}
	return added, nil
}

// addSubscriptions stores subscription URLs under free ids.
func (m *Model) addSubscriptions(subs []string) error {
	for _, u := range subs {
		if _, err := m.api.AddSubscription(m.ctx, u, ""); err != nil {
			return err
		}
	}
	return nil
}

// visibleNodes applies the node filter to the sorted node list.
func (m *Model) visibleNodes() []api.Node {
	f := ""
	if m.filterIn.Value() != "" {
		f = lower(m.filterIn.Value())
	}
	if f == "" {
		return m.nodes
	}
	out := make([]api.Node, 0, len(m.nodes))
	for _, n := range m.nodes {
		if contains(lower(n.Tag), f) || contains(lower(n.Name), f) {
			out = append(out, n)
		}
	}
	return out
}
