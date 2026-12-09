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
	{"1-4", "Tab"},
	{"[ ]", "Prev/next tab"},
	{"?", "Help"},
	{",", "Settings"},
	{"q", "Quit"},
}

var statusProxyHints = []keyHint{
	{"↑/↓", "Select"}, {"enter", "Use proxy"}, {"b", "Balancer"},
	{"t", "Test node"}, {"T", "Test all"}, {"/", "Filter"}, {"o", "Sort"}, {"x", "Delete node"},
}

// tabHints are the keys of one screen; esc closes a dialog or goes back.
var tabHints = map[int][]keyHint{
	tabStatus: append(statusProxyHints,
		keyHint{"PgUp/PgDn", "Blocks"}, keyHint{"n", "Add source"}, keyHint{"space", "Connect"},
		keyHint{"A", "Apply & restart"}, keyHint{"r", "Restart core"}, keyHint{"e", "Settings"}, keyHint{"g", "Groups"},
	),
	tabLogs:        {{"↑/↓", "Scroll"}, {"l", "Source"}, {"/", "Search"}, {"f", "Follow"}, {"g", "Top"}, {"G", "Bottom"}},
	tabConnections: {{"↑/↓", "Select"}, {"x", "Close"}},
	tabSettings:    {{"←/→", "Page"}, {"↑/↓", "Select"}},
}

// settingsHints are the page-specific keys of the Settings sub-pages; every
// page also carries the shared "←/→ Page" hint.
var settingsHints = map[int][]keyHint{
	settingsRouting: {
		{"↑/↓", "Select"}, {"1-2", "Pane"}, {"n", "Add rule"}, {"enter", "Edit"},
		{"d", "Delete"}, {"x", "Delete rule-set"}, {"J/K", "Move rule"}, {"f", "Cycle final"},
		{"/", "Search"}, {"r", "Update rule-sets"}, {"D", "Geo pane"}, {"R", "Reload"},
	},
	settingsProfile: {
		{"↑/↓", "Field"}, {"enter", "Edit"}, {"tab", "Next field"},
		{"ctrl+s", "Save"}, {"ctrl+r", "Reload"}, {"/", "Search"},
	},
	settingsSources:  {{"↑/↓", "Select"}, {"n", "Add source"}, {"r", "Update"}, {"space", "On / off"}, {"x", "Remove"}},
	settingsProfiles: {{"↑/↓", "Select"}, {"enter", "Activate"}, {"n", "New"}, {"e", "Edit"}, {"c", "Clone"}, {"x", "Delete"}},
	settingsCores:    {{"↑/↓", "Select"}, {"enter", "Use for profile"}, {"i", "Install"}, {"r", "Update"}, {"x", "Remove version"}, {"d", "Default"}},
	settingsGroups:   {{"↑/↓", "Select"}, {"enter", "Open group"}, {"+/-", "Tolerance ±25ms"}},
	settingsLayout:   {{"↑/↓", "Select"}, {"enter/space", "Toggle"}, {"J/K", "Move up/down"}}, // the last row is the action bar
}

// groupDetailHints are the keys inside an opened group.
var groupDetailHints = []keyHint{{"↑/↓", "Select"}, {"enter", "Use node"}, {"esc", "Back"}}
