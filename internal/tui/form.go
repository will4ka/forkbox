package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Field kinds.
const (
	fText   = "text"   // multi-line text, edited with the text area
	fSelect = "select" // one of Options; enter, right or space cycles forward, left back
	fToggle = "toggle" // yes/no
	fAction = "action" // a button: enter runs OnEnter
	fInfo   = "info"   // a section title or a note; read-only, not focusable
)

// field is one row of a form.
type field struct {
	Kind    string
	Label   string
	Value   string // the text, or the selected option, or yes/no
	Options []string
	Note    string                 // dim text after the field
	OnEnter func(m *Model) tea.Cmd // fAction only
}

// form is a modal editor. The model owns the open one (m.form); the fields
// are plain data and Save decides what the values mean. Cancel on esc is
// optional; without it esc just closes the form.
type form struct {
	title  string
	fields []field
	cursor int // index of the focused field, -1 when nothing is focusable
	textIn textarea.Model
	// textIdle draws the unfocused text fields with their own stored value.
	textIdle textarea.Model
	errText  string
	Save     func(m *Model) tea.Cmd
	Cancel   func(m *Model) tea.Cmd
	// Reload refetches the document after a save conflict; the r key runs it
	// while canReload is set.
	Reload    func(m *Model) tea.Cmd
	canReload bool
	// Searchable forms (Settings) take '/' as a field filter: shown holds the
	// indices of the visible fields, nil when every field is shown, and the
	// field values stay in f.fields so a filter never loses an edit.
	searchable  bool
	searching   bool
	searchIn    textinput.Model
	searchQ     string
	shown       []int
	savedCursor int
}

func newForm(title string, fields []field) *form {
	f := &form{title: title, fields: fields, textIn: newTextArea(), textIdle: newTextArea(), searchIn: textinput.New()}
	f.textIn.Cursor.SetMode(cursor.CursorStatic) // a steady block, no blink phase in tests
	f.textIdle.Blur()
	f.searchIn.Placeholder = "filter fields"
	f.searchIn.Prompt = ""
	f.cursor = -1
	f.focus(0)
	return f
}

func (f *field) focusable() bool { return f.Kind != fInfo }

// focus moves the cursor to the first focusable field at or after i.
func (f *form) focus(i int) {
	for ; i < len(f.fields); i++ {
		if f.fields[i].focusable() {
			break
		}
	}
	if i >= len(f.fields) {
		f.cursor = -1
		return
	}
	f.cursor = i
	f.textIn.SetValue(f.fields[i].Value)
	if f.fields[i].Kind == fText {
		f.textIn.Focus()
	} else {
		f.textIn.Blur()
	}
}

// syncText stores the editor content in the focused text field.
func (f *form) syncText() {
	if f.cursor >= 0 && f.fields[f.cursor].Kind == fText {
		f.fields[f.cursor].Value = f.textIn.Value()
	}
}

// move steps by delta over the shown, focusable fields and stops at the ends.
func (f *form) move(delta int) {
	f.syncText()
	vis := f.shownFields()
	pos := -1
	for j, i := range vis {
		if i == f.cursor {
			pos = j
			break
		}
	}
	for j := pos + delta; j >= 0 && j < len(vis); j += delta {
		if f.fields[vis[j]].focusable() {
			f.focus(vis[j])
			return
		}
	}
}

// shownFields lists the indices of the fields the filter leaves visible, in
// form order; every field is visible without a filter.
func (f *form) shownFields() []int {
	if f.shown != nil {
		return f.shown
	}
	all := make([]int, len(f.fields))
	for i := range all {
		all[i] = i
	}
	return all
}

// startSearch opens the inline field filter and remembers the cursor so esc
// can return to the field that was selected before.
func (f *form) startSearch() {
	f.savedCursor = f.cursor
	f.searching = true
	f.searchIn.Focus()
}

// applyFilter narrows the shown fields to the ones whose label contains the
// query, case-insensitively, and puts the cursor on the first match.
func (f *form) applyFilter(q string) {
	f.syncText()
	f.searchQ = q
	q = lower(strings.TrimSpace(q))
	if q == "" {
		f.shown = nil
		if f.cursor < 0 || f.cursor >= len(f.fields) {
			f.focus(0)
		} else {
			f.focus(f.cursor)
		}
		return
	}
	shown := make([]int, 0, len(f.fields))
	for i := range f.fields {
		if f.fields[i].focusable() && contains(lower(f.fields[i].Label), q) {
			shown = append(shown, i)
		}
	}
	f.shown = shown
	if len(shown) == 0 {
		f.textIn.Blur()
		f.cursor = -1
		return
	}
	f.focus(shown[0])
}

// clearFilter shows every field again and returns the cursor to the field
// that was selected before the search started.
func (f *form) clearFilter() {
	f.syncText()
	f.shown = nil
	f.searchQ = ""
	f.searchIn.SetValue("")
	if f.savedCursor >= 0 && f.savedCursor < len(f.fields) {
		f.focus(f.savedCursor)
		return
	}
	f.focus(0)
}

// cycle moves the value of the focused select or toggle by delta.
func (f *form) cycle(delta int) {
	if f.cursor < 0 {
		return
	}
	fl := &f.fields[f.cursor]
	switch fl.Kind {
	case fSelect:
		if len(fl.Options) == 0 {
			return
		}
		i := 0
		for j, o := range fl.Options {
			if o == fl.Value {
				i = j
			}
		}
		i = (i + delta + len(fl.Options)) % len(fl.Options)
		fl.Value = fl.Options[i]
	case fToggle:
		if fl.Value == "yes" {
			fl.Value = "no"
		} else {
			fl.Value = "yes"
		}
	}
}

// value returns the value of the field with the given label.
func (f *form) value(label string) string {
	for _, fl := range f.fields {
		if fl.Label == label {
			return fl.Value
		}
	}
	return ""
}

// set writes the value of the field with the given label.
func (f *form) set(label, value string) {
	for i := range f.fields {
		if f.fields[i].Label == label {
			f.fields[i].Value = value
			if i == f.cursor && f.fields[i].Kind == fText {
				f.textIn.SetValue(value)
			}
		}
	}
}

// formUpdate handles a key while a form is open.
func (m *Model) formUpdate(msg tea.KeyMsg) tea.Cmd {
	f := m.form
	k := msg.String()
	// The field filter takes every key while it is open.
	if f.searching {
		switch k {
		case "enter":
			f.searching = false
			f.searchIn.Blur()
			return nil
		case "esc":
			f.searching = false
			f.searchIn.Blur()
			f.clearFilter()
			return nil
		}
		var cmd tea.Cmd
		f.searchIn, cmd = f.searchIn.Update(msg)
		f.applyFilter(f.searchIn.Value())
		return cmd
	}
	// Settings fields never hold a slash, so '/' filters the list instead of
	// reaching the editor.
	if f.searchable && k == "/" {
		f.startSearch()
		return nil
	}
	// Inside a text editor every key edits text except the form keys.
	if f.cursor >= 0 && f.fields[f.cursor].Kind == fText && k != "esc" && k != "ctrl+s" && k != "tab" && k != "shift+tab" {
		var cmd tea.Cmd
		f.textIn, cmd = f.textIn.Update(msg)
		return cmd
	}
	switch k {
	case "esc":
		f.syncText()
		if f.Cancel != nil {
			return f.Cancel(m)
		}
		m.form = nil
		return nil
	case "ctrl+s":
		f.syncText()
		if f.Save != nil {
			return f.Save(m)
		}
		return nil
	case "ctrl+r":
		if f.canReload && f.Reload != nil {
			return f.Reload(m)
		}
	case "up", "shift+tab":
		f.move(-1)
		return nil
	case "down", "tab", "enter":
		if k == "enter" && f.cursor >= 0 {
			fl := &f.fields[f.cursor]
			switch fl.Kind {
			case fSelect, fToggle:
				f.cycle(1)
				return nil
			case fAction:
				if fl.OnEnter != nil {
					return fl.OnEnter(m)
				}
			}
		}
		f.move(1)
		return nil
	case "left":
		if f.cursor >= 0 && f.fields[f.cursor].Kind == fSelect {
			f.cycle(-1)
		}
		return nil
	case "right", " ":
		if f.cursor >= 0 && (f.fields[f.cursor].Kind == fSelect || f.fields[f.cursor].Kind == fToggle) {
			f.cycle(1)
			return nil
		}
	}
	return nil
}

// textAreaHeight is the visible height of every text field, in lines.
const textAreaHeight = 3

// newTextArea builds the multi-line editor shared by all text fields: no
// line numbers, no cursor-line highlight, a plain block cursor.
func newTextArea() textarea.Model {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.Prompt = ""
	ta.SetHeight(textAreaHeight)
	ta.Cursor.Style = lipgloss.NewStyle()
	// The editor draws its own square border and knows its width under it.
	base := lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(styleFocused.GetForeground()).Padding(0, 1)
	ta.FocusedStyle.Base = base
	ta.BlurredStyle.Base = base.BorderForeground(styleDim.GetForeground())
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.BlurredStyle.CursorLine = lipgloss.NewStyle()
	ta.FocusedStyle.Text = lipgloss.NewStyle()
	ta.FocusedStyle.Placeholder = lipgloss.NewStyle()
	ta.FocusedStyle.EndOfBuffer = lipgloss.NewStyle()
	return ta
}

// formKey is formUpdate for a key name (the names KeyMsg.String() produces),
// for tests.
func (m *Model) formKey(k string) tea.Cmd {
	var msg tea.KeyMsg
	switch k {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		msg = tea.KeyMsg{Type: tea.KeyShiftTab}
	case "up", "down", "left", "right", "ctrl+s", " ":
		msg = tea.KeyMsg{Type: map[string]tea.KeyType{"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft,
			"right": tea.KeyRight, "ctrl+s": tea.KeyCtrlS, " ": tea.KeySpace}[k]}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	return m.formUpdate(msg)
}

const formWidth = 78

// formView renders the open form as a dialog; only the rows around the cursor
// are shown when the form is taller than the screen.
func (m *Model) formView(width int) string {
	f := m.form
	if f == nil {
		return ""
	}
	w := min(width, formWidth)
	order := f.shownFields()
	labelW := 0
	for _, i := range order {
		if f.fields[i].Kind != fText {
			labelW = max(labelW, ansi.StringWidth(f.fields[i].Label))
		}
	}
	labelW += 2

	// Each shown field becomes one or more screen lines; firstLine maps a
	// field to its first line so the window can keep the cursor inside.
	var lines []string
	firstLine := make([]int, len(f.fields))
	for i := range firstLine {
		firstLine[i] = -1
	}
	for _, i := range order {
		firstLine[i] = len(lines)
		for _, l := range strings.Split(f.row(i, w-6, labelW), "\n") {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		lines = []string{styleDim.Render("No field matches the filter.")}
	}
	// The window of lines: as many as fit, keeping the cursor inside.
	maxRows := max(4, m.height-9)
	if f.searching {
		maxRows--
	}
	start, end := 0, len(lines)
	if f.cursor >= 0 && firstLine[f.cursor] >= 0 {
		cur := firstLine[f.cursor]
		if cur >= maxRows {
			start = cur - maxRows/2
		}
	}
	if end-start > maxRows {
		end = start + maxRows
	}
	if start > 0 {
		start++
	}
	if end < len(lines) {
		end--
	}
	var rows []string
	if start > 0 {
		rows = append(rows, styleDim.Render("  ▲ more fields above"))
	}
	rows = append(rows, lines[start:end]...)
	if end < len(lines) {
		rows = append(rows, styleDim.Render("  ▼ more fields below"))
	}

	var b strings.Builder
	for _, l := range rows {
		// Editor rows are already exactly the dialog width and carry SGR
		// sequences; truncating them again miscounts wide runs.
		if s := ansi.Strip(l); !strings.Contains(s, "│") && !strings.HasPrefix(s, "┌") && !strings.HasPrefix(s, "└") {
			l = fitWidth(l, w-6)
		}
		b.WriteString(l)
		b.WriteString("\n")
	}
	b.WriteString("\n")
	if f.searching {
		b.WriteString("Search: " + f.searchIn.View() + "\n")
	} else if f.shown != nil {
		b.WriteString(styleDim.Render("Filter: "+f.searchQ+" · esc clears") + "\n")
	}
	b.WriteString(wrapHints(w-6, f.hints()))
	if f.errText != "" {
		b.WriteString("\n")
		b.WriteString(fitWidth(styleErr.Render("! "+f.errText), w-6))
	}
	return dialog(f.title, w, b.String())
}

var (
	formHints = []keyHint{{"tab", "Next field"}, {"enter", "New line"}, {"ctrl+s", "Save"}, {"esc", "Cancel"}}
	// choiceHints are for forms of selects, toggles and buttons only.
	choiceHints = []keyHint{{"up/down", "Field"}, {"enter", "Change"}, {"tab", "Next field"}, {"ctrl+s", "Save"}, {"esc", "Cancel"}}
)

// hints picks the key list matching the kinds of fields the form has.
func (f *form) hints() []keyHint {
	hints := choiceHints
	for i := range f.fields {
		if f.fields[i].Kind == fText {
			hints = formHints
			break
		}
	}
	if !f.searchable {
		return hints
	}
	out := append([]keyHint{}, hints...)
	return append(out, keyHint{"/", "Search"})
}

// row renders one field. The square marker shows the focused row; selects
// and toggles show their value between angle brackets to say that it cycles.
// A text field takes two rows: the label on its own line and the editor
// box below it, as wide as the dialog.
func (f *form) row(i, width, labelW int) string {
	fl := &f.fields[i]
	if fl.Kind == fText {
		return f.textRow(i, width)
	}
	if fl.Kind == fInfo {
		if fl.Value != "" {
			return styleFocused.Render(fl.Label + ": " + fl.Value)
		}
		return styleFocused.Render(fl.Label)
	}
	if fl.Kind == fAction {
		btn := "[ " + fl.Label + " ]"
		line := "  " + styleBold.Render(btn)
		if i == f.cursor {
			line = "■ " + styleFocused.Render(btn)
		}
		if fl.Note != "" {
			line += "  " + styleDim.Render(fl.Note)
		}
		return fitWidth(line, width)
	}
	val := "< " + fl.Value + " >"
	marker, label, valStyle := "  ", fl.Label, styleBold
	if i == f.cursor {
		mker, lbl := "■ ", styleFocused.Render(fl.Label)
		marker, label = mker, lbl
	}
	pad := strings.Repeat(" ", max(1, labelW-ansi.StringWidth(fl.Label)))
	line := marker + label + pad + valStyle.Render(val)
	if fl.Note != "" {
		line += "  " + styleDim.Render(fl.Note)
	}
	return fitWidth(line, width)
}

// textRow is the label line plus the editor box of a text field. The box is
// the dialog width; the editor inside keeps its own cursor.
func (f *form) textRow(i, width int) string {
	fl := &f.fields[i]
	marker, label := "  ", styleBold.Render(fl.Label)
	if i == f.cursor {
		marker, label = "■ ", styleFocused.Render(fl.Label)
	}
	if fl.Note != "" {
		label += "  " + styleDim.Render(fl.Note)
	}
	// width is the dialog body width; the box sits two cells in from it.
	ta := &f.textIn
	if i != f.cursor {
		f.textIdle.SetValue(fl.Value)
		ta = &f.textIdle
	}
	ta.SetHeight(textAreaHeight)
	ta.SetWidth(max(10, width-2))
	// shortcut: the editor viewport learns its line count only from View,
	// so after a long paste the scroll-to-cursor needs one settle pass.
	ta.View()
	*ta, _ = ta.Update(settleMsg{})
	return marker + label + "\n" + ta.View()
}

// settleMsg is a message the editor ignores; its update loop still
// repositions the viewport onto the cursor.
type settleMsg struct{}
