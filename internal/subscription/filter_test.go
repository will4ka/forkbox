package subscription

import (
	"strings"
	"testing"
)

func names(nodes []Node) []string {
	out := make([]string, len(nodes))
	for i := range nodes {
		out[i] = nodes[i].Name
	}
	return out
}

func TestApplyFilter(t *testing.T) {
	nodes := []Node{{Name: "US Fast"}, {Name: "DE Fast"}, {Name: "US Slow"}, {Name: "JP Ad"}}
	got, err := ApplyFilter(nodes, []string{"^US"}, nil)
	if err != nil || strings.Join(names(got), ",") != "US Fast,US Slow" {
		t.Fatalf("include: %v %v", names(got), err)
	}
	got, err = ApplyFilter(nodes, nil, []string{"Ad$", "Slow"})
	if err != nil || strings.Join(names(got), ",") != "US Fast,DE Fast" {
		t.Fatalf("exclude: %v %v", names(got), err)
	}
	got, err = ApplyFilter(nodes, []string{"Fast"}, []string{"^DE"})
	if err != nil || strings.Join(names(got), ",") != "US Fast" {
		t.Fatalf("both: %v %v", names(got), err)
	}
	if _, err := ApplyFilter(nodes, []string{"["}, nil); err == nil {
		t.Fatal("expected invalid include regexp error")
	}
	if _, err := ApplyFilter(nodes, nil, []string{"("}); err == nil {
		t.Fatal("expected invalid exclude regexp error")
	}
}

func TestAssignTags(t *testing.T) {
	nodes := []Node{
		{Name: "US  Fast\nNode"},
		{Name: "US Fast Node"},
		{Name: "  "},
		{Name: "direct"},
		{Name: "\x01control"},
	}
	reserved := map[string]bool{"direct": true, "block": true}
	AssignTags(nodes, reserved)
	want := []string{"US Fast Node", "US Fast Node (2)", "node", "direct (2)", "control"}
	for i, w := range want {
		if nodes[i].Tag != w {
			t.Errorf("tag[%d] = %q, want %q", i, nodes[i].Tag, w)
		}
		if nodes[i].Outbound["tag"] != w {
			t.Errorf("outbound tag[%d] = %v, want %q", i, nodes[i].Outbound["tag"], w)
		}
		if !reserved[w] {
			t.Errorf("reserved missing %q", w)
		}
	}
	// A second pass over the same reserved registry must not reuse tags.
	again := []Node{{Name: "US Fast Node"}}
	AssignTags(again, reserved)
	if again[0].Tag != "US Fast Node (3)" {
		t.Fatalf("second pass tag = %q", again[0].Tag)
	}
}

func TestRedactURL(t *testing.T) {
	got := RedactURL("https://user:pass@sub.example.com:8443/api/v1?token=SECRETTOKEN")
	if strings.Contains(got, "pass") || strings.Contains(got, "SECRETTOKEN") || strings.Contains(got, "user") {
		t.Fatalf("redacted url leaks credentials: %q", got)
	}
	if got != "https://sub.example.com:8443/…" {
		t.Fatalf("redacted url = %q", got)
	}
	if got := RedactURL("://nope"); got != "<invalid url>" {
		t.Fatalf("invalid url redaction = %q", got)
	}
}
