package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Field kinds.
const (
	fText   = "text"   // one line of text, edited with the text input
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
	// pasted holds a multi-line paste verbatim (a wg-quick config, a list
	// of links). The one-line editor shows only a placeholder for it.
	pasted string
}

// pastePlaceholder is what the one-line editor shows for a multi-line paste.
const pastePlaceholder = "[pasted text, see note]"

// pasteText stores a multi-line paste on the focused text field. Single-line
// pastes go through the editor as ordinary typing.
func (f *form) pasteText(text string) {
	if f.cursor < 0 || f.fields[f.cursor].Kind != fText || !strings.Contains(text, "\n") {
		return
	}
	fl := &f.fields[f.cursor]
	// A paste joins whatever was typed before it: links and a config can be
	// pasted into the same field one after another.
	existing := strings.TrimSpace(f.textIn.Value())
	if existing == pastePlaceholder {
		existing = ""
	}
	if fl.pasted == "" && existing != "" {
		fl.pasted = existing
	}
	fl.pasted = strings.TrimSpace(fl.pasted + "\n" + strings.TrimSpace(text))
	fl.Value = pastePlaceholder
	f.textIn.SetValue(pastePlaceholder)
	f.textIn.SetCursor(len(pastePlaceholder))
}

// form is a modal editor. The model owns the open one (m.form); the fields
// are plain data and Save decides what the values mean. Cancel on esc is
// optional; without it esc just closes the form.
type form struct {
	title   string
	fields  []field
	cursor  int // index of the focused field, -1 when nothing is focusable
	textIn  textinput.Model
	errText string
	Save    func(m *Model) tea.Cmd
	Cancel  func(m *Model) tea.Cmd
	// Reload refetches the document after a save conflict; the r key runs it
	// while canReload is set.
	Reload    func(m *Model) tea.Cmd
	canReload bool
}

func newForm(title string, fields []field) *form {
	f := &form{title: title, fields: fields, textIn: textinput.New()}
	f.textIn.Prompt = ""
	f.textIn.CharLimit = 0
	f.textIn.Cursor.SetMode(cursor.CursorStatic) // a steady block, no blink phase in tests
	f.textIn.Cursor.SetChar("█")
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
	if f.fields[i].Kind == fText && f.fields[i].pasted != "" {
		f.fields[i].Value = pastePlaceholder
		f.textIn.SetValue(pastePlaceholder)
	}
	if f.fields[i].Kind == fText {
		f.textIn.SetCursor(len(f.fields[i].Value))
		f.textIn.Focus()
	} else {
		f.textIn.Blur()
	}
}

// syncText stores the editor content in the focused text field. A field
// holding a multi-line paste keeps it unless the user edits the placeholder.
func (f *form) syncText() {
	if f.cursor >= 0 && f.fields[f.cursor].Kind == fText {
		v := f.textIn.Value()
		if v == pastePlaceholder {
			// keep fl.pasted
			f.fields[f.cursor].Value = pastePlaceholder
		} else {
			f.fields[f.cursor].pasted = ""
			f.fields[f.cursor].Value = v
		}
	}
}

// move steps by delta over the focusable fields and stops at the ends.
func (f *form) move(delta int) {
	f.syncText()
	for i := f.cursor + delta; i >= 0 && i < len(f.fields); i += delta {
		if f.fields[i].focusable() {
			f.focus(i)
			return
		}
	}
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
			if fl.pasted != "" {
				return fl.pasted
			}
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
	case "r":
		// r reloads the document after a conflict; it stays a normal typed
		// character everywhere else.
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
				return nil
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
	if f.cursor >= 0 && f.fields[f.cursor].Kind == fText {
		if msg.Paste {
			f.pasteText(string(msg.Runes))
			return nil
		}
		var cmd tea.Cmd
		f.textIn, cmd = f.textIn.Update(msg)
		return cmd
	}
	return nil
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
	labelW := 0
	for _, fl := range f.fields {
		labelW = max(labelW, ansi.StringWidth(fl.Label))
	}
	labelW += 2

	// One rendered row per field.
	rows := make([]string, len(f.fields))
	for i := range f.fields {
		rows[i] = f.row(i, w-6, labelW)
	}
	// The window of rows: as many as fit, keeping the cursor inside.
	maxRows := max(4, m.height-9)
	start := 0
	if f.cursor >= 0 && f.cursor >= maxRows {
		start = f.cursor - maxRows + 1
	}
	if start > 0 {
		rows[start-1] = styleDim.Render("  ▲ more fields above")
		start--
		maxRows--
	}
	end := min(len(rows), start+maxRows)
	if end < len(rows) {
		rows[end] = styleDim.Render("  ▼ more fields below")
		end++
	}
	body := strings.Join(rows[start:end], "\n")

	var b strings.Builder
	b.WriteString(body)
	b.WriteString("\n\n")
	b.WriteString(wrapHints(w-6, formHints))
	if f.errText != "" {
		b.WriteString("\n")
		b.WriteString(fitWidth(styleErr.Render("! "+f.errText), w-6))
	}
	return dialog(f.title, w, b.String())
}

var formHints = []keyHint{{"↑/↓", "Field"}, {"enter", "Change"}, {"ctrl+s", "Save"}, {"esc", "Cancel"}}

// row renders one field. The square marker shows the focused row; selects
// and toggles show their value between angle brackets to say that it cycles.
func (f *form) row(i, width, labelW int) string {
	fl := &f.fields[i]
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
	var val string
	switch fl.Kind {
	case fText:
		v := fl.Value
		if i == f.cursor {
			f.textIn.Width = 0  // the row is cut to its room below, not by the input
			v = f.textIn.View() // ends with the cursor: a reversed space, keep it
		}
		val = "[" + fitWidth(v, max(4, width-labelW-4)) + "]"
	case fSelect, fToggle:
		val = "< " + fl.Value + " >"
	}
	marker, label, valStyle := "  ", fl.Label, styleBold
	if i == f.cursor {
		marker, label = "■ ", styleFocused.Render(fl.Label)
	}
	pad := strings.Repeat(" ", max(1, labelW-ansi.StringWidth(fl.Label)))
	line := marker + label + pad + valStyle.Render(val)
	if fl.Note != "" {
		line += "  " + styleDim.Render(fl.Note)
	}
	return fitWidth(line, width)
}
