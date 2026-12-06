package mihomo

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"forkbox/internal/core"
	"forkbox/internal/profile"
	"forkbox/internal/subscription"
)

const (
	testClash  = "127.0.0.1:2090"
	testSecret = "test-secret"
)

var goldenCases = []string{
	"default",
	"fastest",
	"failover",
	"round-robin",
	"sticky",
	"final-block",
	"geo",
	"protocols",
	"unsupported",
}

func casePath(name string) string {
	return filepath.Join("testdata", "case-"+name+".yaml")
}

func loadNodes(t *testing.T, file string) []subscription.Node {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read nodes: %v", err)
	}
	var doc struct {
		Nodes []subscription.Node `yaml:"test_nodes"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode nodes: %v", err)
	}
	return doc.Nodes
}

// renderCase renders one testdata case with the clash API enabled.
func renderCase(t *testing.T, name string) ([]byte, []string) {
	t.Helper()
	p, err := profile.Load(casePath(name))
	if err != nil {
		t.Fatalf("load profile: %v", err)
	}
	in := core.RenderInput{
		Profile:     p,
		Nodes:       loadNodes(t, casePath(name)),
		RunDir:      "/run/forkbox/cores/mihomo",
		RuleSetDir:  "/var/lib/forkbox/rule-sets",
		ClashListen: testClash,
		ClashSecret: testSecret,
	}
	cfg, warns, err := Adapters()[0].Render(in)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	return cfg, warns
}

func TestGoldenConfigs(t *testing.T) {
	update := os.Getenv("UPDATE_GOLDEN") != ""
	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			cfg, warns := renderCase(t, name)
			assertGolden(t, filepath.Join("testdata", "case-"+name+".mihomo.yaml"), cfg, update)
			var warnings string
			if len(warns) > 0 {
				warnings = strings.Join(warns, "\n") + "\n"
			}
			assertGolden(t, filepath.Join("testdata", "case-"+name+".warnings.txt"), []byte(warnings), update)
		})
	}
}

func assertGolden(t *testing.T, file string, got []byte, update bool) {
	t.Helper()
	if update {
		if err := os.WriteFile(file, got, 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read golden (run with UPDATE_GOLDEN=1): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s mismatch\n--- got ---\n%s\n--- want ---\n%s", file, got, want)
	}
}
