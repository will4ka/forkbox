package singbox

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"forklient/internal/core"
	"forklient/internal/profile"
	"forklient/internal/subscription"
)

// Fixed render inputs of the golden runs. The profile contract keeps clash
// and cache paths out of the profile, so the test supplies them.
const (
	testClash    = "127.0.0.1:2090"
	testSecret   = "test-secret"
	testCache    = "/var/lib/forklient/cache/cache.db"
	testRuleSets = "/var/lib/forklient/rule-sets"
)

type goldenCase struct {
	name   string
	core   string
	clash  string
	secret string
	cache  string
}

func goldenCases() []goldenCase {
	withClash := func(name, coreName string) goldenCase {
		return goldenCase{name: name, core: coreName, clash: testClash, secret: testSecret, cache: testCache}
	}
	return []goldenCase{
		withClash("default-lx", CoreLX),
		withClash("fastest-upstream", CoreUpstream),
		withClash("balancer-rr-lx", CoreLX),
		withClash("sticky-lx", CoreLX),
		withClash("failover-lx", CoreLX),
		withClash("proxy-mode", CoreLX),
		withClash("hiddify-rr", CoreHiddify),
		withClash("hiddify-fastest", CoreHiddify),
		withClash("hiddify-sticky", CoreHiddify),
		withClash("final-block", CoreLX),
		withClash("geo-tld", CoreLX),
		withClash("folded-subscription", CoreLX),
		// A wireguard node goes to "endpoints", not "outbounds".
		withClash("wg-endpoint", CoreLX),
		{name: "clash-off", core: CoreLX},
	}
}

func adapterByName(t *testing.T, name string) core.Adapter {
	t.Helper()
	for _, ad := range Adapters() {
		if ad.Name() == name {
			return ad
		}
	}
	t.Fatalf("no adapter %q", name)
	return nil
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

func goldenName(c goldenCase, ext string) string {
	return filepath.Join("testdata", "case-"+c.name+"."+c.core+ext)
}

func TestGoldenConfigs(t *testing.T) {
	update := os.Getenv("UPDATE_GOLDEN") != ""
	for _, c := range goldenCases() {
		t.Run(c.name, func(t *testing.T) {
			p, err := profile.Load(casePath(c.name))
			if err != nil {
				t.Fatalf("load profile: %v", err)
			}
			in := core.RenderInput{
				Profile:     p,
				Nodes:       loadNodes(t, casePath(c.name)),
				RuleSetDir:  testRuleSets,
				ClashListen: c.clash,
				ClashSecret: c.secret,
				CacheFile:   c.cache,
			}
			cfg, warns, err := adapterByName(t, c.core).Render(in)
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			assertGolden(t, goldenName(c, ".json"), cfg, update)

			var warnings string
			if len(warns) > 0 {
				warnings = strings.Join(warns, "\n") + "\n"
			}
			assertGolden(t, goldenName(c, ".warnings.txt"), []byte(warnings), update)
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
