package tui

import (
	"strings"
	"unicode/utf8"
)

const firstIndicator = '\U0001F1E6'

func regionalIndicator(r rune) bool { return r >= firstIndicator && r < firstIndicator+26 }

// emoji reports picture characters that have no place in a terminal list:
// everything from the Misc Symbols and Dingbats blocks up, plus the joiners
// that glue emoji sequences together.
func emoji(r rune) bool {
	switch {
	case r == 0x200D || r == 0xFE0F || r == 0x20E3: // ZWJ, variation selector, keycap
		return true
	case r >= 0x2600 && r <= 0x27BF, r >= 0x2B00 && r <= 0x2BFF, r >= 0x1F000:
		return true
	}
	return false
}

// cleanName turns a node, group or tag name into terminal text: a flag emoji
// becomes its ISO code in brackets, every other emoji is dropped, and the
// remaining words are separated by single spaces.
func cleanName(name string) string {
	var out strings.Builder
	for rest := name; rest != ""; {
		r, n := utf8.DecodeRuneInString(rest)
		s, m := utf8.DecodeRuneInString(rest[n:])
		if regionalIndicator(r) && regionalIndicator(s) {
			out.WriteByte('[')
			out.WriteByte(byte('A' + r - firstIndicator))
			out.WriteByte(byte('A' + s - firstIndicator))
			out.WriteString("] ")
			rest = rest[n+m:]
			continue
		}
		if !emoji(r) {
			out.WriteRune(r)
		}
		rest = rest[n:]
	}
	return strings.Join(strings.Fields(out.String()), " ")
}
