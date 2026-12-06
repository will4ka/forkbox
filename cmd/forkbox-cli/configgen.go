package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"forkbox/internal/configgen"
	"forkbox/internal/core"
	"forkbox/internal/core/mihomo"
	"forkbox/internal/core/singbox"
	"forkbox/internal/paths"
	"forkbox/internal/profile"
	"forkbox/internal/subscription"
)

var (
	genProfile string
	genFile    string
	genCore    string
	genOut     string
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Офлайн-генерация конфига ядра",
}

var configGenCmd = &cobra.Command{
	Use:   "gen",
	Short: "Сгенерировать конфиг без демона",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := loadOfflineProfile()
		if err != nil {
			return err
		}
		subNodes := loadCachedNodes(cmd, p)
		adapter, err := pickAdapter(p)
		if err != nil {
			return err
		}
		opts := configgen.Options{
			Adapter:    adapter,
			RunDir:     paths.Default().CoreRunDir(p.Core),
			RuleSetDir: paths.Default().RuleSetsDir(),
			CacheFile:  filepath.Join(paths.Default().CacheDir(), "cache.db"),
		}
		res, err := configgen.Build(p, subNodes, opts)
		if err != nil {
			return err
		}
		for _, w := range res.Warnings {
			fmt.Fprintln(cmd.ErrOrStderr(), "предупреждение:", w)
		}
		warnMissingRuleSets(cmd, p)

		if genOut != "" {
			if err := os.WriteFile(genOut, res.Config, 0o600); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "конфиг записан в %s\n", genOut)
		} else {
			if _, err := cmd.OutOrStdout().Write(res.Config); err != nil {
				return err
			}
		}
		fmt.Fprintln(cmd.ErrOrStderr(), "предупреждение: конфиг содержит секреты (ключи и пароли нод), не публикуйте его")
		return nil
	},
}

// loadOfflineProfile loads the profile from --file (stdin for "-") or --profile.
func loadOfflineProfile() (*profile.Profile, error) {
	switch {
	case genFile == "-":
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return nil, err
		}
		return profile.Parse(data, "stdin", "stdin")
	case genFile != "":
		return profile.Load(genFile)
	case genProfile != "":
		return profile.Load(paths.Default().ProfileFile(genProfile))
	default:
		return nil, fmt.Errorf("укажите --profile или --file")
	}
}

// loadCachedNodes reads subscription bodies from the daemon cache.
func loadCachedNodes(cmd *cobra.Command, p *profile.Profile) map[string][]subscription.Node {
	out := make(map[string][]subscription.Node, len(p.Subscriptions))
	dir := paths.Default().CacheDir()
	for _, s := range p.Subscriptions {
		body, err := os.ReadFile(filepath.Join(dir, s.ID+".body"))
		if err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "предупреждение: подписка %s: нет кэша, ноды пропущены\n", s.ID)
			continue
		}
		nodes, warnings, err := subscription.ParseBody(body)
		if err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "предупреждение: подписка %s: %v\n", s.ID, err)
			continue
		}
		for _, w := range warnings {
			fmt.Fprintf(cmd.ErrOrStderr(), "предупреждение: подписка %s: %s\n", s.ID, w)
		}
		out[s.ID] = nodes
	}
	return out
}

// pickAdapter selects the core adapter by --core or the profile core.
func pickAdapter(p *profile.Profile) (core.Adapter, error) {
	name := p.Core
	if genCore != "" {
		name = genCore
	}
	for _, a := range singbox.Adapters() {
		if a.Name() == name {
			return a, nil
		}
	}
	for _, a := range mihomo.Adapters() {
		if a.Name() == name {
			return a, nil
		}
	}
	return nil, fmt.Errorf("ядро %q не найдено", name)
}

// warnMissingRuleSets warns about SRS files referenced by the profile but not
// installed.
func warnMissingRuleSets(cmd *cobra.Command, p *profile.Profile) {
	dir := paths.Default().RuleSetsDir()
	for _, id := range srsIDs(p) {
		if _, err := os.Stat(filepath.Join(dir, id+".srs")); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "предупреждение: rule-set %s не установлен\n", id)
		}
	}
}

// srsIDs lists the rule-set ids referenced by the profile routing rules.
func srsIDs(p *profile.Profile) []string {
	var ids []string
	seen := map[string]bool{}
	add := func(id string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	for _, r := range p.Routing.Rules {
		if r.Disabled {
			continue
		}
		for _, id := range r.RuleSet {
			add(id)
		}
		if r.Geo != nil {
			for _, kind := range r.Geo.Kinds {
				switch kind {
				case "domains":
					add("geosite-" + r.Geo.Code)
				case "ips":
					add("geoip-" + r.Geo.Code)
				}
			}
		}
	}
	return ids
}

func init() {
	configGenCmd.Flags().StringVar(&genProfile, "profile", "", "имя профиля из /etc/forkbox/profiles")
	configGenCmd.Flags().StringVar(&genFile, "file", "", "файл YAML (\"-\" — stdin)")
	configGenCmd.Flags().StringVar(&genCore, "core", "", "ядро (переопределяет профиль)")
	configGenCmd.Flags().StringVar(&genOut, "out", "", "записать конфиг в файл")
	configCmd.AddCommand(configGenCmd)
}
