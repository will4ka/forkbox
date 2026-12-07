package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// The colors fit a three-cell badge, not an exact depiction of each flag.
// "k" is a dark gray rather than black so the stripe stays visible on a dark
// terminal background.
var flagColors = map[byte]lipgloss.Color{
	'w': "15", 'b': "27", 'r': "196", 'y': "220", 'g': "34", 'k': "238", 'o': "208", 'c': "45",
}

// countryStripes approximates a flag as three vertical stripes; it backs the
// single-line badges used inside table cells.
var countryStripes = map[string]string{
	"AT": "rwr", "AU": "bwr", "BE": "kyr", "BG": "wgr", "BR": "gyb", "CA": "rwr",
	"CH": "rwr", "CN": "ryr", "CY": "wow", "CZ": "bwr", "DE": "kry", "DK": "rwr",
	"EE": "bkw", "ES": "ryr", "FI": "wbw", "FR": "bwr", "GB": "bwr", "GR": "bwb",
	"HK": "rwr", "HR": "rwb", "HU": "rwg", "IE": "gwo", "IL": "wbw", "IN": "owg",
	"IS": "brb", "IT": "gwr", "JP": "wrw", "KR": "wrb", "KZ": "cyc", "LT": "ygr",
	"LU": "rwc", "LV": "rwr", "MT": "wwr", "NL": "rwb", "NO": "rwb", "NZ": "brb",
	"PL": "wrw", "PT": "gry", "RO": "byr", "RS": "rbw", "RU": "wbr", "SE": "byb",
	"SG": "rww", "SI": "wbr", "SK": "wbr", "TR": "rwr", "TW": "bwr", "UA": "byy",
	"US": "rwb", "VN": "ryr",
}

// countryGrids draws the two most distinctive rows of a flag as a 3x2 block:
// horizontal stripes keep their orientation, Nordic crosses get a cross.
// Flags missing here fall back to the vertical stripes above.
var countryGrids = map[string][2][3]byte{
	"AT": {{'r', 'r', 'r'}, {'w', 'w', 'r'}},
	"AU": {{'b', 'b', 'r'}, {'b', 'b', 'b'}},
	"BR": {{'g', 'g', 'g'}, {'g', 'y', 'b'}},
	"CA": {{'r', 'w', 'r'}, {'r', 'w', 'r'}},
	"CH": {{'r', 'r', 'r'}, {'r', 'w', 'r'}},
	"CN": {{'y', 'r', 'r'}, {'r', 'r', 'r'}},
	"DE": {{'k', 'k', 'k'}, {'r', 'r', 'y'}},
	"DK": {{'r', 'w', 'r'}, {'w', 'w', 'w'}},
	"ES": {{'r', 'r', 'r'}, {'y', 'y', 'y'}},
	"FI": {{'w', 'b', 'w'}, {'b', 'b', 'b'}},
	"FR": {{'b', 'w', 'r'}, {'b', 'w', 'r'}},
	"GB": {{'b', 'w', 'r'}, {'r', 'w', 'b'}},
	"HU": {{'r', 'r', 'r'}, {'w', 'w', 'g'}},
	"IE": {{'g', 'w', 'o'}, {'g', 'w', 'o'}},
	"IN": {{'o', 'o', 'o'}, {'w', 'w', 'g'}},
	"IS": {{'b', 'w', 'b'}, {'w', 'r', 'w'}},
	"IT": {{'g', 'w', 'r'}, {'g', 'w', 'r'}},
	"JP": {{'w', 'w', 'w'}, {'w', 'r', 'w'}},
	"KR": {{'w', 'w', 'w'}, {'w', 'r', 'b'}},
	"NL": {{'r', 'r', 'r'}, {'w', 'w', 'b'}},
	"NO": {{'r', 'w', 'r'}, {'w', 'b', 'w'}},
	"PL": {{'w', 'w', 'w'}, {'r', 'r', 'r'}},
	"RO": {{'b', 'y', 'r'}, {'b', 'y', 'r'}},
	"RU": {{'w', 'w', 'w'}, {'b', 'b', 'r'}},
	"SE": {{'b', 'y', 'b'}, {'y', 'y', 'y'}},
	"SG": {{'r', 'r', 'r'}, {'w', 'w', 'w'}},
	"TR": {{'r', 'r', 'r'}, {'r', 'w', 'r'}},
	"UA": {{'b', 'b', 'b'}, {'y', 'y', 'y'}},
	"US": {{'b', 'r', 'r'}, {'w', 'r', 'w'}},
}

const firstIndicator = '\U0001F1E6'

func regionalIndicator(r rune) bool { return r >= firstIndicator && r < firstIndicator+26 }

// flagCodeOf extracts the ISO code of a leading flag emoji, if any.
func flagCodeOf(name string) (string, bool) {
	for rest := name; rest != ""; {
		r, n := utf8.DecodeRuneInString(rest)
		if !regionalIndicator(r) {
			if r == ' ' {
				rest = rest[n:]
				continue
			}
			return "", false
		}
		s, _ := utf8.DecodeRuneInString(rest[n:])
		if !regionalIndicator(s) {
			return "", false
		}
		code := []byte{byte('A' + r - firstIndicator), byte('A' + s - firstIndicator)}
		return string(code), true
	}
	return "", false
}

// flagBlock renders a flag as two 3-cell lines of colored blocks: the shape a
// two-row proxy card needs. Without color support the code stays readable:
// [CC] on the first line. ok is false for unknown countries.
func flagBlock(cc string) (string, string, bool) {
	var grid [2][3]byte
	if g, ok := countryGrids[cc]; ok {
		grid = g
	} else if s := countryStripes[cc]; s != "" {
		for i := range 3 {
			grid[0][i], grid[1][i] = s[i], s[i]
		}
	} else {
		return "", "", false
	}
	if lipgloss.ColorProfile() == termenv.Ascii {
		return styleDim.Render("[" + cc + "]"), "   ", true
	}
	line := func(row [3]byte) string {
		var b strings.Builder
		for _, c := range row {
			b.WriteString(lipgloss.NewStyle().Background(flagColors[c]).Render(" "))
		}
		return b.String()
	}
	return line(grid[0]), line(grid[1]), true
}

func displayName(name string) string { return renderName(name, countryBadge) }

func textName(name string) string {
	return renderName(name, func(code string) string { return "[" + code + "]" })
}

func renderName(name string, badge func(string) string) string {
	i := strings.IndexFunc(name, regionalIndicator)
	if i < 0 {
		return name
	}
	var out strings.Builder
	out.WriteString(name[:i])
	for rest := name[i:]; rest != ""; {
		r, n := utf8.DecodeRuneInString(rest)
		next := rest[n:]
		if !regionalIndicator(r) {
			out.WriteString(rest[:n])
			rest = next
			continue
		}
		s, m := utf8.DecodeRuneInString(next)
		if regionalIndicator(s) {
			code := [2]byte{byte('A' + r - firstIndicator), byte('A' + s - firstIndicator)}
			out.WriteString(badge(string(code[:])))
			rest = next[m:]
		} else {
			out.WriteByte(byte('A' + r - firstIndicator))
			rest = next
		}
	}
	return out.String()
}

func countryBadge(code string) string {
	if s := countryStripes[code]; s != "" {
		var b strings.Builder
		for i := range 3 {
			b.WriteString(lipgloss.NewStyle().Background(flagColors[s[i]]).Render(" "))
		}
		if b.String() != "   " { // The terminal supports color.
			return b.String()
		}
	}
	return styleDim.Render("[" + code + "]")
}
