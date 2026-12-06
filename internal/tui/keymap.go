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
	{"1-8", "Tab"},
	{"[ ]", "Prev/next tab"},
	{"?", "Help"},
	{",", "Settings"},
	{"q", "Quit"},
}

// tabHints are the keys of one screen; esc closes a dialog or goes back.
var tabHints = map[int][]keyHint{
	tabStatus: {
		{"a", "Apply & restart"}, {"u", "Connect"}, {"s", "Disconnect"},
		{"r", "Restart core"}, {"e", "Settings"},
	},
	tabNodes: {
		{"↑/↓", "Select"}, {"enter", "Use node"}, {"t", "Test node"}, {"T", "Test all"},
		{"/", "Filter"}, {"o", "Sort"}, {"a", "Add source"},
	},
	tabGroups:        {{"↑/↓", "Select"}, {"enter", "Open group"}},
	tabProfiles:      {{"↑/↓", "Select"}, {"enter", "Activate"}, {"n", "New"}, {"e", "Edit"}, {"c", "Clone"}, {"x", "Delete"}},
	tabSubscriptions: {{"↑/↓", "Select"}, {"a", "Add source"}, {"u", "Update"}, {"x", "Remove"}},
	tabCores:         {{"↑/↓", "Select"}, {"enter", "Use for profile"}, {"i", "Install"}, {"u", "Update"}, {"x", "Remove version"}, {"d", "Default for new profiles"}},
	tabLogs:          {{"↑/↓", "Scroll"}, {"l", "Source"}, {"/", "Search"}, {"f", "Follow"}, {"g", "Top"}, {"G", "Bottom"}},
	tabConnections:   {{"↑/↓", "Select"}, {"x", "Close"}},
}

// groupDetailHints are the keys inside an opened group.
var groupDetailHints = []keyHint{{"↑/↓", "Select"}, {"enter", "Use node"}, {"esc", "Back"}}
