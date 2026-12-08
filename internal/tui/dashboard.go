package tui

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const (
	layoutStatus      = "status"
	layoutTitle       = "title"
	layoutProxies     = "proxies"
	layoutTraffic     = "traffic"
	layoutConnections = "connections"
)

var dashboardBlocks = []struct {
	id, title, description string
	minHeight              int
}{
	{layoutStatus, "Connection status", "Core, profile, mode and local ports", 3},
	{layoutTitle, "FORKBOX banner", "Large ASCII title", 3},
	{layoutProxies, "Proxies", "Select and test proxy nodes", proxySlotMin},
	{layoutTraffic, "Live traffic", "Download, upload and session totals", 4},
	{layoutConnections, "Active connections", "Connection count and busiest hosts", 3},
}

type layoutBlock struct {
	ID      string `yaml:"id"`
	Enabled bool   `yaml:"enabled"`
	Order   int    `yaml:"order"`
}

func defaultDashboardLayout() []layoutBlock {
	layout := make([]layoutBlock, len(dashboardBlocks))
	for i, b := range dashboardBlocks {
		layout[i] = layoutBlock{ID: b.id, Enabled: true, Order: i + 1}
	}
	return layout
}

func (m *Model) dashboardEnabled(id string) bool {
	for _, b := range m.dashboardLayout {
		if b.ID == id {
			return b.Enabled
		}
	}
	return false
}

// The Layout page lists the dashboard blocks and, as the last row, the
// action bar; the cursor may sit on any of them.
func (m *Model) layoutRowCount() int { return len(m.dashboardLayout) + 1 }

func (m *Model) editDashboard(k string) tea.Cmd {
	i := m.dashboardCursor
	layout := slices.Clone(m.dashboardLayout)
	last := m.layoutRowCount() - 1
	switch k {
	case "up", "down":
		d := 1
		if k == "up" {
			d = -1
		}
		m.dashboardCursor = clamp(i+d, 0, last)
		return nil
	case "enter", " ":
		if i == len(layout) {
			m.hideHints = !m.hideHints
			break
		}
		layout[i].Enabled = !layout[i].Enabled
	case "J", "K":
		if i >= len(layout) {
			return nil
		}
		j := i + 1
		if k == "J" {
			j = i - 1
		}
		if j < 0 || j > last {
			return nil
		}
		layout[i], layout[j] = layout[j], layout[i]
		layout[i].Order, layout[j].Order = i+1, j+1
		i = j
	default:
		return nil
	}
	if err := m.saveDashboardPreferences(layout); err != nil {
		m.infoText = ""
		return m.setErr(fmt.Errorf("save UI layout: %w", err))
	}
	m.dashboardLayout, m.dashboardCursor, m.dashboardOffset = layout, i, 0
	m.errText = ""
	return nil
}

func (m *Model) dashboardLayoutLines(h int) []string {
	var lines []string
	for i, b := range m.dashboardLayout {
		for _, spec := range dashboardBlocks {
			if spec.id != b.ID {
				continue
			}
			lines = append(lines, layoutRow(i == m.dashboardCursor, b.Enabled, fmt.Sprintf("%d. %s", b.Order, spec.title), spec.description))
		}
	}
	lines = append(lines, "", layoutRow(m.dashboardCursor == len(m.dashboardLayout), !m.hideHints, "Action bar", "keys of the current screen; ? shows them any time"))
	if h > len(lines)+1 {
		lines = append(lines, "", styleDim.Render("Changes save immediately."))
	}
	first := clamp(m.dashboardCursor-h+1, 0, max(0, len(lines)-h))
	return lines[first:min(first+h, len(lines))]
}

// layoutRow is one toggleable line of the Layout page: cursor, square mark,
// title and a dim description.
func layoutRow(cursor, on bool, title, description string) string {
	mark, cur := "□", " "
	if on {
		mark = "■"
	}
	if cursor {
		cur = ">"
	}
	row := fmt.Sprintf("%s %s %s", cur, mark, title)
	if cursor {
		row = styleOK.Render(row)
	}
	return row + "  " + styleDim.Render(description)
}

type dashboardSlot struct {
	id     string
	height int
}

// dashboardSlots reserves space, frame rows included, for every block that
// fits. Extra space expands the banner, the summaries and the connections;
// the proxy list uses the remaining rows.
func (m *Model) dashboardSlots(w, h int) []dashboardSlot {
	var slots []dashboardSlot
	index := -1
	room := h
	for _, b := range m.dashboardLayout {
		if !b.Enabled {
			continue
		}
		index++
		if index < m.dashboardOffset {
			continue
		}
		minimum := 1
		for _, spec := range dashboardBlocks {
			if spec.id == b.ID {
				minimum = spec.minHeight
				break
			}
		}
		if len(slots) > 0 && room < minimum {
			break
		}
		height := min(room, minimum)
		slots = append(slots, dashboardSlot{b.ID, height})
		room -= height
	}

	for _, id := range []string{layoutTitle, layoutStatus, layoutConnections, layoutProxies} {
		for i := range slots {
			if slots[i].id != id {
				continue
			}
			want := slots[i].height
			switch id {
			case layoutStatus:
				want = 2 + len(m.statusSummaryLines(w-4))
			case layoutTitle:
				// The wordmark is a luxury: on short terminals the single-line
				// title keeps the proxy list on screen.
				if h >= 26 && w-4 >= ansi.StringWidth(asciiBanner[0]) && room >= len(asciiBanner)-1 {
					want = len(asciiBanner) + 2
				}
			case layoutConnections:
				if !m.coreStopped() {
					want = 2 + min(5, len(m.connections))
				}
			case layoutProxies:
				want += room
			}
			grow := min(room, max(0, want-slots[i].height))
			slots[i].height += grow
			room -= grow
			break
		}
	}
	return slots
}

const proxySlotMin = 4 // frame and one two-line card

func (m *Model) moveDashboard(d int) {
	last := -1
	for _, b := range m.dashboardLayout {
		if b.Enabled {
			last++
		}
	}
	m.dashboardOffset = clamp(m.dashboardOffset+d, 0, last)
}

// focusDashboardProxies returns false on the first key if the list was off
// screen: reveal it before allowing an action on a node.
func (m *Model) focusDashboardProxies() bool {
	if !m.dashboardEnabled(layoutProxies) {
		return false
	}
	w, h := max(m.width, 20), max(m.height, 6)
	_, _, bodyH := m.screenChrome(w, h)
	for _, slot := range m.dashboardSlots(w, bodyH) {
		if slot.id == layoutProxies {
			return slot.height >= proxySlotMin
		}
	}
	index := 0
	for _, b := range m.dashboardLayout {
		if b.ID == layoutProxies {
			m.dashboardOffset = index
			break
		}
		if b.Enabled {
			index++
		}
	}
	return false
}

// asciiBanner is the FORKBOX wordmark, the ansi_regular FIGlet font: solid
// blocks like the opencode header, straight corners everywhere. Rows are
// padded to one width: FIGlet trims trailing spaces per glyph.
var asciiBanner = func() []string {
	raw := []string{
		"███████  ██████  ██████  ██   ██ ██████   ██████  ██   ██",
		"██      ██    ██ ██   ██ ██  ██  ██   ██ ██    ██  ██ ██",
		"█████   ██    ██ ██████  █████   ██████  ██    ██   ███",
		"██      ██    ██ ██   ██ ██  ██  ██   ██ ██    ██  ██ ██",
		"██       ██████  ██   ██ ██   ██ ██████   ██████  ██   ██",
	}
	w := 0
	for _, l := range raw {
		w = max(w, ansi.StringWidth(l))
	}
	out := make([]string, len(raw))
	for i, l := range raw {
		out[i] = padWidth(l, w)
	}
	return out
}()

// statusContent stacks the enabled dashboard blocks, each in its own frame
// of the full body width w; the heights come from dashboardSlots.
func (m *Model) statusContent(w, h int) []string {
	inner := max(w-4, 1)
	var lines []string
	for _, slot := range m.dashboardSlots(w, h) {
		var title string
		var panel []string
		switch slot.id {
		case layoutStatus:
			title = "Connection status"
			panel = m.statusSummaryLines(inner)
		case layoutTitle:
			panel = []string{styleTitle.Render("FORKBOX")}
			if slot.height >= len(asciiBanner)+2 {
				panel = splitLines(styleTitle.Render(strings.Join(asciiBanner, "\n")))
			}
		case layoutProxies:
			title = fmt.Sprintf("Proxies · %d", len(m.nodeIndex))
			if len(m.nodeIndex) == 0 {
				panel = []string{styleDim.Render("No proxy nodes.")}
			} else {
				panel = m.proxyListLines(inner, slot.height-2)
			}
		case layoutTraffic:
			title = "Live traffic"
			panel = m.liveTrafficLines(inner)
		case layoutConnections:
			title, panel = m.dashboardConnections()
		}
		lines = append(lines, splitLines(renderBox(title, w, slot.height, panel))...)
	}
	if len(lines) == 0 {
		return []string{styleDim.Render("No blocks enabled. Open Settings → Layout to enable them.")}
	}
	return lines
}

// dashboardConnections returns the frame title, with the live count, and
// the busiest hosts of the active connections.
func (m *Model) dashboardConnections() (string, []string) {
	if m.coreStopped() || len(m.connections) == 0 {
		return "Active connections", []string{styleDim.Render("No active connections.")}
	}
	type hostTraffic struct {
		host  string
		bytes int64
	}
	totals := map[string]int64{}
	for _, c := range m.connections {
		totals[orDash(c.Host)] += c.Upload + c.Download
	}
	hosts := make([]hostTraffic, 0, len(totals))
	for host, total := range totals {
		hosts = append(hosts, hostTraffic{host, total})
	}
	sort.Slice(hosts, func(i, j int) bool {
		if hosts[i].bytes != hosts[j].bytes {
			return hosts[i].bytes > hosts[j].bytes
		}
		return hosts[i].host < hosts[j].host
	})
	lines := make([]string, 0, min(5, len(hosts)))
	for _, host := range hosts[:min(5, len(hosts))] {
		lines = append(lines, "  "+styleValue.Render(host.host)+"  "+formatBytes(host.bytes))
	}
	return fmt.Sprintf("Active connections · %d", len(m.connections)), lines
}
