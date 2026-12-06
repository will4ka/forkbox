package tui

// layoutRunes maps the lower-case runes of the Russian ЙЦУКЕН layout to the US
// QWERTY key in the same physical position. Punctuation and digits keep their
// own meaning: only letters are translated.
const (
	layoutLower = "йцукенгшщзхъфывапролджэячсмитьбю"
	layoutUpper = "qwertyuiop[]asdfghjkl;'zxcvbnm,."
)

// layoutKeys is filled from the two rows, plus the Ukrainian letters that sit
// on keys the Russian layout also has.
var layoutKeys = func() map[rune]rune {
	lower := []rune(layoutLower)
	upper := []rune(layoutUpper)
	m := make(map[rune]rune, len(lower)*2+3)
	for i, r := range lower {
		m[r] = upper[i]
		m[toUpperRune(r)] = toUpperRune(upper[i])
	}
	m['і'] = 's'
	m['І'] = 'S'
	m['ї'] = ']'
	m['Ї'] = ']'
	m['є'] = '\''
	m['Є'] = '\''
	return m
}()

func toUpperRune(r rune) rune {
	if r >= 'a' && r <= 'z' {
		return r - 'a' + 'A'
	}
	if r >= 'а' && r <= 'я' {
		return r - 'а' + 'А'
	}
	if r >= 0x400 && r <= 0x42f {
		return r - 0x20
	}
	return r
}

// usKey translates a command key that a national keyboard layout produced back
// to the US QWERTY key in the same position, so the bindings work while the
// user types in Cyrillic. Only a single-rune key is translated; named keys
// (enter, esc, ctrl+s) pass through untouched. Text typed into inputs never
// reaches this function: the model maps keys for command dispatch only and
// hands the original message to the text fields.
func usKey(k string) string {
	r := []rune(k)
	if len(r) != 1 {
		return k
	}
	if u, ok := layoutKeys[r[0]]; ok {
		return string(u)
	}
	return k
}
