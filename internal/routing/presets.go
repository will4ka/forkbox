package routing

import "fmt"

// Preset is a named, ready-made rule template. A preset is never referenced
// by a profile: Materialize copies it into an explicit rule.
type Preset struct {
	Name          string
	Title         string
	DefaultTarget Target
	Rule          Rule
}

// Presets returns the preset library. The returned slice and its rules are
// fresh copies, so callers may modify them.
func Presets() []Preset {
	list := []Preset{
		{
			Name:          "private-ips",
			Title:         "Локальные сети",
			DefaultTarget: Direct,
			Rule:          Rule{IPIsPrivate: true},
		},
		{
			Name:          "ads",
			Title:         "Реклама",
			DefaultTarget: Block,
			Rule:          Rule{RuleSet: []string{"geosite-category-ads-all"}},
		},
		{
			Name:          "torrent",
			Title:         "Торренты",
			DefaultTarget: Block,
			Rule:          Rule{Protocol: []string{"bittorrent"}},
		},
		{
			Name:  "games",
			Title: "Игры",
			Rule:  Rule{RuleSet: []string{"geosite-category-games"}},
		},
		{
			Name:  "ai",
			Title: "ИИ-сервисы",
			Rule: Rule{RuleSet: []string{
				"geosite-openai", "geosite-anthropic", "geosite-google-gemini",
			}},
		},
		{
			Name:  "telegram",
			Title: "Telegram",
			Rule:  Rule{RuleSet: []string{"geosite-telegram", "geoip-telegram"}},
		},
		{
			Name:          "russia",
			Title:         "Россия",
			DefaultTarget: Direct,
			Rule:          Rule{Geo: &Geo{Code: "ru", Kinds: []string{"domains", "ips"}}},
		},
		{
			Name:          "china",
			Title:         "Китай",
			DefaultTarget: Direct,
			Rule:          Rule{Geo: &Geo{Code: "cn", Kinds: []string{"domains", "ips"}}},
		},
	}
	for i := range list {
		list[i].Rule = Clone(list[i].Rule)
	}
	return list
}

// Materialize returns a new rule from the named preset with the given target.
// An empty target falls back to the preset default; presets without a default
// require an explicit target.
func Materialize(preset string, target Target) (Rule, error) {
	var p *Preset
	for _, candidate := range Presets() {
		if candidate.Name == preset {
			p = &candidate
			break
		}
	}
	if p == nil {
		return Rule{}, fmt.Errorf("routing: unknown preset %q", preset)
	}
	if target == "" {
		target = p.DefaultTarget
	}
	if target == "" {
		return Rule{}, fmt.Errorf("routing: preset %q requires an explicit target", preset)
	}
	r := Clone(p.Rule)
	r.Target = target
	r.Preset = p.Name
	r.ID = NewID()
	return r, nil
}
