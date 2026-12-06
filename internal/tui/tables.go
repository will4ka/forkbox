package tui

import (
	"github.com/charmbracelet/bubbles/table"
)

// rebuildNodeTable refreshes the bubbles table from the current rows.
func (m *Model) rebuildNodeTable() {
	rows := m.nodeRows()
	h := m.height - 12
	if h < 3 {
		h = 3
	}
	if h > len(rows) && len(rows) > 0 {
		h = len(rows) + 1
	}
	cols := []table.Column{
		{Title: "TAG", Width: 16},
		{Title: "NAME", Width: 18},
		{Title: "PROTOCOL", Width: 10},
		{Title: "GROUP", Width: 14},
		{Title: "DELAY", Width: 10},
		{Title: "ALIVE", Width: 4},
		{Title: "SELECTED", Width: 7},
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
