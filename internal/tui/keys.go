package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"forklient/internal/api"
)

// handleKey dispatches a key that is not consumed by a text input.
func (m *Model) handleKey(k string) tea.Cmd {
	if m.confirm != nil {
		return m.handleConfirm(k)
	}
	if m.groupDetail {
		return m.handleGroupDetail(k)
	}

	switch k {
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

	if len(k) == 1 && k[0] >= '1' && k[0] <= '7' {
		n := int(k[0] - '1')
		if m.tab == tabLogs && n < 4 {
			m.setLogSource(n)
			return nil
		}
		return m.setTab(n)
	}

	switch m.tab {
	case tabStatus:
		return m.handleStatusKeys(k)
	case tabNodes:
		return m.handleNodeKeys(k)
	case tabGroups:
		return m.handleGroupKeys(k)
	case tabProfiles:
		return m.handleProfileKeys(k)
	case tabCores:
		return m.handleCoreKeys(k)
	case tabLogs:
		return m.handleLogKeys(k)
	case tabConnections:
		return m.handleConnectionKeys(k)
	}
	return nil
}

func (m *Model) setTab(n int) tea.Cmd {
	m.tab = n
	m.confirm = nil
	m.groupDetail = false
	switch n {
	case tabNodes:
		// The nodes event is only published on change: pull the list on entry.
		return m.cmdNodes()
	case tabGroups:
		return m.cmdGroups()
	case tabLogs:
		m.refreshLogs()
		return m.cmdLogs()
	case tabConnections:
		return m.cmdConnections()
	case tabSubscriptions:
		return m.cmdSubs()
	case tabCores:
		return m.cmdCores()
	case tabProfiles:
		return m.cmdProfiles()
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

func (m *Model) handleStatusKeys(k string) tea.Cmd {
	switch k {
	case "a", "A":
		m.confirm = &confirmState{kind: "apply", text: "Применить конфигурацию и перезапустить VPN?"}
	case "s", "S":
		return m.cmdDown()
	case "r", "R":
		return m.cmdRestart()
	case "u", "U":
		return func() tea.Msg {
			v, err := m.api.Up(m.ctx)
			return apiMsg{"up", v, err}
		}
	}
	return nil
}

func (m *Model) handleNodeKeys(k string) tea.Cmd {
	switch k {
	case "j", "down":
		m.cursorNodes = clamp(m.cursorNodes+1, 0, len(m.nodeRows())-1)
		m.nodeTable.SetCursor(m.cursorNodes)
	case "k", "up":
		m.cursorNodes = clamp(m.cursorNodes-1, 0, len(m.nodeRows())-1)
		m.nodeTable.SetCursor(m.cursorNodes)
	case "/":
		m.filtering = true
		m.filterIn.Focus()
	case "s":
		m.sortByDelay = !m.sortByDelay
		if m.sortByDelay {
			m.sortNodes()
		}
		m.rebuildNodeTable()
	case "t":
		if n, ok := m.selectedNode(); ok {
			return m.cmdTest([]string{n.Tag})
		}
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
	}
	return nil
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
			name := m.profiles.Items[m.cursorProfiles].Name
			text := "Активировать профиль «" + name + "»?"
			if m.status.State == "running" || m.status.State == "degraded" {
				text += " VPN будет перезапущен."
			}
			m.confirm = &confirmState{kind: "activate", text: text, arg: name}
		}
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
	case "i", "I":
		return m.cmdInstall(c.Name)
	case "u", "U":
		return m.cmdUpdate(c.Name)
	case "d", "D":
		return m.cmdSetDefaultCore(c.Name)
	case "x", "X":
		version := c.Current
		if version == "" && len(c.Installed) > 0 {
			version = c.Installed[len(c.Installed)-1]
		}
		if version != "" {
			m.confirm = &confirmState{
				kind: "removecore",
				text: "Удалить версию " + version + " ядра «" + c.Name + "»?",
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
	case "x", "X":
		if len(m.connections) > 0 {
			c := m.connections[m.cursorConnections]
			m.confirm = &confirmState{
				kind: "closeconn",
				text: "Закрыть соединение к " + c.Host + "?",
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
		}
	case "n", "N", "esc":
		m.confirm = nil
	}
	return nil
}

// selectedNode returns the node under the nodes table cursor.
func (m *Model) selectedNode() (api.Node, bool) {
	vis := m.visibleNodes()
	if len(vis) == 0 {
		return api.Node{}, false
	}
	i := clamp(m.cursorNodes, 0, len(vis)-1)
	return vis[i], true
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
