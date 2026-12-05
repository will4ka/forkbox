package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"forklient/internal/api"
)

var (
	subsAddURL     string
	subsAddID      string
	subsAddRefresh string
	subsAddHWID    string
	subsAddFold    string
	subsAddInclude []string
	subsAddExclude []string
)

var subsCmd = &cobra.Command{
	Use:   "subs",
	Short: "Подписки активного профиля",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		subs, err := api.Get[[]api.SubscriptionInfo](ctx, newClient(), api.PathSubscriptions)
		if err != nil {
			return err
		}
		return emit(cmd, subs, renderSubs(subs))
	},
}

var subsAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Добавить подписку",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		info, err := api.Post[api.SubscriptionInfo](ctx, newClient(), api.PathSubscriptions, api.SubscriptionAdd{
			URL:           subsAddURL,
			ID:            subsAddID,
			Refresh:       subsAddRefresh,
			HWID:          subsAddHWID,
			Fold:          subsAddFold,
			FilterInclude: subsAddInclude,
			FilterExclude: subsAddExclude,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, info)
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "подписка %s добавлена, нод: %d\n", info.ID, info.NodeCount)
		return err
	},
}

var subsUpdateCmd = &cobra.Command{
	Use:   "update ID",
	Short: "Обновить подписку",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		info, err := api.Post[api.SubscriptionInfo](ctx, newClient(), fmt.Sprintf(api.PathSubUpdate, args[0]), nil)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, info)
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "подписка %s обновлена, нод: %d\n", info.ID, info.NodeCount)
		return err
	},
}

var subsRmCmd = &cobra.Command{
	Use:   "rm ID",
	Short: "Удалить подписку",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		if _, err := api.Delete[struct{}](ctx, newClient(), fmt.Sprintf(api.PathSubscription, args[0])); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "подписка %s удалена\n", args[0])
		return err
	},
}

func init() {
	subsAddCmd.Flags().StringVar(&subsAddURL, "url", "", "URL подписки")
	subsAddCmd.Flags().StringVar(&subsAddID, "id", "", "идентификатор (пусто — сгенерировать)")
	subsAddCmd.Flags().StringVar(&subsAddRefresh, "refresh", "", "интервал обновления, например 24h")
	subsAddCmd.Flags().StringVar(&subsAddHWID, "hwid", "", "X-Hwid: auto или строка")
	subsAddCmd.Flags().StringVar(&subsAddFold, "fold", "", "свернуть в группу: group или пусто")
	subsAddCmd.Flags().StringArrayVar(&subsAddInclude, "include", nil, "regex включения (повторяемый)")
	subsAddCmd.Flags().StringArrayVar(&subsAddExclude, "exclude", nil, "regex исключения (повторяемый)")
	_ = subsAddCmd.MarkFlagRequired("url")
	subsCmd.AddCommand(subsAddCmd, subsUpdateCmd, subsRmCmd)
}
