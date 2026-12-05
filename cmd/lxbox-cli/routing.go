package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"forklient/internal/api"
	"forklient/internal/profile"
	"forklient/internal/routing"
)

var (
	routingProfile string
	routingTarget  string

	routingGeoCode  string
	routingGeoKinds string

	routingDomSuffix  []string
	routingDomKeyword []string
	routingDomRegex   []string

	routingIPCIDR    []string
	routingIPPrivate bool

	routingMoveUp   bool
	routingMoveDown bool
)

var routingCmd = &cobra.Command{
	Use:   "routing",
	Short: "Правила маршрутизации профиля",
}

var routingListCmd = &cobra.Command{
	Use:   "list",
	Short: "Список правил",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		doc, p, err := loadProfile(ctx, routingProfile)
		if err != nil {
			return err
		}
		_ = doc
		return emit(cmd, p.Routing.Rules, renderRouting(p.Routing.Rules))
	},
}

// profilePath returns the API path of the active profile or the named one.
func profilePath(name string) string {
	if name == "" {
		return api.PathProfile
	}
	return fmt.Sprintf(api.PathProfileByName, name)
}

// loadProfile fetches a profile document and parses its YAML.
func loadProfile(ctx context.Context, name string) (api.ProfileDoc, *profile.Profile, error) {
	doc, err := api.Get[api.ProfileDoc](ctx, newClient(), profilePath(name))
	if err != nil {
		return doc, nil, err
	}
	p, err := profileOf(doc)
	if err != nil {
		return doc, nil, err
	}
	return doc, p, nil
}

// saveProfile writes a modified profile back with the document ETag.
func saveProfile(ctx context.Context, name string, doc api.ProfileDoc, p *profile.Profile) (api.ProfileDoc, error) {
	data, err := yaml.Marshal(p)
	if err != nil {
		return doc, fmt.Errorf("профиль: %w", err)
	}
	var out api.ProfileDoc
	err = rawDo(ctx, http.MethodPut, profilePath(name), data, "application/yaml",
		map[string]string{"If-Match": doc.ETag}, &out)
	return out, err
}

// mutateRules applies fn to the rules of the profile and saves it.
func mutateRules(cmd *cobra.Command, name string, fn func([]routing.Rule) ([]routing.Rule, string, error)) error {
	ctx, cancel := commandContext(cmd)
	defer cancel()
	doc, p, err := loadProfile(ctx, name)
	if err != nil {
		return err
	}
	rules, msg, err := fn(p.Routing.Rules)
	if err != nil {
		return err
	}
	p.Routing.Rules = rules
	out, err := saveProfile(ctx, name, doc, p)
	if err != nil {
		return err
	}
	if flagJSON {
		return printJSON(cmd, out)
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), msg)
	return err
}

// newRuleCmd builds a routing add subcommand around a rule constructor.
func newRuleCmd(use, short string, build func(args []string) (routing.Rule, error)) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := build(args)
			if err != nil {
				return err
			}
			r.ID = routing.NewID()
			if r.Target == "" {
				return errNoTarget
			}
			return mutateRules(cmd, routingProfile, func(rules []routing.Rule) ([]routing.Rule, string, error) {
				rules = append(rules, r)
				return rules, fmt.Sprintf("правило %s добавлено", r.ID), nil
			})
		},
	}
}

var errNoTarget = fmt.Errorf("укажите --target")

var routingAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Добавить правило",
}

var routingAddPresetCmd = newRuleCmd("preset NAME", "Правило из пресета", func(args []string) (routing.Rule, error) {
	if len(args) != 1 {
		return routing.Rule{}, fmt.Errorf("нужно имя пресета")
	}
	return routing.Materialize(args[0], routing.Target(routingTarget))
})

var routingAddGeoCmd = newRuleCmd("geo", "Правило по стране или категории", func(args []string) (routing.Rule, error) {
	if routingGeoCode == "" {
		return routing.Rule{}, fmt.Errorf("укажите --code")
	}
	kinds := parseCSV(routingGeoKinds)
	if len(kinds) == 0 {
		kinds = []string{"domains", "ips"}
	}
	return routing.Rule{Geo: &routing.Geo{Code: routingGeoCode, Kinds: kinds}, Target: routing.Target(routingTarget)}, nil
})

var routingAddDomainCmd = newRuleCmd("domain", "Правило по доменам", func(args []string) (routing.Rule, error) {
	if len(routingDomSuffix) == 0 && len(routingDomKeyword) == 0 && len(routingDomRegex) == 0 {
		return routing.Rule{}, fmt.Errorf("нужен хотя бы один матчер домена")
	}
	return routing.Rule{
		DomainSuffix:  routingDomSuffix,
		DomainKeyword: routingDomKeyword,
		DomainRegex:   routingDomRegex,
		Target:        routing.Target(routingTarget),
	}, nil
})

var routingAddIPCmd = newRuleCmd("ip", "Правило по IP", func(args []string) (routing.Rule, error) {
	if len(routingIPCIDR) == 0 && !routingIPPrivate {
		return routing.Rule{}, fmt.Errorf("нужен --cidr или --private")
	}
	return routing.Rule{IPCIDR: routingIPCIDR, IPIsPrivate: routingIPPrivate, Target: routing.Target(routingTarget)}, nil
})

var routingAddRuleSetCmd = newRuleCmd("rule-set ID", "Правило по локальному rule-set", func(args []string) (routing.Rule, error) {
	if len(args) != 1 {
		return routing.Rule{}, fmt.Errorf("нужен id rule-set")
	}
	return routing.Rule{RuleSet: []string{args[0]}, Target: routing.Target(routingTarget)}, nil
})

var routingMoveCmd = &cobra.Command{
	Use:   "move ID [ЧИСЛО]",
	Short: "Переместить правило",
	Args:  cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		delta := 0
		switch {
		case routingMoveUp && routingMoveDown:
			return fmt.Errorf("--up и --down взаимоисключающи")
		case routingMoveUp:
			delta = -1
		case routingMoveDown:
			delta = 1
		case len(args) == 2:
			n, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("смещение: %w", err)
			}
			delta = n
		default:
			return fmt.Errorf("укажите --up, --down или число")
		}
		return mutateRules(cmd, routingProfile, func(rules []routing.Rule) ([]routing.Rule, string, error) {
			moved, err := routing.Move(rules, args[0], delta)
			if err != nil {
				return nil, "", err
			}
			return moved, fmt.Sprintf("правило %s перемещено", args[0]), nil
		})
	},
}

var routingToggleCmd = &cobra.Command{
	Use:   "toggle ID",
	Short: "Включить или выключить правило",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return mutateRules(cmd, routingProfile, func(rules []routing.Rule) ([]routing.Rule, string, error) {
			for i := range rules {
				if rules[i].ID == args[0] {
					rules[i].Disabled = !rules[i].Disabled
					state := "включено"
					if rules[i].Disabled {
						state = "выключено"
					}
					return rules, fmt.Sprintf("правило %s %s", args[0], state), nil
				}
			}
			return nil, "", fmt.Errorf("правило %q не найдено", args[0])
		})
	},
}

var routingRmCmd = &cobra.Command{
	Use:   "rm ID",
	Short: "Удалить правило",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return mutateRules(cmd, routingProfile, func(rules []routing.Rule) ([]routing.Rule, string, error) {
			out := make([]routing.Rule, 0, len(rules))
			found := false
			for _, r := range rules {
				if r.ID == args[0] {
					found = true
					continue
				}
				out = append(out, r)
			}
			if !found {
				return nil, "", fmt.Errorf("правило %q не найдено", args[0])
			}
			return out, fmt.Sprintf("правило %s удалено", args[0]), nil
		})
	},
}

func init() {
	for _, c := range []*cobra.Command{
		routingListCmd, routingAddCmd, routingMoveCmd, routingToggleCmd, routingRmCmd,
	} {
		c.Flags().StringVar(&routingProfile, "profile", "", "имя профиля (пусто — активный)")
	}

	adds := []*cobra.Command{routingAddPresetCmd, routingAddGeoCmd, routingAddDomainCmd, routingAddIPCmd, routingAddRuleSetCmd}
	for _, c := range adds {
		c.Flags().StringVar(&routingTarget, "target", "", "цель: тег группы, direct или block")
		c.Flags().StringVar(&routingProfile, "profile", "", "имя профиля (пусто — активный)")
	}
	routingAddGeoCmd.Flags().StringVar(&routingGeoCode, "code", "", "код страны или id категории")
	routingAddGeoCmd.Flags().StringVar(&routingGeoKinds, "kinds", "domains,ips", "типы: domains,ips")
	routingAddDomainCmd.Flags().StringArrayVar(&routingDomSuffix, "suffix", nil, "суффикс домена (повторяемый)")
	routingAddDomainCmd.Flags().StringArrayVar(&routingDomKeyword, "keyword", nil, "подстрока домена (повторяемый)")
	routingAddDomainCmd.Flags().StringArrayVar(&routingDomRegex, "regex", nil, "regex домена (повторяемый)")
	routingAddIPCmd.Flags().StringArrayVar(&routingIPCIDR, "cidr", nil, "CIDR (повторяемый)")
	routingAddIPCmd.Flags().BoolVar(&routingIPPrivate, "private", false, "приватные и локальные адреса")

	routingMoveCmd.Flags().BoolVar(&routingMoveUp, "up", false, "на одну позицию выше")
	routingMoveCmd.Flags().BoolVar(&routingMoveDown, "down", false, "на одну позицию ниже")

	routingAddCmd.AddCommand(adds...)
	routingCmd.AddCommand(routingListCmd, routingAddCmd, routingMoveCmd, routingToggleCmd, routingRmCmd)
}
