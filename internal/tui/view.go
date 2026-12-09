package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"forkbox/internal/api"
	"forkbox/internal/version"
)

// View renders the whole screen: a title line, the tab bar, one framed body,
// a status line and the action bar, followed by any open overlay. The result
// is exactly m.width cells wide and exactly m.height lines tall.
func (m *Model) View() string {
	w, h := m.width, m.height
	if w < 20 {
		w = 20
	}
	if h < 6 {
		h = 6
	}

	lines := []string{m.titleLine(w)}
	tabs, hintLines, bodyH := m.screenChrome(w, h)
	lines = append(lines, tabs...)
	if m.tab == tabStatus {
		// The dashboard blocks draw their own frames and get the whole body.
		lines = append(lines, m.statusContent(w, bodyH)...)
	} else {
		innerW, innerH := max(w-4, 4), max(bodyH-2, 1)
		content := m.screenContent(innerW, innerH)
		frame := box(tabTitles[m.tab], w, strings.Join(content, "\n"))
		lines = append(lines, splitLines(frame)...)
	}

	if info := m.infoLine(w); info != "" || !m.hideHints {
		lines = append(lines, info)
	}
	lines = append(lines, hintLines...)

	out := padWidth(strings.Join(lines, "\n"), w)

	// Overlays, lowest priority first.
	if m.confirm != nil {
		out = overlay(out, m.confirmView(w), w, h)
	}
	if m.help {
		out = overlay(out, m.helpView(), w, h)
	}
	if m.form != nil && (!m.form.inline || m.form.picker != nil) {
		out = overlay(out, m.formView(w), w, h)
	}
	return normalize(out, w, h)
}

func (m *Model) screenChrome(w, h int) (tabs, hintLines []string, bodyH int) {
	tabs = tabBarLines(w, m.tab)

	hints := m.screenHints()
	hintLines = splitLines(wrapHints(w, hints))
	if m.hideHints {
		hintLines = nil
	}
	if len(tabs) > 1 && h-1-len(tabs)-1-len(hintLines) < 3 {
		tabs = tabs[:1]
	}
	maxHints := h - 1 - len(tabs) - 1 - 3
	if maxHints < 1 {
		maxHints = 1
	}
	if len(hintLines) > maxHints {
		hintLines = hintLines[:maxHints]
	}
	bodyH = h - 1 - len(tabs) - 1 - len(hintLines)
	if bodyH < 3 {
		bodyH = 3
	}
	return
}

// screenContent renders the inside of the body frame of every tab except
// Status (whose blocks frame themselves): exactly h lines of w cells each.
func (m *Model) screenContent(w, h int) []string {
	var lines []string
	switch {
	case m.tab == tabLogs:
		lines = m.logsContent(w, h)
	case m.tab == tabConnections:
		lines = m.connectionsContent(w, h)
	case m.tab == tabSettings:
		lines = m.settingsContent(w, h)
	}
	return fitLines(lines, w, h)
}

func (m *Model) screenHints() []keyHint {
	if m.tab == tabSettings && m.settingsPage == settingsGroups && m.groupDetail {
		out := append([]keyHint{}, groupDetailHints...)
		return append(out, globalHints...)
	}
	out := append([]keyHint{}, tabHints[m.tab]...)
	if m.tab == tabSettings {
		out := []keyHint{{"←/→", "Page"}}
		out = append(out, settingsHints[m.settingsPage]...)
	}
	if m.tab == tabStatus {
		if !m.dashboardEnabled(layoutProxies) {
			out = out[len(statusProxyHints):]
		}
		// The space hint follows the core state: the key connects when the
		// core is stopped and disconnects when it runs.
		for i := range out {
			if out[i].Key == "space" {
				out[i].Label = "Connect"
				if !m.coreStopped() {
					out[i].Label = "Disconnect"
				}
			}
		}
	}
	return append(out, globalHints...)
}

// titleLine is FORKBOX and its version on the left, the active profile in
// the middle and the core state badge on the right.
func (m *Model) titleLine(w int) string {
	left := styleTitle.Render("FORKBOX") + styleDim.Render(" "+version.Version)
	right := stateBadge(m.status.State)
	profile := m.profiles.Active
	if profile == "" {
		profile = m.status.ActiveProfile
	}
	mid := styleDim.Render("profile") + " " + orDash(profile)
	return spread(left, mid, right, w)
}

// spread lays three segments over one line of width w, centring the middle.
func spread(left, mid, right string, w int) string {
	lw, mw, rw := ansi.StringWidth(left), ansi.StringWidth(mid), ansi.StringWidth(right)
	if lw+mw+rw+2 > w {
		return padWidth(fitWidth(left+"  "+mid+"  "+right, w), w)
	}
	gap := w - lw - mw - rw
	a := gap / 2
	return left + strings.Repeat(" ", a) + mid + strings.Repeat(" ", gap-a) + right
}

// tabBarLines renders every tab as its number and title in square brackets,
// two spaces apart, wrapping onto more lines when the terminal is narrow.
func tabBarLines(w, cur int) []string {
	var lines []string
	line := ""
	flush := func() {
		if line != "" {
			lines = append(lines, line)
			line = ""
		}
	}
	for i, t := range tabTitles {
		seg := styleTab.Render(fmt.Sprintf("[%d %s]", i+1, t))
		if i == cur {
			seg = styleTabOn.Render(fmt.Sprintf("[%d %s]", i+1, t))
		}
		sw := ansi.StringWidth(seg)
		if line == "" {
			line = seg
			continue
		}
		if ansi.StringWidth(line)+2+sw > w {
			flush()
			line = seg
			continue
		}
		line += "  " + seg
	}
	flush()
	return lines
}

func (m *Model) infoLine(w int) string {
	switch {
	case m.infoText != "":
		return padWidth(fitWidth(styleOK.Render(cleanName(m.infoText)), w), w)
	case m.errText != "":
		return padWidth(fitWidth(styleErr.Render(cleanName(m.errText)), w), w)
	}
	return ""
}

// statusSummaryLines is the compact state block: core, profile, mode, local
// listen addresses, plus the first outstanding notice.
func (m *Model) statusSummaryLines(w int) []string {
	s := m.status
	var lines []string
	row := func(fields ...string) {
		line := fields[0]
		for _, field := range fields[1:] {
			if ansi.StringWidth(line)+4+ansi.StringWidth(field) > w {
				lines = append(lines, line)
				line = field
			} else {
				line += "    " + field
			}
		}
		lines = append(lines, line)
	}
	badge := stateBadge(s.State)
	if m.coreStopped() {
		badge = styleDim.Render("Press space to connect and start the core.")
	}
	row(badge, fieldLine("Core", styleValue.Render(strings.TrimSpace(orDash(s.Core)+" "+s.CoreVersion))))

	mode := s.Mode
	switch mode {
	case "tun":
		mode = "TUN"
	case "proxy":
		mode = "Proxy"
	}
	if up := shortUptime(s.UptimeSeconds); up != "—" {
		mode += " · uptime " + up
	}
	row(fieldLine("Profile", styleValue.Render(orDash(s.ActiveProfile)))+styleDim.Render(" · rev "+shortRev(s.Revision)), fieldLine("Mode", orDash(mode)))

	mixed, httpAddr, socksAddr, tunAddr := "", "", "", ""
	for _, in := range s.Inbounds {
		switch in.Type {
		case "mixed":
			mixed = listenAddr(in)
		case "http":
			httpAddr = listenAddr(in)
		case "socks":
			socksAddr = listenAddr(in)
		case "tun":
			tunAddr = "on"
			if len(in.Address) > 0 {
				tunAddr = "on · " + strings.Join(in.Address, ", ")
			}
		}
	}
	ports := []string{fieldLine("Mixed", orDash(mixed)), fieldLine("HTTP/SOCKS", orDash(httpAddr)+" / "+orDash(socksAddr))}
	if tunAddr != "" {
		ports = append(ports, fieldLine("TUN", tunAddr))
	}
	row(ports...)

	switch {
	case s.LastError != "":
		lines = append(lines, styleErr.Render("Error: "+s.LastError))
	case s.Dirty:
		lines = append(lines, styleWarn.Render("Unapplied changes: press [A] to apply."))
	}
	if jobs := m.jobLines(w); len(jobs) > 0 {
		lines = append(lines, jobs[0])
	}
	return lines
}

// proxyListLines renders the proxy list as two-line cards around the cursor:
// the name and the selected marker on top, tag · type · group · delay under
// it. Section headers cost one line apiece and are never selectable. w is the
// width inside the frame, h the rows inside it.
func (m *Model) proxyListLines(w, h int) []string {
	var body []string
	ord, cursorLine := 0, 0
	for _, e := range m.nodeEntries() {
		if e.Kind == nodeRowHeader {
			if len(body) > 0 {
				body = append(body, "") // air between group sections
			}
			body = append(body, styleSection.Render(cleanName(e.Text)))
			continue
		}
		nameStyle := styleValue
		if ord == m.cursorNodes {
			cursorLine = len(body)
			nameStyle = styleFocused
		}
		// Names never carry flags or emoji: cleanName turns them into plain
		// text so every card starts at the same column.
		line1 := "  " + nameStyle.Render(trunc(orDash(cleanName(e.Name)), max(6, w-14)))
		if e.Sel != "" {
			line1 += "  " + styleOK.Render("■")
		}
		meta := orDash(cleanName(e.Tag)) + " · " + e.Type + " · " + orDash(cleanName(e.Group))
		if e.Chosen != "" {
			meta += "  →  " + e.Chosen
		}
		line2 := "  " + styleDim.Render(trunc(meta, max(8, w-20))) + "  " + delayStyle(e.Delay)
		if dead := aliveStyle(e.Alive); dead != "" {
			line2 += " " + dead
		}
		body = append(body, line1, line2)
		ord++
	}
	avail := h
	if avail < 1 {
		avail = 1
	}
	start := cursorLine - (avail-2)/2
	if start > len(body)-avail {
		start = len(body) - avail
	}
	if start < 0 {
		start = 0
	}
	end := start + avail
	if end > len(body) {
		end = len(body)
	}
	return body[start:end]
}

// delayStyle colors the latency: fast green, usable yellow, slow red.
func delayStyle(text string) string {
	ms := 0
	for _, r := range text {
		if r >= '0' && r <= '9' {
			ms = ms*10 + int(r-'0')
		} else if ms > 0 {
			break
		}
	}
	if ms <= 0 {
		return styleDim.Render(text)
	}
	switch {
	case ms <= 150:
		return styleOK.Render(text)
	case ms <= 400:
		return styleWarn.Render(text)
	default:
		return styleErr.Render(text)
	}
}

// aliveStyle marks reachability: live nodes stay clean (the delay carries
// the state), dead ones get a dim marker.
func aliveStyle(alive string) string {
	if alive == "yes" {
		return ""
	}
	return styleDim.Render("□")
}

func listenAddr(in api.InboundStatus) string {
	if in.Listen == "" {
		return fmt.Sprintf("port %d", in.Port)
	}
	if in.Port == 0 {
		return in.Listen
	}
	return fmt.Sprintf("%s:%d", in.Listen, in.Port)
}

func (m *Model) jobLines(w int) []string {
	ids := m.sortedJobIDs()
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, fitWidth(styleDim.Render(jobLine(m, m.jobs[id])), w))
	}
	return out
}

// Groups screen.

func (m *Model) groupsContent(w, h int) []string {
	if len(m.groups) == 0 {
		return fitLines([]string{
			styleDim.Render("No groups yet: the core is not running or has no outbounds."),
			"",
			"Press space on Status to start the core.",
		}, w, h)
	}
	widths := []int{18, 14, 22, 7}
	rows := make([][]string, 0, len(m.groups))
	for _, g := range m.groups {
		alive, total := m.groupAlive(g)
		rows = append(rows, []string{cleanName(g.Tag), g.Strategy, orDash(cleanName(g.Selected)), fmt.Sprintf("%d/%d", alive, total)})
	}
	return fitLines(textTable([]string{"Tag", "Strategy", "Selected node", "Alive"},
		widths, rows, m.cursorGroups, w), w, h)
}

func (m *Model) groupDetailContent(w, h int) []string {
	g := m.groups[m.cursorGroups]
	var lines []string
	widths := []int{22, 20, 8, 9}
	rows := make([][]string, 0, len(g.Outbounds))
	for _, tag := range g.Outbounds {
		name, delay, dead, sel := "", delayStyle("—"), "", ""
		if n, ok := m.nodeByTag(tag); ok {
			name = n.Name
			delay = delayStyle(delayText(n.Delay))
			if !n.Alive {
				dead = aliveStyle("no")
			}
			if n.Selected {
				sel = styleOK.Render("■")
			}
		}
		if sel == "" && tag == g.Selected {
			sel = styleOK.Render("■")
		}
		rows = append(rows, []string{cleanName(tag), cleanName(name), delay, dead, sel})
	}
	lines = append(lines, styleDim.Render("Strategy: "+orDash(g.Strategy)+" · members: "+fmt.Sprint(len(g.Outbounds))))
	lines = append(lines, "")
	// renderBox keeps h-2 inner lines; the two lines above take the rest.
	tableH := h - 2 - len(lines)
	if tableH < 2 {
		tableH = 2
	}
	table, _ := textTableWindow([]string{"Tag", "Name", "Delay", "Dead", "Selected"}, widths, rows, m.cursorDetail, w-4, tableH)
	lines = append(lines, table...)
	return splitLines(renderBox("Group "+cleanName(g.Tag), w, h, lines))
}

// Profiles screen.

func (m *Model) profilesContent(w, h int) []string {
	if len(m.profiles.Items) == 0 {
		return fitLines([]string{
			styleDim.Render("No profiles yet."),
			"",
			"Press n to create the first profile.",
		}, w, h)
	}
	tableH := h
	detailH := 0
	if h >= 14 {
		tableH = h - 10
		if tableH < 5 {
			tableH = 5
		}
		detailH = h - tableH
	}
	widths := []int{2, 18, 12, 8, 8, 28}
	rows := make([][]string, 0, len(m.profiles.Items))
	for _, p := range m.profiles.Items {
		marker, changed, desc := "", "-", p.Description
		if p.Active {
			marker = "■"
		}
		if p.Dirty {
			changed = "dirty"
		}
		rows = append(rows, []string{marker, p.Name, orDash(p.Core), shortRev(p.Revision), changed, desc})
	}
	out := textTable([]string{"", "Name", "Core", "Rev", "Changed", "Description"},
		widths, rows, m.cursorProfiles, w)
	if detailH >= 3 {
		i := clamp(m.cursorProfiles, 0, len(m.profiles.Items)-1)
		out = append(out, splitLines(renderBox("Profile "+m.profiles.Items[i].Name, w, detailH, m.profileDetailLines(i, w-4)))...)
	}
	return fitLines(out, w, h)
}

func (m *Model) profileDetailLines(i, w int) []string {
	p := m.profiles.Items[i]
	desc := p.Description
	if desc == "" {
		desc = "No description."
	}
	state := "inactive"
	if p.Active {
		state = "active ■"
	}
	lines := []string{
		styleBold.Render(p.Name),
		fieldLine("Description", desc),
		fieldLine("Core", orDash(p.Core)),
		fieldLine("State", state),
		fieldLine("Revision", shortRev(p.Revision)),
		"",
	}
	lines = append(lines, wrapText("Enter activates the highlighted profile and applies it when the core runs.", w)...)
	lines = append(lines, wrapText("N creates, E edits settings, C clones, X deletes.", w)...)
	return lines
}

// Settings screen: a bordered sidebar of sub-pages on the left, the selected
// sub-page on the right. Left/right switch the page; every page keeps its own
// cursor and loaded data.

const settingsSidebarW = 22

func (m *Model) settingsContent(w, h int) []string {
	sideW := settingsSidebarW
	if sideW > w/2 {
		sideW = max(12, w/3)
	}
	rightW := w - sideW - 1
	side := renderBox("Pages", sideW, h, m.settingsSidebarLines(sideW-4, max(1, h-2)))
	pageLines := m.settingsPageLines(rightW, h)
	for i := range pageLines {
		pageLines[i] = " " + pageLines[i]
	}
	return splitLines(hjoin(side, strings.Join(pageLines, "\n")))
}

// settingsSidebarLines is the page list with the square cursor marker.
func (m *Model) settingsSidebarLines(w, h int) []string {
	var lines []string
	if h > len(settingsPageTitles) {
		lines = append(lines, "")
	}
	for i, t := range settingsPageTitles {
		marker := "  "
		if i == m.settingsPage {
			marker = "■ "
		}
		line := fitWidth(marker+t, w)
		if i == m.settingsPage {
			line = styleOK.Render(line)
		} else {
			line = styleBold.Render(line)
		}
		lines = append(lines, line)
	}
	start := clamp(m.settingsPage-h+1, 0, max(0, len(lines)-h))
	return lines[start:]
}

// settingsPageLines renders the right side: the page title, a blank line and
// the page body.
func (m *Model) settingsPageLines(w, h int) []string {
	if m.settingsPage == settingsGroups && m.groupDetail && len(m.groups) > 0 {
		return m.groupDetailContent(w, h)
	}
	header := []string{styleFocused.Render(settingsPageTitles[m.settingsPage]), ""}
	bodyH := h - len(header) - 1
	if bodyH < 1 {
		bodyH = 1
	}
	var body []string
	switch m.settingsPage {
	case settingsProfile:
		body = m.inlineFormLines(w-2, bodyH)
	case settingsRouting:
		// The header would repeat the pane bar; the routing page renders its
		// own title as part of the pane bar.
		return m.routingContent(w, h)
	case settingsSources:
		body = m.sourcesContent(w-2, bodyH)
	case settingsProfiles:
		body = m.profilesContent(w-2, bodyH)
	case settingsCores:
		body = m.coresContent(w-2, bodyH)
	case settingsGroups:
		body = m.groupsContent(w-2, bodyH)
	case settingsLayout:
		body = m.dashboardLayoutLines(bodyH)
	}
	return fitLines(append(header, body...), w, h)
}

// Subscriptions and manual nodes on one page: subscriptions on top, the
// manual nodes of the active profile below.

func (m *Model) sourcesContent(w, h int) []string {
	nodes := m.manualNodes()
	room := h - 6 // two section titles, a separator and the table headers
	if room < 4 {
		room = 4
	}
	subsH := max(2, (room+1)/2)
	manualH := max(2, room-subsH)

	var lines []string
	lines = append(lines, styleSection.Render("Subscriptions"))
	if len(m.subs) == 0 {
		lines = append(lines, styleDim.Render("None yet: press n to add a source."), "")
	} else {
		widths := []int{10, 36, 18, 6, 10, 16, 8}
		rows := make([][]string, 0, len(m.subs))
		for _, s := range m.subs {
			state := styleOK.Render("ok")
			switch {
			case s.Disabled:
				state = styleDim.Render("off")
			case s.Error != "":
				state = styleErr.Render("error")
			case s.Stale:
				state = styleWarn.Render("stale")
			}
			updated := "never"
			if s.UpdatedAt != nil {
				updated = s.UpdatedAt.Local().Format("02 Jan 15:04")
			}
			rows = append(rows, []string{
				s.ID, s.URL, orDash(s.Host), fmt.Sprint(s.NodeCount), orDash(s.Refresh), updated, state,
			})
		}
		sel := -1
		if m.sourcesFocus == 0 {
			sel = m.cursorSubs
		}
		t, _ := textTableWindow([]string{"ID", "URL", "Host", "Nodes", "Refresh", "Updated", "State"},
			widths, rows, sel, w, subsH)
		lines = append(lines, t...)
	}

	lines = append(lines, "", styleSection.Render("Manual nodes"))
	if len(nodes) == 0 {
		lines = append(lines, styleDim.Render("None yet: press n to add a source."))
	} else {
		rows := make([][]string, 0, len(nodes))
		for _, n := range nodes {
			state := styleOK.Render("on")
			if m.manualNodeOff(n.Name) {
				state = styleDim.Render("off")
			}
			rows = append(rows, []string{orDash(cleanName(n.Name)), orDash(n.Protocol), orDash(cleanName(n.Tag)), state})
		}
		sel := -1
		if m.sourcesFocus == 1 {
			sel = m.cursorManual
		}
		t, _ := textTableWindow([]string{"Name", "Protocol", "Server", "State"},
			[]int{24, 12, 30, 7}, rows, sel, w, manualH)
		lines = append(lines, t...)
	}
	return fitLines(lines, w, h)
}

// Cores screen.

func (m *Model) activeCoreName() string {
	for _, p := range m.profiles.Items {
		if p.Name == m.profiles.Active || (m.profiles.Active == "" && p.Active) {
			return p.Core
		}
	}
	return ""
}

func coreState(c api.CoreInfo, active string) string {
	switch {
	case c.Name == active && active != "":
		return styleOK.Render("current")
	case c.UpdateAvailable:
		return styleWarn.Render("update available")
	case len(c.Installed) > 0:
		return "installed"
	default:
		return styleDim.Render("not installed")
	}
}

func (m *Model) coresContent(w, h int) []string {
	if len(m.cores.Items) == 0 {
		return fitLines([]string{
			styleDim.Render("The core catalog is empty."),
			"",
			"Press i to install a core.",
		}, w, h)
	}
	tableH := h
	detailH := 0
	if h >= 14 {
		tableH = h - 12
		if tableH < 5 {
			tableH = 5
		}
		detailH = h - tableH
	}
	active := m.activeCoreName()
	widths := []int{16, 22, 26, 16}
	rows := make([][]string, 0, len(m.cores.Items))
	for _, c := range m.cores.Items {
		installed := strings.Join(c.Installed, ", ")
		if installed == "" {
			installed = "none"
		}
		rows = append(rows, []string{c.Name, c.Title, installed, coreState(c, active)})
	}
	out := textTable([]string{"Name", "Title", "Installed version", "State"},
		widths, rows, m.cursorCores, w)
	if detailH >= 3 {
		i := clamp(m.cursorCores, 0, len(m.cores.Items)-1)
		out = append(out, splitLines(renderBox("Core "+m.cores.Items[i].Name, w, detailH, m.coreDetailLines(i, w-4)))...)
	}
	return fitLines(out, w, h)
}

func (m *Model) coreDetailLines(i, w int) []string {
	c := m.cores.Items[i]
	features := strings.Join(c.Features, ", ")
	if features == "" {
		features = "none listed"
	}
	badges := []string{}
	if c.Recommended {
		badges = append(badges, "recommended")
	}
	if c.Experimental {
		badges = append(badges, "experimental")
	}
	if c.UpdateAvailable {
		badges = append(badges, "update available")
	}
	flag := "none"
	if len(badges) > 0 {
		flag = strings.Join(badges, ", ")
	}
	lines := []string{
		fieldLine("Title", orDash(c.Title)),
		fieldLine("License", orDash(c.License)),
		fieldLine("Repo", orDash(c.Repo)),
		fieldLine("Features", features),
		fieldLine("Flags", flag),
	}
	if pct, ok := m.coreProgress(c.Name); ok {
		lines = append(lines, m.progressBar.ViewAs(pct))
	}
	for _, id := range m.sortedJobIDs() {
		j := m.jobs[id]
		if j.Kind != api.JobCoreInstall && j.Kind != api.JobCoreUpdate {
			continue
		}
		if p, ok := m.progress[id]; ok && p.Progress.ID != "" && p.Progress.ID != c.Name {
			continue
		}
		lines = append(lines, styleDim.Render(jobLine(m, j)))
	}
	lines = append(lines, "")
	lines = append(lines, wrapText("Enter makes the active profile use this core and applies it.", w)...)
	lines = append(lines, wrapText("I installs, U updates, D sets the default for new profiles, X removes a version.", w)...)
	return lines
}

// Logs screen.

func (m *Model) logsContent(w, h int) []string {
	src := "all"
	switch m.logSource {
	case api.SourceDaemon:
		src = "daemon"
	case api.SourceCore:
		src = "core"
	case api.SourceAPI:
		src = "api"
	}
	follow := "off"
	if m.logFollow {
		follow = "on"
	}
	subtitle := fmt.Sprintf("Source: %s · Follow: %s", src, follow)
	if m.logSearchS != "" {
		subtitle += " · Search: " + m.logSearchS
	}
	searchH := 0
	if m.searching {
		searchH = 1
	}
	vpH := h - 4 - searchH
	if vpH < 1 {
		vpH = 1
	}
	m.logVP.Width = w - 4
	m.logVP.Height = vpH
	lines := []string{styleDim.Render(subtitle)}
	lines = append(lines, splitLines(m.logVP.View())...)
	if m.searching {
		lines = append(lines, "Search: "+m.searchIn.View())
	}
	return fitLines(lines, w, h)
}

// Connections screen.

func (m *Model) connectionsContent(w, h int) []string {
	if len(m.connections) == 0 {
		return fitLines([]string{
			styleDim.Render("No active connections."),
			"",
			"Connections appear here while the core is running.",
		}, w, h)
	}
	now := m.opts.Now()
	widths := []int{22, 14, 8, 10, 10, 10}
	rows := make([][]string, 0, len(m.connections))
	for _, c := range m.connections {
		rows = append(rows, []string{
			c.Host, orDash(cleanName(c.Node)), orDash(c.Network),
			formatBytes(c.Upload), formatBytes(c.Download),
			styleDim.Render(connDuration(now, c.Start)),
		})
	}
	return fitLines(textTable([]string{"Host", "Node", "Network", "Up", "Down", "Duration"},
		widths, rows, m.cursorConnections, w), w, h)
}

// Help and confirm overlays.

// helpSection is one titled block of the help screen.
type helpSection struct {
	title string
	hints []keyHint
}

// helpSections lists every screen and its keys; the Settings tab is expanded
// into one block per sub-page.
func (m *Model) helpSections() []helpSection {
	out := make([]helpSection, 0, len(tabTitles)+settingsPageCount)
	for i, t := range tabTitles {
		if i == tabSettings {
			for j, page := range settingsPageTitles {
				hints := append([]keyHint{{"←/→", "Page"}}, settingsHints[j]...)
				out = append(out, helpSection{title: "Settings · " + page, hints: hints})
			}
			continue
		}
		out = append(out, helpSection{title: t, hints: tabHints[i]})
	}
	return out
}

func (m *Model) helpView() string {
	w := m.width - 4
	if w > 90 {
		w = 90
	}
	if w < 20 {
		w = 20
	}
	inner := w - 6
	budget := m.height - 4
	if budget < 6 {
		budget = 6
	}
	tail := []string{styleFocused.Render("Everywhere")}
	tail = append(tail, splitLines(wrapHints(inner, globalHints))...)
	tail = append(tail, "")
	tail = append(tail, wrapText("Confirmations: y yes, n no.", inner)...)
	tail = append(tail, wrapText("Text fields: type, enter moves to the next field, ctrl+s saves, esc cancels.", inner)...)
	tail = append(tail, wrapText("Choice fields: enter opens the list, type to filter, enter picks, esc closes; a list of ids keeps the chosen set on esc.", inner)...)
	var lines []string
	sections := m.helpSections()
	if m.tab == tabSettings && m.settingsPage == settingsLayout {
		last := len(sections) - 1
		sections = append([]helpSection{sections[last]}, sections[:last]...)
	}
	for _, sec0 := range sections {
		sec := []string{styleFocused.Render(sec0.title)}
		sec = append(sec, splitLines(wrapHints(inner, sec0.hints))...)
		sec = append(sec, "")
		if len(lines)+len(sec)+len(tail) > budget {
			break
		}
		lines = append(lines, sec...)
	}
	lines = append(lines, tail...)
	if len(lines) > budget {
		lines = lines[:budget]
	}
	return dialog("Help", w, strings.Join(lines, "\n"))
}

func (m *Model) confirmView(w int) string {
	c := m.confirm
	dw := w - 4
	if dw > 70 {
		dw = 70
	}
	if dw < 12 {
		dw = 12
	}
	body := wrapText(cleanName(c.text), dw-6)
	body = append(body, "")
	body = append(body, hint(keyHint{"y", "Yes"})+"    "+hint(keyHint{"n", "No"}))
	return dialog("Confirm", dw, strings.Join(body, "\n"))
}

func wrapText(s string, w int) []string {
	if w < 4 {
		w = 4
	}
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line == "" {
			line = word
			continue
		}
		if ansi.StringWidth(line)+1+ansi.StringWidth(word) > w {
			out = append(out, line)
			line = word
			continue
		}
		line += " " + word
	}
	if line != "" {
		out = append(out, line)
	}
	if len(out) == 0 {
		out = append(out, "")
	}
	return out
}

// Formatting and layout helpers.

// fieldLine renders "Label     value" with the label dim and aligned.
func fieldLine(label, value string) string {
	return styleDim.Render(label) + strings.Repeat(" ", max(1, 10-ansi.StringWidth(label))) + value
}

// textTable renders a header and every row; the selected row is accented.
func textTable(headers []string, widths []int, rows [][]string, selected, w int) []string {
	lines, _ := textTableWindow(headers, widths, rows, selected, w, len(rows)+1)
	return lines
}

// textTableWindow renders at most height lines of a table: the header, the
// window of rows that keeps selected visible with one row of context above
// and below when possible, and "more above"/"more below" counts where rows
// are cut off. It returns the lines and the index of the first visible row.
// A selected index outside the rows shows them from the top, unaccented.
func textTableWindow(headers []string, widths []int, rows [][]string, selected, w, height int) ([]string, int) {
	if height < 2 {
		height = 2
	}
	widths = fitWidths(widths, w)
	head := styleBold.Render(fitWidth(cells(headers, widths), w))
	n := len(rows)
	body := height - 1 // the header takes one line
	if body < 1 {
		body = 1
	}
	if n <= body {
		out := make([]string, 0, n+1)
		out = append(out, head)
		for i, r := range rows {
			out = append(out, tableRow(r, widths, i == selected))
		}
		return out, 0
	}

	sel := clamp(selected, 0, n-1)
	// Shrink the row window until it plus its indicator lines fits the
	// body; the cursor keeps one row of context above when there is room.
	visible, start := body, 0
	for pass := 0; pass < 4; pass++ {
		room := body
		if start > 0 {
			room--
		}
		if start+visible < n {
			room--
		}
		if room < 1 {
			room = 1
		}
		if room == visible {
			break
		}
		visible = room
		start = sel - 1
		if start+visible > n {
			start = n - visible
		}
		if start < 0 {
			start = 0
		}
		if sel < start {
			start = sel
		}
	}
	end := start + visible
	if end > n {
		end = n
	}

	out := make([]string, 0, height)
	out = append(out, head)
	if start > 0 {
		out = append(out, styleDim.Render(fmt.Sprintf("▲ %d more above", start)))
	}
	for i := start; i < end; i++ {
		out = append(out, tableRow(rows[i], widths, i == selected))
	}
	if end < n {
		out = append(out, styleDim.Render(fmt.Sprintf("▼ %d more below", n-end)))
	}
	return out, start
}

// tableRow renders one row of a table, accented when it is the selected one.
func tableRow(r []string, widths []int, selected bool) string {
	line := cells(r, widths)
	if selected {
		line = styleOK.Render(line)
	}
	return line
}

// cells joins padded cells with two spaces between them.
func cells(vals []string, widths []int) string {
	parts := make([]string, len(widths))
	for i := range widths {
		v := ""
		if i < len(vals) {
			v = vals[i]
		}
		v = trunc(v, widths[i])
		if n := widths[i] - ansi.StringWidth(v); n > 0 {
			v += strings.Repeat(" ", n)
		}
		parts[i] = v
	}
	return strings.Join(parts, "  ")
}

// fitWidths shrinks the widest columns until the table fits w cells.
func fitWidths(widths []int, w int) []int {
	out := append([]int{}, widths...)
	total := func() int {
		s := 2 * (len(out) - 1)
		for _, x := range out {
			s += x
		}
		return s
	}
	for total() > w {
		idx := 0
		for i := range out {
			if out[i] > out[idx] {
				idx = i
			}
		}
		if out[idx] <= 3 {
			break
		}
		out[idx]--
	}
	return out
}

// renderBox draws a box of exactly w by h cells. When h is too small for a
// frame the text is shown without borders.
func renderBox(title string, w, h int, lines []string) string {
	if w < 4 {
		w = 4
	}
	if h < 3 {
		return strings.Join(fitLines(lines, w, max(h, 1)), "\n")
	}
	innerW, innerH := w-4, h-2
	body := make([]string, innerH)
	for i := 0; i < innerH; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		body[i] = padWidth(fitWidth(l, innerW), innerW)
	}
	return box(title, w, strings.Join(body, "\n"))
}

// hjoin puts two boxes of the same height side by side.
func hjoin(left, right string) string {
	l, r := splitLines(left), splitLines(right)
	n := max(len(l), len(r))
	out := make([]string, n)
	for i := 0; i < n; i++ {
		a, b := "", ""
		if i < len(l) {
			a = l[i]
		}
		if i < len(r) {
			b = r[i]
		}
		out[i] = a + b
	}
	return strings.Join(out, "\n")
}

func splitLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return []string{""}
	}
	return strings.Split(s, "\n")
}

// pinBottom pads lines with blanks so that tail ends at row h, keeping the
// lines already present at the top.
func pinBottom(lines []string, h int, tail []string) []string {
	if len(tail) == 0 {
		return lines
	}
	out := append([]string{}, lines...)
	for len(out)+len(tail) < h {
		out = append(out, "")
	}
	return append(out, tail...)
}

// fitLines returns exactly h lines of exactly w cells.
func fitLines(lines []string, w, h int) []string {
	if w < 1 {
		w = 1
	}
	out := make([]string, h)
	for i := 0; i < h; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		out[i] = padWidth(fitWidth(l, w), w)
	}
	return out
}

// normalize clips the screen to w by h and pads every line.
func normalize(s string, w, h int) string {
	return strings.Join(fitLines(splitLines(s), w, h), "\n")
}

// Existing formatting helpers, English output.

func lower(s string) string { return strings.ToLower(s) }

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func trunc(s string, n int) string {
	if n < 1 {
		return ""
	}
	if n == 1 {
		return ansi.Truncate(s, n, "")
	}
	return ansi.Truncate(s, n, "…")
}

func shortRev(s string) string {
	if s == "" {
		return "—"
	}
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

func delayText(ms int) string {
	if ms <= 0 {
		return "—"
	}
	return fmt.Sprintf("%d ms", ms)
}

func formatBytes(n int64) string {
	if n < 0 {
		return "—"
	}
	f := float64(n)
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d %s", n, units[i])
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}

func formatRate(n int64) string { return formatBytes(n) + "/s" }

func shortUptime(sec int64) string {
	if sec <= 0 {
		return "—"
	}
	h := sec / 3600
	mi := (sec % 3600) / 60
	if h > 0 {
		return fmt.Sprintf("%dh %02dm", h, mi)
	}
	return fmt.Sprintf("%dm %02ds", mi, sec%60)
}

func connDuration(now, start time.Time) string {
	if start.IsZero() {
		return "—"
	}
	d := now.Sub(start)
	if d < 0 {
		return "—"
	}
	d = d.Round(time.Second)
	if d >= time.Hour {
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
	if d >= time.Minute {
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}

func sortLabel(byDelay bool) string {
	if byDelay {
		return "delay"
	}
	return "tag"
}

func jobLine(m *Model, j api.Job) string {
	line := fmt.Sprintf("%s · %s", jobKind(j.Kind), jobState(j.State))
	if p, ok := m.progress[j.ID]; ok {
		if p.Progress.Stage != "" {
			line += " · " + p.Progress.Stage
		}
		line += fmt.Sprintf(" · %d%%", int(jobFraction(p.Progress)*100))
	}
	if j.Error != "" {
		line += " · " + j.Error
	}
	return line
}

func jobKind(kind string) string {
	switch kind {
	case api.JobCoreInstall:
		return "Core install"
	case api.JobCoreUpdate:
		return "Core update"
	case api.JobNodesTest:
		return "Node test"
	}
	if kind == "" {
		return "Job"
	}
	return kind
}

func jobState(s string) string {
	switch s {
	case api.JobRunning:
		return "running"
	case api.JobDone:
		return "done"
	case api.JobError:
		return "failed"
	}
	return orDash(s)
}

// coreProgress returns the best-known fraction for a core's install/update.
func (m *Model) coreProgress(name string) (float64, bool) {
	ids := make([]string, 0, len(m.jobs))
	for id := range m.jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		j := m.jobs[id]
		if p, ok := m.progress[id]; ok && p.Progress.ID == name {
			return jobFraction(p.Progress), true
		}
		if j.Kind != api.JobCoreInstall && j.Kind != api.JobCoreUpdate {
			continue
		}
		if j.Progress != nil && (j.Progress.ID == "" || j.Progress.ID == name) {
			return jobFraction(*j.Progress), true
		}
	}
	return 0, false
}

func jobFraction(p api.Progress) float64 {
	if p.Done {
		return 1
	}
	if p.Total <= 0 {
		return 0
	}
	return float64(p.Downloaded) / float64(p.Total)
}

func (m *Model) sortedJobIDs() []string {
	ids := make([]string, 0, len(m.jobs))
	for id := range m.jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (m *Model) groupAlive(g api.Group) (alive, total int) {
	total = len(g.Outbounds)
	for _, tag := range g.Outbounds {
		if n, ok := m.nodeByTag(tag); ok && n.Alive {
			alive++
		}
	}
	return alive, total
}

// logLine renders one log row; the level paints the whole line so errors
// stand out while scrolling.
func logLine(e api.LogEntry) string {
	base := fmt.Sprintf("%s %-6s %s", e.Time.Format("15:04:05"), e.Source, e.Line)
	l := lower(e.Line)
	switch {
	case contains(l, "error"), contains(l, "fatal"):
		return styleErr.Render(base)
	case contains(l, "warn"):
		return styleWarn.Render(base)
	}
	return base
}

// refreshLogs filters and renders the log ring into the viewport.
func (m *Model) refreshLogs() {
	f := lower(m.logSearchS)
	lines := make([]string, 0, len(m.logs))
	for _, e := range m.logs {
		if m.logSource != "" && e.Source != m.logSource {
			continue
		}
		if f != "" && !contains(lower(e.Line), f) {
			continue
		}
		lines = append(lines, logLine(e))
	}
	m.logVP.SetContent(strings.Join(lines, "\n"))
	if m.logFollow {
		m.logVP.GotoBottom()
	}
}
