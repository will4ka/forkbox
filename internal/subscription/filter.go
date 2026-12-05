package subscription

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// ApplyFilter drops nodes whose name matches any exclude pattern and, when
// include is non-empty, keeps only nodes matching at least one include pattern.
func ApplyFilter(nodes []Node, include, exclude []string) ([]Node, error) {
	inc, err := compileAll(include)
	if err != nil {
		return nil, err
	}
	exc, err := compileAll(exclude)
	if err != nil {
		return nil, err
	}
	out := make([]Node, 0, len(nodes))
	for _, n := range nodes {
		if len(inc) > 0 && !matchesAny(inc, n.Name) {
			continue
		}
		if matchesAny(exc, n.Name) {
			continue
		}
		out = append(out, n)
	}
	return out, nil
}

func compileAll(patterns []string) ([]*regexp.Regexp, error) {
	out := make([]*regexp.Regexp, 0, len(patterns))
	for _, p := range patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("subscription: invalid filter pattern %q: %v", p, err)
		}
		out = append(out, re)
	}
	return out, nil
}

func matchesAny(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

// sanitizeTag turns a display name into a tag-safe base: trimmed, whitespace
// collapsed, control characters removed, never empty.
func sanitizeTag(name string) string {
	var b strings.Builder
	for _, r := range name {
		if unicode.IsControl(r) {
			b.WriteRune(' ')
		} else {
			b.WriteRune(r)
		}
	}
	s := strings.Join(strings.Fields(b.String()), " ")
	if s == "" {
		return "node"
	}
	return s
}

// AssignTags sets a unique Tag on every node (and mirrors it into the
// outbound), avoiding reserved tags. Collisions get " (2)", " (3)" suffixes;
// assigned tags are recorded in reserved.
func AssignTags(nodes []Node, reserved map[string]bool) {
	used := make(map[string]bool, len(nodes))
	for i := range nodes {
		base := sanitizeTag(nodes[i].Name)
		tag := base
		for n := 2; reserved[tag] || used[tag]; n++ {
			tag = base + " (" + strconv.Itoa(n) + ")"
		}
		nodes[i].Tag = tag
		if nodes[i].Outbound == nil {
			nodes[i].Outbound = map[string]any{}
		}
		nodes[i].Outbound["tag"] = tag
		used[tag] = true
		if reserved != nil {
			reserved[tag] = true
		}
	}
}

// RedactURL reduces a subscription URL to scheme://host[:port]/… so tokens,
// paths and query parameters never reach logs.
func RedactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "<invalid url>"
	}
	return u.Scheme + "://" + u.Host + "/…"
}
