package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

// The colors fit a three-cell badge, not an exact depiction of each flag.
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

var flagColors = map[byte]lipgloss.Color{
	'w': "15", 'b': "27", 'r': "196", 'y': "220", 'g': "34", 'k': "16", 'o': "208", 'c': "45",
}

const firstIndicator = '\U0001F1E6'

func regionalIndicator(r rune) bool { return r >= firstIndicator && r < firstIndicator+26 }

// displayName changes presentation only. Keep API tags and stored names intact.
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
	if stripes := countryStripes[code]; stripes != "" {
		var cells strings.Builder
		for i := range len(stripes) {
			cells.WriteString(lipgloss.NewStyle().Background(flagColors[stripes[i]]).Render(" "))
		}
		if cells.String() != "   " { // The terminal supports color.
			return cells.String()
		}
	}
	return styleDim.Render("[" + code + "]")
}
