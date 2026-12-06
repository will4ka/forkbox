package tui

import (
	"net/url"
	"strings"

	"forklient/internal/subscription"
)

// sourceKind is what a pasted line of user input turned out to be.
type sourceKind int

const (
	sourceNone     sourceKind = iota // unparseable line
	sourceNodeLink                   // a share link of one node
	sourceSubURL                     // a subscription URL
	sourceSubBody                    // an inline subscription body (base64 or links)
)

// classifiedSource is one resolved piece of pasted input.
type classifiedSource struct {
	kind sourceKind
	text string            // the link or URL as typed
	node subscription.Node // for sourceNodeLink
}

// classifyInput splits pasted text into nodes and subscription URLs the way
// the launcher does: every non-empty line is judged on its own, so links,
// subscription URLs and a whole base64 subscription can be pasted together.
// An http(s) line is a node only when it carries node-only parts (user@host or
// host:port with no path); a bare URL is a subscription.
func classifyInput(input string) (nodes []subscription.Node, subs []string, skipped int) {
	// A pasted wg-quick config is multi-line, so it is carved out before the
	// per-line pass; the rest may still carry links next to the conf. The
	// editor drops the cursor at the end of what was typed before, so a
	// config pasted after a link starts mid-line: give it its own line.
	input = separateWGConf(input)
	for _, block := range subscription.WGConfBlocks(input) {
		n, err := subscription.ParseWGConf(block)
		if err != nil {
			skipped++
			continue
		}
		nodes = append(nodes, n)
	}
	input = subscription.StripWGConfBlocks(input)
	for _, raw := range strings.Split(input, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		switch c := classifyLine(line); c.kind {
		case sourceNodeLink:
			nodes = append(nodes, c.node)
		case sourceSubURL:
			subs = append(subs, c.text)
		case sourceSubBody:
			got, _, err := subscription.ParseBody([]byte(line))
			if err != nil || len(got) == 0 {
				skipped++
				continue
			}
			nodes = append(nodes, got...)
		default:
			skipped++
		}
	}
	return nodes, subs, skipped
}

// separateWGConf starts every "[Interface]" on its own line: the editor
// drops a pasted config right after the text typed before it.
func separateWGConf(input string) string {
	const marker = "[Interface]"
	var b strings.Builder
	for {
		i := indexFold(input, marker)
		if i < 0 {
			b.WriteString(input)
			return b.String()
		}
		head := input[:i]
		b.WriteString(strings.TrimRight(head, " \t"))
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		input = input[i:]
		j := len(marker)
		b.WriteString(input[:j])
		input = input[j:]
	}
}

// indexFold is strings.Index for "[Interface]" in any letter case.
func indexFold(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if strings.EqualFold(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

// classifyLine judges one trimmed line.
func classifyLine(line string) classifiedSource {
	if strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://") {
		// http(s) is both a proxy scheme and the subscription prefix: a node
		// link has user@host or host:port, a subscription URL has a path or
		// query and no credentials.
		if isHTTPNodeLink(line) {
			if n, err := subscription.ParseLink(line); err == nil {
				return classifiedSource{kind: sourceNodeLink, node: n}
			}
		}
		return classifiedSource{kind: sourceSubURL, text: line}
	}
	if n, err := subscription.ParseLink(line); err == nil {
		return classifiedSource{kind: sourceNodeLink, node: n}
	}
	return classifiedSource{kind: sourceSubBody}
}

// isHTTPNodeLink reports whether an http(s) line is a proxy node rather than a
// subscription URL: user@host or host:port without a path.
func isHTTPNodeLink(line string) bool {
	u, err := url.Parse(line)
	if err != nil {
		return false
	}
	if u.User != nil && u.User.String() != "" {
		return true
	}
	return u.Path == "" || u.Path == "/"
}
