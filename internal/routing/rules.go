package routing

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// NewID returns a fresh rule id like "r-1a2b3c4d".
func NewID() string {
	var b [4]byte
	for i := 0; i < 8; i++ {
		if _, err := rand.Read(b[:]); err == nil {
			break
		}
	}
	return "r-" + hex.EncodeToString(b[:])
}

// EnsureIDs fills empty rule ids and replaces duplicate ones, keeping the
// first occurrence of an id. It returns a new slice; input rules are not
// modified.
func EnsureIDs(rules []Rule) []Rule {
	seen := make(map[string]bool, len(rules))
	out := make([]Rule, len(rules))
	for i, r := range rules {
		if r.ID == "" || seen[r.ID] {
			for {
				id := NewID()
				if !seen[id] {
					r.ID = id
					break
				}
			}
		}
		seen[r.ID] = true
		out[i] = r
	}
	return out
}

// Move shifts the rule with the given id by delta (-1 up, +1 down) and
// returns a new slice. Moving past either end is an error.
func Move(rules []Rule, id string, delta int) ([]Rule, error) {
	idx := -1
	for i, r := range rules {
		if r.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, fmt.Errorf("routing: rule %q not found", id)
	}
	to := idx + delta
	if to < 0 || to >= len(rules) {
		return nil, fmt.Errorf("routing: cannot move rule %q to %d", id, to)
	}
	out := make([]Rule, len(rules))
	copy(out, rules)
	out[idx], out[to] = out[to], out[idx]
	return out, nil
}

// Clone returns a deep copy of a rule.
func Clone(r Rule) Rule {
	out := r
	out.DomainSuffix = append([]string(nil), r.DomainSuffix...)
	out.DomainKeyword = append([]string(nil), r.DomainKeyword...)
	out.DomainRegex = append([]string(nil), r.DomainRegex...)
	out.IPCIDR = append([]string(nil), r.IPCIDR...)
	out.RuleSet = append([]string(nil), r.RuleSet...)
	out.Protocol = append([]string(nil), r.Protocol...)
	if r.Geo != nil {
		out.Geo = &Geo{Code: r.Geo.Code, Kinds: append([]string(nil), r.Geo.Kinds...)}
	}
	return out
}
