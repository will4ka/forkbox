package tui

// keyHint is one entry of the action bar and of the help screen: the key as
// it is typed and what it does.
type keyHint struct {
	Key   string
	Label string
}

// The action bar and the help screen are rendered from these tables, and
// keys.go handles exactly these keys: a listed key must never be a no-op, and
// an unlisted key must not do anything.
var globalHints = []keyHint{
	{"1-7", "Tab"},
	{"[ ]", "Prev/next tab"},
	{"?", "Help"},
	{",", "Settings"},
	{"q", "Quit"},
}

// tabHints are the keys of one screen; esc closes a dialog or goes back.
var tabHints = map[int][]keyHint{
	tabStatus: {
		{"↑/↓", "Select"}, {"enter", "Use proxy"}, {"b", "Balancer"},
		{"t", "Test node"}, {"T", "Test all"}, {"/", "Filter"}, {"o", "Sort"},
		{"n", "Add source"}, {"x", "Delete node"}, {"space", "Connect"},
		{"A", "Apply & restart"}, {"r", "Restart core"}, {"e", "Settings"}, {"g", "Groups"},
	},
	tabGroups:        {{"↑/↓", "Select"}, {"enter", "Open group"}},
	tabProfiles:      {{"↑/↓", "Select"}, {"enter", "Activate"}, {"n", "New"}, {"e", "Edit"}, {"c", "Clone"}, {"x", "Delete"}},
	tabSubscriptions: {{"↑/↓", "Select"}, {"n", "Add source"}, {"r", "Update"}, {"x", "Remove"}},
	tabCores:         {{"↑/↓", "Select"}, {"enter", "Use for profile"}, {"i", "Install"}, {"r", "Update"}, {"x", "Remove version"}, {"d", "Default for new profiles"}},
	tabLogs:          {{"↑/↓", "Scroll"}, {"l", "Source"}, {"/", "Search"}, {"f", "Follow"}, {"g", "Top"}, {"G", "Bottom"}},
	tabConnections:   {{"↑/↓", "Select"}, {"x", "Close"}},
	tabRouting: {
		{"←/→", "Pane"}, {"↑/↓", "Select"}, {"n", "Add rule"}, {"enter", "Edit"},
		{"d", "Delete"}, {"J/K", "Move rule"}, {"f", "Cycle final"}, {"s", "Save profile"},
		{"/", "Search"}, {"r", "Update rule-sets"}, {"D", "Geo pane"}, {"R", "Reload"},
	},
}

// groupDetailHints are the keys inside an opened group.
var groupDetailHints = []keyHint{{"↑/↓", "Select"}, {"enter", "Use node"}, {"esc", "Back"}}
