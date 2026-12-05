package subscription

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// TestLegacyParity compares the Go parser with the legacy python parser on
// the golden corpus, for the fields the legacy parser gets right.
func TestLegacyParity(t *testing.T) {
	files, err := filepath.Glob("testdata/legacy/in-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	if len(files) < 10 {
		t.Fatalf("need at least 10 inputs, got %d", len(files))
	}
	for i, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		nodes, _, err := ParseBody(data)
		if err != nil {
			t.Fatalf("%s: ParseBody: %v", path, err)
		}
		var golden []map[string]any
		gb, err := os.ReadFile(filepath.Join("testdata/legacy", "golden-"+itoa(i)+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(gb, &golden); err != nil {
			t.Fatal(err)
		}
		if len(nodes) != len(golden) {
			t.Fatalf("%s: got %d nodes, golden has %d", path, len(nodes), len(golden))
		}
		for j := range nodes {
			compareNode(t, path, nodes[j], golden[j])
		}
	}
}

func itoa(i int) string {
	return strconv.Itoa(i)
}

func compareNode(t *testing.T, path string, got Node, want map[string]any) {
	t.Helper()
	fail := func(field string, g, w any) {
		t.Errorf("%s node %q: %s = %v, golden %v", path, got.Name, field, g, w)
	}
	if tag, ok := want["tag"].(string); ok && tag != got.Name {
		fail("name", got.Name, tag)
	}
	if s, ok := want["server"].(string); ok && s != got.Outbound["server"] {
		fail("server", got.Outbound["server"], s)
	}
	if p, ok := want["server_port"].(float64); ok && int(p) != got.Outbound["server_port"] {
		fail("server_port", got.Outbound["server_port"], int(p))
	}
	for _, key := range []string{"uuid", "password", "method"} {
		if v, ok := want[key].(string); ok && v != got.Outbound[key] {
			fail(key, got.Outbound[key], v)
		}
	}
	if v, ok := want["security"].(string); ok && v != got.Outbound["security"] {
		fail("security", got.Outbound["security"], v)
	}
	if v, ok := want["alter_id"].(float64); ok && v != 0 {
		if got.Outbound["alter_id"] != int(v) {
			fail("alter_id", got.Outbound["alter_id"], int(v))
		}
	}
	if wt, ok := want["tls"].(map[string]any); ok {
		gt, _ := got.Outbound["tls"].(map[string]any)
		if gt == nil {
			fail("tls", nil, "present")
			return
		}
		if wt["enabled"] != gt["enabled"] {
			fail("tls.enabled", gt["enabled"], wt["enabled"])
		}
		if sn, ok := wt["server_name"].(string); ok && sn != gt["server_name"] {
			fail("tls.server_name", gt["server_name"], sn)
		}
	}
	if wtr, ok := want["transport"].(map[string]any); ok {
		gtr, _ := got.Outbound["transport"].(map[string]any)
		if gtr == nil {
			fail("transport", nil, "present")
			return
		}
		if wtr["type"] != gtr["type"] {
			fail("transport.type", gtr["type"], wtr["type"])
		}
		if p, ok := wtr["path"].(string); ok && p != gtr["path"] {
			fail("transport.path", gtr["path"], p)
		}
		if wh, ok := wtr["headers"].(map[string]any); ok {
			gh, _ := gtr["headers"].(map[string]any)
			if gh == nil || wh["Host"] != gh["Host"] {
				fail("transport.headers.Host", gh, wh["Host"])
			}
		}
	}
}

func TestLegacyGoldenFilesExist(t *testing.T) {
	files, _ := filepath.Glob("testdata/legacy/golden-*.json")
	if len(files) < 10 {
		t.Fatalf("expected committed golden files, got %d", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil || !strings.HasPrefix(strings.TrimSpace(string(b)), "[") {
			t.Fatalf("bad golden file %s", f)
		}
	}
}

func TestCompareHelpers(t *testing.T) {
	if !reflect.DeepEqual(csv("a, b,,c"), []string{"a", "b", "c"}) {
		t.Fatal("csv")
	}
	if decodeBase64Tolerant("!!!not base64!!!") != "!!!not base64!!!" {
		t.Fatal("tolerant decoder must return input on failure")
	}
}
