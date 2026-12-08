package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"forkbox/internal/api"
	"forkbox/internal/profile"
	"forkbox/internal/routing"
)

// table renders rows through tabwriter with the given header.
func table(header []string, rows [][]string) string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(header, "\t"))
	for _, r := range rows {
		fmt.Fprintln(w, strings.Join(r, "\t"))
	}
	_ = w.Flush()
	return b.String()
}

func dash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "да"
	}
	return "нет"
}

func shortRev(rev string) string {
	if len(rev) > 12 {
		return rev[:12]
	}
	if rev == "" {
		return "—"
	}
	return rev
}

// humanBytes formats a byte count with binary units.
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < 3; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// humanUptime formats a duration in seconds as days/hours/minutes.
func humanUptime(sec int64) string {
	if sec <= 0 {
		return "—"
	}
	d := time.Duration(sec) * time.Second
	days := int64(d.Hours()) / 24
	hours := int64(d.Hours()) % 24
	mins := int64(d.Minutes()) % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dд %dч %dм", days, hours, mins)
	case hours > 0:
		return fmt.Sprintf("%dч %dм", hours, mins)
	default:
		return fmt.Sprintf("%dм %dс", mins, int64(d.Seconds())%60)
	}
}

// renderStatus prints a key/value table of the daemon state.
func renderStatus(s api.Status) string {
	inbounds := make([]string, 0, len(s.Inbounds))
	for _, in := range s.Inbounds {
		inbounds = append(inbounds, fmt.Sprintf("%s/%d", in.Type, in.Port))
	}
	rows := [][]string{
		{"Состояние", dash(s.State)},
		{"Ядро", strings.TrimSpace(dash(s.Core) + " " + s.CoreVersion)},
		{"Профиль", dash(s.ActiveProfile)},
		{"Режим", dash(s.Mode)},
		{"Dirty", yesNo(s.Dirty)},
		{"Инбаунды", dash(strings.Join(inbounds, ", "))},
		{"PID", strconv.Itoa(s.PID)},
		{"Аптайм", humanUptime(s.UptimeSeconds)},
		{"Предупреждения", dash(strings.Join(s.Warnings, "; "))},
		{"Последняя ошибка", dash(s.LastError)},
	}
	rows = append(rows, []string{"Ревизия", dash(s.Revision)}, []string{"Применено", dash(s.AppliedRevision)})
	return table([]string{"ПОЛЕ", "ЗНАЧЕНИЕ"}, rows)
}

// renderNodes sorts nodes by group and tag and renders the runtime table.
func renderNodes(nodes []api.Node) string {
	list := append([]api.Node(nil), nodes...)
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Group != list[j].Group {
			return list[i].Group < list[j].Group
		}
		return list[i].Tag < list[j].Tag
	})
	rows := make([][]string, 0, len(list))
	for _, n := range list {
		delay := "—"
		if n.Delay > 0 {
			delay = strconv.Itoa(n.Delay)
		}
		rows = append(rows, []string{
			n.Tag, dash(n.Name), dash(n.Protocol), dash(n.Group), delay,
			yesNo(n.Alive), yesNo(n.Selected), n.Error,
		})
	}
	return table([]string{"ТЕГ", "ИМЯ", "ПРОТОКОЛ", "ГРУППА", "ЗАДЕРЖКА", "ЖИВ", "ВЫБРАН", "ОШИБКА"}, rows)
}

// renderGroups prints the outbound groups with their selection state.
func renderGroups(groups []api.Group) string {
	rows := make([][]string, 0, len(groups))
	for _, g := range groups {
		rows = append(rows, []string{
			g.Tag, dash(g.Strategy), groupChoice(g), strconv.Itoa(g.Pool),
			strconv.Itoa(len(groupNodes(g))), strings.Join(g.Warnings, "; "),
		})
	}
	return table([]string{"ТЕГ", "СТРАТЕГИЯ", "ВЫБРАНО", "ПУЛ", "НОД", "ПРЕДУПРЕЖДЕНИЯ"}, rows)
}

// groupChoice names what the group selector points at: the balancer, or the
// node it currently uses.
func groupChoice(g api.Group) string {
	if g.Balancer {
		return profile.BalancerTag(g.Tag) + " (" + g.Selected + ")"
	}
	return dash(g.Selected)
}

// groupNodes lists the group's nodes; the leading balancer is not a node.
func groupNodes(g api.Group) []string {
	out := g.Outbounds
	if len(out) > 0 && out[0] == profile.BalancerTag(g.Tag) {
		out = out[1:]
	}
	return out
}

// renderProfiles prints the profile list.
func renderProfiles(list api.ProfilesList) string {
	rows := make([][]string, 0, len(list.Items))
	for _, p := range list.Items {
		rows = append(rows, []string{
			p.Name, p.Description, dash(p.Core), shortRev(p.Revision),
			yesNo(p.Active), yesNo(p.Dirty),
		})
	}
	return table([]string{"ИМЯ", "ОПИСАНИЕ", "ЯДРО", "РЕВИЗИЯ", "АКТИВНЫЙ", "DIRTY"}, rows)
}

// renderCores prints the installable cores.
func renderCores(list api.CoresList) string {
	rows := make([][]string, 0, len(list.Items))
	for _, c := range list.Items {
		update := "—"
		if c.UpdateAvailable {
			update = "да"
		}
		kind, renderer, source := "встроенное", "—", "—"
		if c.Custom {
			kind = "пользовательское"
			renderer = dash(c.Renderer)
			source = dash(c.Source)
		}
		rows = append(rows, []string{
			c.Name, c.Title, kind, renderer, source, dash(c.Version), dash(strings.Join(c.Installed, ", ")),
			dash(c.Current), update, yesNo(c.Recommended), yesNo(c.Experimental),
		})
	}
	return table([]string{"ИМЯ", "ЗАГОЛОВОК", "ТИП", "РЕНДЕРЕР", "ИСТОЧНИК", "ВЕРСИЯ", "УСТАНОВЛЕНО", "CURRENT", "ОБНОВЛЕНИЕ", "РЕКОМЕНДУЕМОЕ", "ЭКСПЕРИМЕНТ"}, rows)
}

// renderSubs prints subscriptions without leaking URLs.
func renderSubs(subs []api.SubscriptionInfo) string {
	rows := make([][]string, 0, len(subs))
	for _, s := range subs {
		updated := "—"
		if s.UpdatedAt != nil {
			updated = s.UpdatedAt.Local().Format("2006-01-02 15:04")
		}
		traffic := "—"
		if s.UserInfo != nil {
			total := humanBytes(s.UserInfo.Total)
			if s.UserInfo.Total == 0 {
				total = "без лимита"
			}
			traffic = fmt.Sprintf("%s / %s", humanBytes(s.UserInfo.Upload+s.UserInfo.Download), total)
		}
		rows = append(rows, []string{
			s.ID, dash(s.Host), strconv.Itoa(s.NodeCount), updated,
			yesNo(!s.Disabled), yesNo(s.Stale), traffic, s.Error,
		})
	}
	return table([]string{"ID", "HOST", "НОД", "ОБНОВЛЕНО", "ВКЛ", "УСТАРЕЛО", "ТРАФИК", "ОШИБКА"}, rows)
}

// renderConnections prints active connections.
func renderConnections(conns []api.Connection) string {
	rows := make([][]string, 0, len(conns))
	now := time.Now()
	for _, c := range conns {
		dur := "—"
		if !c.Start.IsZero() {
			dur = time.Since(c.Start).Round(time.Second).String()
			if c.Start.After(now) {
				dur = "0s"
			}
		}
		rows = append(rows, []string{
			c.ID, dash(c.Node), dash(c.Host), dash(c.Network),
			dash(c.Src) + " → " + dash(c.Dst),
			humanBytes(c.Upload) + " / " + humanBytes(c.Download), dur,
		})
	}
	return table([]string{"ID", "НОДА", "ХОСТ", "СЕТЬ", "SRC → DST", "ВВЕРХ / ВНИЗ", "ДЛИТЕЛЬНОСТЬ"}, rows)
}

// renderRuleSets prints installed SRS files.
func renderRuleSets(sets []api.RuleSetInfo) string {
	rows := make([][]string, 0, len(sets))
	for _, s := range sets {
		rows = append(rows, []string{
			s.ID, humanBytes(s.Size), s.ModTime.Local().Format("2006-01-02 15:04"), yesNo(s.Stale),
		})
	}
	return table([]string{"ID", "РАЗМЕР", "ИЗМЕНЁН", "УСТАРЕЛ"}, rows)
}

// renderRouting prints the ordered routing rules.
func renderRouting(rules []routing.Rule) string {
	rows := make([][]string, 0, len(rules))
	for i, r := range rules {
		enabled := "да"
		if r.Disabled {
			enabled = "нет"
		}
		rows = append(rows, []string{
			strconv.Itoa(i + 1), dash(r.ID), enabled, matchers(r), dash(string(r.Target)), dash(r.Preset),
		})
	}
	return table([]string{"№", "ID", "ВКЛ", "МАТЧЕРЫ", "ЦЕЛЬ", "ПРЕСЕТ"}, rows)
}

// matchers summarizes the non-empty matchers of a rule.
func matchers(r routing.Rule) string {
	var parts []string
	if r.Geo != nil {
		parts = append(parts, fmt.Sprintf("geo:%s(%s)", r.Geo.Code, strings.Join(r.Geo.Kinds, ",")))
	}
	if len(r.DomainSuffix) > 0 {
		parts = append(parts, "suffix:"+strings.Join(r.DomainSuffix, ","))
	}
	if len(r.DomainKeyword) > 0 {
		parts = append(parts, "keyword:"+strings.Join(r.DomainKeyword, ","))
	}
	if len(r.DomainRegex) > 0 {
		parts = append(parts, "regex:"+strings.Join(r.DomainRegex, ","))
	}
	if len(r.IPCIDR) > 0 {
		parts = append(parts, "cidr:"+strings.Join(r.IPCIDR, ","))
	}
	if r.IPIsPrivate {
		parts = append(parts, "private")
	}
	if len(r.RuleSet) > 0 {
		parts = append(parts, "set:"+strings.Join(r.RuleSet, ","))
	}
	if len(r.Protocol) > 0 {
		parts = append(parts, "proto:"+strings.Join(r.Protocol, ","))
	}
	if len(r.Process) > 0 {
		parts = append(parts, "app:"+strings.Join(r.Process, ","))
	}
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, " ")
}

// renderGeo prints countries and categories of the geo catalog.
func renderGeo(cat api.GeoCatalog) string {
	countryRows := make([][]string, 0, len(cat.Countries))
	index := make(map[string]int)
	for _, item := range cat.Countries {
		key := item.Code
		if key == "" {
			key = item.ID
		}
		row, ok := index[key]
		if !ok {
			row = len(countryRows)
			index[key] = row
			countryRows = append(countryRows, []string{dash(key), dash(item.Title), "—", "—", "—"})
		}
		installed := yesNo(item.Installed)
		if item.Stale {
			installed += " (устарело)"
		}
		switch item.Kind {
		case "domains":
			countryRows[row][2] = dash(item.Source) + ": " + installed
		default:
			countryRows[row][3] = installed
		}
	}
	catRows := make([][]string, 0, len(cat.Categories))
	for _, item := range cat.Categories {
		catRows = append(catRows, []string{
			dash(item.Code), dash(item.Title), yesNo(item.Installed), humanBytes(item.Size), yesNo(item.Stale),
		})
	}
	var b strings.Builder
	b.WriteString("СТРАНЫ\n")
	b.WriteString(table([]string{"КОД", "НАЗВАНИЕ", "ДОМЕНЫ", "IP", "УСТАРЕЛО"}, countryRows))
	b.WriteString("\nКАТЕГОРИИ\n")
	b.WriteString(table([]string{"ID", "НАЗВАНИЕ", "УСТАНОВЛЕНО", "РАЗМЕР", "УСТАРЕЛО"}, catRows))
	return b.String()
}

// parseCSV splits a comma-separated list, dropping empty and duplicated items.
func parseCSV(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
	}
	return out
}

// profileOf parses a profile document received from the API.
func profileOf(doc api.ProfileDoc) (*profile.Profile, error) {
	return profile.Parse([]byte(doc.YAML), doc.Name, doc.Name)
}
