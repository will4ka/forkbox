package tui

import (
	"github.com/charmbracelet/bubbles/table"
)

// nodeColumnSpec is one column of the nodes table: title, ideal width and the
// width below which the column becomes unreadable.
type nodeColumnSpec struct {
	Title string
	Width int
	Min   int
}

var nodeColumnSpecs = []nodeColumnSpec{
	{"Tag", 16, 8},
	{"Name", 18, 8},
	{"Protocol", 12, 6},
	{"Group", 14, 6},
	{"Delay", 9, 5},
	{"Alive", 5, 4},
	{"Selected", 8, 7},
}

// nodeColumns picks and sizes the columns that fit the current terminal.
// The second result is the indices of the kept columns in a full row.
func (m *Model) nodeColumns() ([]table.Column, []int) {
	avail := m.width - 6
	if avail < 20 {
		avail = 20
	}
	keep := []int{0, 1, 2, 3, 4, 5, 6}
	if avail < 58 {
		// Too narrow for protocol and group: keep the picking columns.
		keep = []int{0, 1, 4, 5, 6}
	}
	widths := make([]int, len(keep))
	for i, k := range keep {
		widths[i] = nodeColumnSpecs[k].Width
	}
	total := func() int {
		s := 2 * (len(widths) - 1)
		for _, x := range widths {
			s += x
		}
		return s
	}
	for total() > avail {
		idx := -1
		for i := range widths {
			if widths[i] > nodeColumnSpecs[keep[i]].Min && (idx < 0 || widths[i] > widths[idx]) {
				idx = i
			}
		}
		if idx < 0 {
			break
		}
		widths[idx]--
	}
	cols := make([]table.Column, len(keep))
	for i, k := range keep {
		cols[i] = table.Column{Title: nodeColumnSpecs[k].Title, Width: widths[i]}
	}
	return cols, keep
}

// rebuildNodeTable refreshes the bubbles table from the current rows.
func (m *Model) rebuildNodeTable() {
	cols, keep := m.nodeColumns()
	all := m.nodeRows()
	rows := make([]table.Row, 0, len(all))
	for _, r := range all {
		nr := make(table.Row, 0, len(keep))
		for _, i := range keep {
			if i < len(r) {
				nr = append(nr, r[i])
			} else {
				nr = append(nr, "")
			}
		}
		rows = append(rows, nr)
	}
	h := m.height - 14
	if h < 3 {
		h = 3
	}
	if h > len(rows) && len(rows) > 0 {
		h = len(rows)
	}
	t := table.New(
		table.WithColumns(cols),
		table.WithRows(rows),
		table.WithHeight(h),
		table.WithStyles(tableStyles()),
	)
	m.nodeTable = t
	m.clampCursors()
	m.nodeTable.SetCursor(m.cursorNodes)
}

func (m *Model) nodeRows() []table.Row {
	rows := make([]table.Row, 0, len(m.nodes))
	filter := ""
	if m.filtering || (m.filterIn.Value() != "" && !m.filtering) {
		filter = lower(m.filterIn.Value())
	}
	for _, n := range m.nodes {
		if filter != "" && !contains(lower(n.Tag), filter) && !contains(lower(n.Name), filter) {
			continue
		}
		alive := "no"
		if n.Alive {
			alive = "yes"
		}
		sel := ""
		if n.Selected {
			sel = "■"
		}
		rows = append(rows, table.Row{n.Tag, n.Name, n.Protocol, n.Group, delayText(n.Delay), alive, sel})
	}
	return rows
}
