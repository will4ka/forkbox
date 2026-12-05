package singbox

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCheckWithRealCore validates every lx and upstream golden config with the
// real binaries. It is skipped unless the core paths are provided:
//
//	SINGBOX_BIN=<sing-box-lx> SINGBOX_UPSTREAM_BIN=<sing-box> go test ./internal/core/singbox/
func TestCheckWithRealCore(t *testing.T) {
	bins := map[string]string{
		CoreLX:       os.Getenv("SINGBOX_BIN"),
		CoreUpstream: os.Getenv("SINGBOX_UPSTREAM_BIN"),
		CoreHiddify:  os.Getenv("SINGBOX_HIDDIFY_BIN"),
	}
	if bins[CoreLX] == "" && bins[CoreUpstream] == "" && bins[CoreHiddify] == "" {
		t.Skip("SINGBOX_BIN, SINGBOX_UPSTREAM_BIN and SINGBOX_HIDDIFY_BIN are not set")
	}
	for _, c := range goldenCases() {
		bin := bins[c.core]
		if bin == "" {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			cfgPath, err := materializeRuleSets(t, bin, goldenName(c, ".json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := adapterByName(t, c.core).Check(bin, cfgPath); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// materializeRuleSets rewrites the golden config into a temp file whose local
// rule-set paths point to real .srs files compiled by the same binary. The
// renderer is not involved: only the checked paths differ from the golden.
func materializeRuleSets(t *testing.T, bin, cfgPath string) (string, error) {
	t.Helper()
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return "", err
	}
	if !strings.Contains(string(raw), testRuleSets) {
		return cfgPath, nil
	}
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "source.json")
	src := `{"version":1,"rules":[{"domain_suffix":["example.invalid"]}]}`
	if err := os.WriteFile(srcPath, []byte(src), 0o644); err != nil {
		return "", err
	}
	var doc struct {
		Route struct {
			RuleSet []struct {
				Path string `json:"path"`
			} `json:"rule_set"`
		} `json:"route"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", err
	}
	for _, rs := range doc.Route.RuleSet {
		name := filepath.Base(rs.Path)
		cmd := exec.Command(bin, "rule-set", "compile", "--output", filepath.Join(dir, name), srcPath)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("rule-set compile %s: %v: %s", name, err, strings.TrimSpace(string(out)))
		}
	}
	out := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(out, []byte(strings.ReplaceAll(string(raw), testRuleSets, dir)), 0o644); err != nil {
		return "", err
	}
	return out, nil
}
