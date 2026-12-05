package routing

import "testing"

func findPreset(t *testing.T, name string) Preset {
	t.Helper()
	for _, p := range Presets() {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("preset %q not found", name)
	return Preset{}
}

func TestMaterializeCopies(t *testing.T) {
	original := findPreset(t, "ads")
	if original.DefaultTarget != Block {
		t.Fatalf("ads default target = %q", original.DefaultTarget)
	}
	r, err := Materialize("ads", "")
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	if r.Target != Block || r.Preset != "ads" || r.ID == "" {
		t.Errorf("materialized = %+v", r)
	}
	r.RuleSet[0] = "geosite-mutated"
	if got := findPreset(t, "ads").Rule.RuleSet[0]; got != "geosite-category-ads-all" {
		t.Errorf("preset was mutated: %q", got)
	}
	// Geo pointer must be deep-copied too.
	g, err := Materialize("russia", "")
	if err != nil {
		t.Fatal(err)
	}
	g.Geo.Kinds[0] = "mutated"
	if findPreset(t, "russia").Rule.Geo.Kinds[0] != "domains" {
		t.Error("geo kinds were shared with the preset")
	}
}

func TestMaterializeTargetRequired(t *testing.T) {
	if _, err := Materialize("games", ""); err == nil {
		t.Error("games without target should fail")
	}
	r, err := Materialize("games", "proxy")
	if err != nil {
		t.Fatalf("games with target: %v", err)
	}
	if r.Target != "proxy" {
		t.Errorf("target = %q", r.Target)
	}
	if _, err := Materialize("nope", Direct); err == nil {
		t.Error("unknown preset should fail")
	}
	r, err = Materialize("russia", "")
	if err != nil || r.Geo == nil || r.Geo.Code != "ru" {
		t.Fatalf("russia = %+v, %v", r, err)
	}
}

func TestPresetsSurface(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Presets() {
		if seen[p.Name] {
			t.Errorf("duplicate preset %q", p.Name)
		}
		seen[p.Name] = true
		if p.Title == "" {
			t.Errorf("preset %q has no title", p.Name)
		}
	}
	for _, name := range []string{"private-ips", "ads", "torrent", "games", "ai", "telegram", "russia", "china"} {
		if !seen[name] {
			t.Errorf("missing preset %q", name)
		}
	}
}

func TestEnsureIDs(t *testing.T) {
	rules := []Rule{
		{ID: "r-1", Target: Direct, IPIsPrivate: true},
		{Target: Direct, IPIsPrivate: true},
		{ID: "r-1", Target: Direct, IPIsPrivate: true},
	}
	out := EnsureIDs(rules)
	if out[0].ID != "r-1" {
		t.Errorf("first id changed: %q", out[0].ID)
	}
	for i, r := range out {
		if r.ID == "" {
			t.Errorf("rule %d has empty id", i)
		}
	}
	if out[2].ID == "r-1" || out[2].ID == out[1].ID {
		t.Errorf("duplicate not replaced: %q, %q", out[1].ID, out[2].ID)
	}
	if out[0].ID == out[2].ID {
		t.Error("ids still collide")
	}
	if rules[1].ID != "" {
		t.Error("EnsureIDs mutated its input")
	}
}

func TestMove(t *testing.T) {
	rules := []Rule{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	out, err := Move(rules, "b", -1)
	if err != nil {
		t.Fatal(err)
	}
	if out[0].ID != "b" || out[1].ID != "a" || out[2].ID != "c" {
		t.Errorf("move up = %v", out)
	}
	if rules[0].ID != "a" {
		t.Error("Move mutated its input")
	}
	out, err = Move(rules, "b", 1)
	if err != nil {
		t.Fatal(err)
	}
	if out[2].ID != "b" {
		t.Errorf("move down = %v", out)
	}
	if _, err := Move(rules, "a", -1); err == nil {
		t.Error("move past start should fail")
	}
	if _, err := Move(rules, "c", 1); err == nil {
		t.Error("move past end should fail")
	}
	if _, err := Move(rules, "zz", 1); err == nil {
		t.Error("unknown id should fail")
	}
}
