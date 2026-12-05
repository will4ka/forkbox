package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"forklient/internal/api"
	"forklient/internal/version"
)

var (
	styleHeader    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	styleTab       = lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Padding(0, 1)
	styleTabActive = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("16")).Background(lipgloss.Color("39")).Padding(0, 1)
	styleOK        = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	styleWarn      = lipgloss.NewStyle().Foreground(lipgloss.Color("220"))
	styleErr       = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	styleDim       = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	styleBold      = lipgloss.NewStyle().Bold(true)
	styleConfirm   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))
	styleCard      = lipgloss.NewStyle().Padding(0, 1)
	styleCardCur   = lipgloss.NewStyle().Padding(0, 1).Border(lipgloss.NormalBorder()) // square corners by design rule: no rounding in the TUI
)

func lipglossPlain() lipgloss.Style { return lipgloss.NewStyle() }
func lipglossBold() lipgloss.Style  { return lipgloss.NewStyle().Bold(true) }
func lipglossSelected() lipgloss.Style {
	return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
}

// View renders the whole screen.
func (m *Model) View() string {
	var b strings.Builder
	b.WriteString(m.headerView())
	b.WriteString("\n")
	b.WriteString(m.bodyView())
	b.WriteString("\n")
	if m.errText != "" {
		b.WriteString(styleErr.Render("⚠ " + m.errText))
		b.WriteString("\n")
	}
	if m.confirm != nil {
		b.WriteString(styleConfirm.Render(m.confirm.text + "   [y] да  [n] нет"))
		b.WriteString("\n")
	}
	b.WriteString(m.footerView())
	return b.String()
}

func (m *Model) headerView() string {
	var b strings.Builder
	b.WriteString(styleHeader.Render("FORKLIENT " + version.Version))
	b.WriteString("  ")
	for i, t := range tabTitles {
		label := fmt.Sprintf("%d %s", i+1, t)
		if i == m.tab {
			b.WriteString(styleTabActive.Render("▸ " + label))
		} else {
			b.WriteString(styleTab.Render(label))
		}
	}
	return b.String()
}

func (m *Model) footerView() string {
	hints := map[int]string{
		tabStatus:      "A применить · U поднять · S остановить · R перезапустить",
		tabNodes:       "↑/↓ выбор · / фильтр · T тест всех · t тест ноды · s сортировка",
		tabGroups:      "↑/↓ группа · Enter ноды группы",
		tabProfiles:    "↑/↓ профиль · Enter активировать",
		tabCores:       "↑/↓ ядро · I установить · U обновить · D по умолчанию · X удалить версию",
		tabLogs:        "1 все · 2 daemon · 3 core · 4 api · / поиск · f follow · G конец",
		tabConnections: "↑/↓ соединение · X закрыть",
	}
	base := "1–7 / [ ] вкладки · Esc назад · q выход"
	if h, ok := hints[m.tab]; ok {
		base = h + " · " + base
	}
	return styleDim.Render(base)
}

func (m *Model) bodyView() string {
	if m.tab == tabLogs {
		return m.logsView()
	}
	if m.tab == tabGroups && m.groupDetail {
		return m.groupDetailView()
	}
	var b strings.Builder
	switch m.tab {
	case tabStatus:
		b.WriteString(m.statusView())
	case tabNodes:
		b.WriteString(m.nodesView())
	case tabGroups:
		b.WriteString(m.groupsView())
	case tabProfiles:
		b.WriteString(m.profilesView())
	case tabCores:
		b.WriteString(m.coresView())
	case tabConnections:
		b.WriteString(m.connectionsView())
	}
	return b.String()
}

func (m *Model) statusView() string {
	s := m.status
	var b strings.Builder
	label, style := stateStyle(s.State)
	b.WriteString("Состояние: ")
	b.WriteString(style.Render(label))
	if s.PID > 0 {
		b.WriteString(styleDim.Render(fmt.Sprintf("  pid %d", s.PID)))
	}
	b.WriteString("\n")
	b.WriteString(fmt.Sprintf("Ядро: %s %s\n", orDash(s.Core), s.CoreVersion))
	b.WriteString(fmt.Sprintf("Профиль: %s\n", orDash(s.ActiveProfile)))
	mode := s.Mode
	switch mode {
	case "tun":
		mode = "TUN"
	case "proxy":
		mode = "Прокси"
	}
	b.WriteString(fmt.Sprintf("Режим: %s · uptime %s\n", orDash(mode), shortUptime(s.UptimeSeconds)))
	if s.Dirty {
		b.WriteString(styleWarn.Render("Есть неприменённые изменения — [A] перезапустить VPN"))
		b.WriteString("\n")
	}
	if len(s.Inbounds) > 0 {
		parts := make([]string, 0, len(s.Inbounds))
		for _, in := range s.Inbounds {
			addr := in.Listen
			if addr == "" {
				addr = "?"
			}
			parts = append(parts, fmt.Sprintf("%s %s:%d", in.Type, addr, in.Port))
		}
		b.WriteString("Инбаунды: " + strings.Join(parts, ", ") + "\n")
	}
	if t := s.Traffic; t != nil {
		b.WriteString(fmt.Sprintf("Скорость: ↑ %s  ↓ %s\n", formatRate(t.Up), formatRate(t.Down)))
		b.WriteString(fmt.Sprintf("Трафик: ↑ %s  ↓ %s\n", formatBytes(t.UploadTotal), formatBytes(t.DownloadTotal)))
	} else {
		b.WriteString("Скорость: —\n")
	}
	b.WriteString(fmt.Sprintf("Ревизии: применена %s · профиль %s\n", shortRev(s.AppliedRevision), shortRev(s.Revision)))
	if s.RestartCount > 0 {
		b.WriteString(fmt.Sprintf("Перезапусков ядра: %d\n", s.RestartCount))
	}
	for _, w := range s.Warnings {
		b.WriteString(styleWarn.Render("⚠ " + w))
		b.WriteString("\n")
	}
	if s.LastError != "" {
		b.WriteString(styleErr.Render("Ошибка: " + s.LastError))
		b.WriteString("\n")
	}
	return b.String()
}

func stateStyle(state string) (string, lipgloss.Style) {
	switch state {
	case "running":
		return "работает", styleOK
	case "degraded":
		return "деградация", styleWarn
	case "error":
		return "ошибка", styleErr
	case "starting":
		return "запускается", styleWarn
	case "stopping":
		return "останавливается", styleWarn
	default:
		return "остановлен", styleDim
	}
}

func (m *Model) nodesView() string {
	var b strings.Builder
	filter := "—"
	if m.filterIn.Value() != "" {
		filter = m.filterIn.Value()
	}
	b.WriteString(styleDim.Render(fmt.Sprintf("Фильтр: %s · сортировка: %s", filter, sortLabel(m.sortByDelay))))
	b.WriteString("\n")
	b.WriteString(m.nodeTable.View())
	b.WriteString("\n")
	for _, id := range m.sortedJobIDs() {
		j := m.jobs[id]
		if j.Kind != api.JobNodesTest {
			continue
		}
		b.WriteString(styleDim.Render(jobLine(m, j)))
		b.WriteString("\n")
	}
	return b.String()
}

func sortLabel(byDelay bool) string {
	if byDelay {
		return "по задержке"
	}
	return "по тегу"
}

func (m *Model) groupsView() string {
	var b strings.Builder
	if len(m.groups) == 0 {
		return styleDim.Render("Группы недоступны: ядро не запущено.") + "\n"
	}
	b.WriteString(styleBold.Render(fmt.Sprintf("%-3s %-18s %-10s %-16s %5s %s", "", "ТЕГ", "СТРАТЕГИЯ", "ВЫБРАНО", "ПУЛ", "ЖИВЫХ")))
	b.WriteString("\n")
	for i, g := range m.groups {
		cur := " "
		if i == m.cursorGroups {
			cur = "▸"
		}
		alive, total := m.groupAlive(g)
		line := fmt.Sprintf("%-3s %-18s %-10s %-16s %5d %d/%d",
			cur, trunc(g.Tag, 18), g.Strategy, trunc(orDash(g.Selected), 16), g.Pool, alive, total)
		if i == m.cursorGroups {
			line = styleOK.Render(line)
		}
		b.WriteString(line)
		b.WriteString("\n")
		for _, w := range g.Warnings {
			b.WriteString(styleWarn.Render("   ⚠ " + w))
			b.WriteString("\n")
		}
	}
	return b.String()
}

func (m *Model) groupDetailView() string {
	g := m.groups[m.cursorGroups]
	var b strings.Builder
	b.WriteString(styleBold.Render("Группа " + g.Tag + " · " + g.Strategy))
	b.WriteString("\n")
	tags := g.Outbounds
	if len(tags) == 0 {
		b.WriteString(styleDim.Render("Нет outbounds."))
		b.WriteString("\n")
	}
	for i, tag := range tags {
		cur := "  "
		if i == m.cursorDetail {
			cur = "▸ "
		}
		delay := "—"
		mark := ""
		if n, ok := m.nodeByTag(tag); ok {
			delay = delayText(n.Delay)
			if n.Selected {
				mark = "  выбрано"
			}
			if !n.Alive {
				mark += "  мёртв"
			}
		} else if tag == g.Selected {
			mark = "  выбрано"
		}
		line := fmt.Sprintf("%s%-24s %10s%s", cur, trunc(tag, 24), delay, mark)
		if i == m.cursorDetail {
			line = styleOK.Render(line)
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}

func (m *Model) profilesView() string {
	var b strings.Builder
	b.WriteString(styleBold.Render(fmt.Sprintf("%-3s %-20s %-12s %-14s %-9s %s", "", "ИМЯ", "ЯДРО", "РЕВИЗИЯ", "АКТИВНЫЙ", "ИЗМЕНЕНИЯ")))
	b.WriteString("\n")
	if len(m.profiles.Items) == 0 {
		b.WriteString(styleDim.Render("Профилей нет."))
		b.WriteString("\n")
		return b.String()
	}
	for i, p := range m.profiles.Items {
		cur := " "
		if i == m.cursorProfiles {
			cur = "▸"
		}
		active, changes := "—", "—"
		if p.Active {
			active = "■ да"
		}
		if p.Dirty {
			changes = "есть"
		}
		line := fmt.Sprintf("%-3s %-20s %-12s %-14s %-9s %s",
			cur, trunc(p.Name, 20), orDash(p.Core), shortRev(p.Revision), active, changes)
		if i == m.cursorProfiles {
			line = styleOK.Render(line)
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}

func (m *Model) coresView() string {
	var b strings.Builder
	if len(m.cores.Items) == 0 {
		return styleDim.Render("Каталог ядер пуст.") + "\n"
	}
	for i, c := range m.cores.Items {
		style := styleCard
		title := c.Title
		if title == "" {
			title = c.Name
		}
		header := "  " + title + " (" + c.Name + ")"
		if i == m.cursorCores {
			style = styleCardCur
			header = "▸ " + title + " (" + c.Name + ")"
		}
		var lines []string
		lines = append(lines, styleBold.Render(header))
		lines = append(lines, "версия манифеста: "+orDash(c.Version))
		inst := "нет"
		if len(c.Installed) > 0 {
			inst = strings.Join(c.Installed, ", ")
		}
		lines = append(lines, "установлено: "+inst)
		cur := c.Current
		if cur == "" {
			cur = "—"
		}
		lines = append(lines, "current: "+cur)
		var badges []string
		if c.Recommended {
			badges = append(badges, styleOK.Render("[рекомендуемое]"))
		}
		if c.Experimental {
			badges = append(badges, styleWarn.Render("[экспериментальное]"))
		}
		if c.UpdateAvailable {
			badges = append(badges, styleWarn.Render("[есть обновление]"))
		}
		if len(badges) > 0 {
			lines = append(lines, strings.Join(badges, " "))
		}
		if len(c.Features) > 0 {
			chips := make([]string, 0, len(c.Features))
			for _, f := range c.Features {
				chips = append(chips, "["+f+"]")
			}
			lines = append(lines, "features: "+strings.Join(chips, " "))
		}
		if pct, ok := m.coreProgress(c.Name); ok {
			lines = append(lines, m.progressBar.ViewAs(pct))
		}
		for _, id := range m.sortedJobIDs() {
			j := m.jobs[id]
			if j.Kind != api.JobCoreInstall && j.Kind != api.JobCoreUpdate {
				continue
			}
			if p := m.progress[id]; p.Progress.ID != "" && p.Progress.ID != c.Name {
				continue
			}
			lines = append(lines, styleDim.Render(jobLine(m, j)))
		}
		b.WriteString(style.Render(strings.Join(lines, "\n")))
		b.WriteString("\n")
	}
	return b.String()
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

func jobLine(m *Model, j api.Job) string {
	line := fmt.Sprintf("задача %s: %s", j.Kind, jobState(j.State))
	if p, ok := m.progress[j.ID]; ok {
		if p.Progress.Stage != "" {
			line += " · " + p.Progress.Stage
		}
		line += fmt.Sprintf(" · %d%%", int(jobFraction(p.Progress)*100))
	}
	if j.Error != "" {
		line += " · " + j.Error
	}
	if j.State == api.JobDone && len(j.Result) > 0 {
		line += " · готово"
	}
	return line
}

func jobState(s string) string {
	switch s {
	case api.JobRunning:
		return "выполняется"
	case api.JobDone:
		return "завершена"
	case api.JobError:
		return "ошибка"
	}
	return s
}

func (m *Model) sortedJobIDs() []string {
	ids := make([]string, 0, len(m.jobs))
	for id := range m.jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (m *Model) logsView() string {
	var b strings.Builder
	src := "все"
	switch m.logSource {
	case api.SourceDaemon:
		src = "daemon"
	case api.SourceCore:
		src = "core"
	case api.SourceAPI:
		src = "api"
	}
	follow := "выкл"
	if m.logFollow {
		follow = "вкл"
	}
	line := fmt.Sprintf("Источник: %s · follow: %s", src, follow)
	if m.logSearchS != "" {
		line += " · поиск: " + m.logSearchS
	}
	b.WriteString(styleDim.Render(line))
	b.WriteString("\n")
	b.WriteString(m.logVP.View())
	b.WriteString("\n")
	if m.searching {
		b.WriteString(m.searchIn.View())
		b.WriteString("\n")
	}
	return b.String()
}

func (m *Model) connectionsView() string {
	var b strings.Builder
	if len(m.connections) == 0 {
		return styleDim.Render("Активных соединений нет.") + "\n"
	}
	b.WriteString(styleBold.Render(fmt.Sprintf("%-24s %-16s %-6s %10s %10s %10s", "ХОСТ", "НОДА", "СЕТЬ", "ВВЕРХ", "ВНИЗ", "ДЛИТЕЛЬНОСТЬ")))
	b.WriteString("\n")
	now := m.opts.Now()
	for i, c := range m.connections {
		cur := "  "
		if i == m.cursorConnections {
			cur = "▸ "
		}
		line := fmt.Sprintf("%s%-22s %-16s %-6s %10s %10s %10s",
			cur, trunc(c.Host, 22), trunc(orDash(c.Node), 16), orDash(c.Network),
			formatBytes(c.Upload), formatBytes(c.Download), connDuration(now, c.Start))
		if i == m.cursorConnections {
			line = styleOK.Render(line)
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}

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
		lines = append(lines, fmt.Sprintf("%s %-6s %s", e.Time.Format("15:04:05"), e.Source, e.Line))
	}
	m.logVP.SetContent(strings.Join(lines, "\n"))
	if m.logFollow {
		m.logVP.GotoBottom()
	}
}

// Helpers.

func lower(s string) string { return strings.ToLower(s) }

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

func shortRev(s string) string {
	if s == "" {
		return "—"
	}
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func delayText(ms int) string {
	if ms <= 0 {
		return "—"
	}
	return fmt.Sprintf("%d мс", ms)
}

func formatBytes(n int64) string {
	if n < 0 {
		return "—"
	}
	f := float64(n)
	units := []string{"Б", "КиБ", "МиБ", "ГиБ", "ТиБ"}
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

func formatRate(n int64) string { return formatBytes(n) + "/с" }

func shortUptime(sec int64) string {
	if sec <= 0 {
		return "—"
	}
	h := sec / 3600
	mi := (sec % 3600) / 60
	if h > 0 {
		return fmt.Sprintf("%dч %02dм", h, mi)
	}
	return fmt.Sprintf("%dм %02dс", mi, sec%60)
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
		return fmt.Sprintf("%dч%02dм", int(d.Hours()), int(d.Minutes())%60)
	}
	if d >= time.Minute {
		return fmt.Sprintf("%dм%02dс", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dс", int(d.Seconds()))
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
