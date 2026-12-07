package tui

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Palette of the interface.
var (
	colAccent = lipgloss.Color("39")
	colOK     = lipgloss.Color("42")
	colWarn   = lipgloss.Color("220")
	colErr    = lipgloss.Color("196")
	colDim    = lipgloss.Color("240")
	colTab    = lipgloss.Color("245")
	colOnTab  = lipgloss.Color("16")
)

// Styles. Design rule (kb/contracts.md): square corners only, so every border
// is lipgloss.NormalBorder() and every marker is a square.
var (
	styleTitle   = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	styleBold    = lipgloss.NewStyle().Bold(true)
	styleOK      = lipgloss.NewStyle().Foreground(colOK)
	styleWarn    = lipgloss.NewStyle().Foreground(colWarn)
	styleErr     = lipgloss.NewStyle().Foreground(colErr)
	styleDim     = lipgloss.NewStyle().Foreground(colDim)
	styleKey     = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	styleTab     = lipgloss.NewStyle().Foreground(colTab).Padding(0, 1)
	styleTabOn   = lipgloss.NewStyle().Bold(true).Foreground(colOnTab).Background(colAccent).Padding(0, 1)
	styleFocused = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	styleSection = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	styleValue   = lipgloss.NewStyle().Bold(true)
	styleFrame   = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(colDim)
	styleDialog  = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(colAccent)
)

// box draws a square frame of the total width w (borders included) with the
// title set into the top border. Body lines keep their own indentation.
func box(title string, w int, body string) string {
	if w < 8 {
		w = 8
	}
	return frame(styleFrame, title, w, 1, body)
}

// dialog is a box with an accent border and a two-column margin around the
// body: the look of a modal window.
func dialog(title string, w int, body string) string {
	if w < 12 {
		w = 12
	}
	return frame(styleDialog, title, w, 2, body)
}

// frame renders body inside the border of st; pad is the padding column count
// on each side. lipgloss counts the padding inside Width, so Width is the
// room inside the borders and the body gets pad less on each side.
func frame(st lipgloss.Style, title string, w, pad int, body string) string {
	inside := w - 2
	bodyW := inside - 2*pad
	out := st.Padding(0, pad).Width(inside).Render(fitWidth(body, bodyW))
	lines := strings.Split(out, "\n")
	if title != "" {
		lines[0] = insetTitle(lines[0], title)
	}
	return strings.Join(lines, "\n")
}

// insetTitle sets the title into the top border line: one dash is kept after
// the corner, then the title replaces as many dashes as it is wide.
func insetTitle(top, title string) string {
	const corner, dash = "┌", "─"
	r := []rune(top)
	at := -1
	for i, c := range r {
		if string(c) == corner {
			at = i
			break
		}
	}
	if at < 0 {
		return top
	}
	t := []rune(" " + title + " ")
	start := at + 2 // corner and the first dash
	end := start + len(t)
	if end > len(r)-2 { // the right corner and the color reset stay intact
		return top
	}
	return string(r[:start]) + string(t) + string(r[end:])
}

// fitWidth truncates every line to width cells.
func fitWidth(s string, width int) string {
	if width < 1 {
		width = 1
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, width, "")
	}
	return strings.Join(lines, "\n")
}

// padWidth right-pads every line with spaces to exactly width cells, so a
// redraw over a longer screen leaves no stale characters.
func padWidth(s string, width int) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if n := width - ansi.StringWidth(l); n > 0 {
			lines[i] = l + strings.Repeat(" ", n)
		}
	}
	return strings.Join(lines, "\n")
}

// hint renders one key hint: the key in square brackets, then its label.
func hint(k keyHint) string { return styleKey.Render("["+k.Key+"]") + " " + styleDim.Render(k.Label) }

// wrapHints lays the hints out left to right, four spaces apart, wrapping at
// width. The result is one or more lines.
func wrapHints(width int, hints []keyHint) string {
	var lines []string
	cur := ""
	for _, k := range hints {
		h := hint(k)
		if cur != "" && ansi.StringWidth(cur)+4+ansi.StringWidth(h) > width {
			lines = append(lines, cur)
			cur = h
			continue
		}
		if cur != "" {
			cur += "    "
		}
		cur += h
	}
	lines = append(lines, cur)
	return strings.Join(lines, "\n")
}

// tableStyles are the styles of every table: padded cells, an accent header.
func tableStyles() table.Styles {
	return table.Styles{
		Header:   lipgloss.NewStyle().Bold(true).Foreground(colAccent).Padding(0, 1),
		Cell:     lipgloss.NewStyle().Padding(0, 1),
		Selected: lipgloss.NewStyle().Bold(true).Foreground(colAccent),
	}
}

// stateLabel is the core state as a word and its color.
func stateLabel(state string) (string, lipgloss.Style) {
	switch state {
	case "running":
		return "Running", styleOK
	case "degraded":
		return "Degraded", styleWarn
	case "error":
		return "Error", styleErr
	case "starting":
		return "Starting", styleWarn
	case "stopping":
		return "Stopping", styleWarn
	default:
		return "Stopped", styleDim
	}
}

// stateBadge is the core state as a square marker plus an upper-case word.
func stateBadge(state string) string {
	label, st := stateLabel(state)
	return st.Render("■ " + strings.ToUpper(label))
}

// overlay centers the dialog box over the base screen. Base lines that the
// dialog covers are replaced; the rest stay visible.
var sgrRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

// dimBackground strips colours from the covered screen and makes it faint, so
// a dialog reads as the only live layer.
func dimBackground(base string) string {
	lines := strings.Split(base, "\n")
	for i, l := range lines {
		lines[i] = "\x1b[2m" + sgrRe.ReplaceAllString(l, "") + "\x1b[22m"
	}
	return strings.Join(lines, "\n")
}

func overlay(base, dlg string, width, height int) string {
	base = dimBackground(base)
	dlg = strings.TrimRight(dlg, "\n")
	dl := strings.Split(dlg, "\n")
	dh := len(dl)
	dw := 0
	for _, l := range dl {
		dw = max(dw, ansi.StringWidth(l))
	}
	left := max(0, (width-dw)/2)
	top := max(0, (height-dh)/2)
	bl := strings.Split(base, "\n")
	out := make([]string, 0, max(len(bl), top+dh))
	for i := 0; i < top && i < len(bl); i++ {
		out = append(out, bl[i])
	}
	for i, l := range dl {
		under := ""
		if top+i < len(bl) {
			under = bl[top+i]
		}
		out = append(out, ansi.Truncate(under, left, "")+l+ansi.Cut(under, left+dw, width))
	}
	for i := top + dh; i < len(bl); i++ {
		out = append(out, bl[i])
	}
	return strings.Join(out, "\n")
}
