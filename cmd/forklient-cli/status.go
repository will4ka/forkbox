package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"forklient/internal/api"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Состояние демона и ядра",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		st, err := api.Get[api.Status](ctx, newClient(), api.PathStatus)
		if err != nil {
			return err
		}
		return emit(cmd, st, renderStatus(st))
	},
}

// printApply reports the outcome of apply-like operations in Russian.
func printApply(cmd *cobra.Command, res api.ApplyResult, started string) error {
	for _, w := range res.Warnings {
		if res.RolledBack && strings.HasPrefix(w, "rolled back to saved config") {
			// One line in Russian, with the cause, instead of the server's.
			fmt.Fprintln(cmd.ErrOrStderr(), "предупреждение: откат на прошлый конфиг:"+strings.TrimPrefix(w, "rolled back to saved config"))
			continue
		}
		fmt.Fprintln(cmd.ErrOrStderr(), "предупреждение:", w)
	}
	if !res.OK && res.Error != "" {
		return fmt.Errorf("%s", res.Error)
	}
	if flagJSON {
		return printJSON(cmd, res)
	}
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s (ревизия %s)\n", started, shortRev(res.Revision))
	return err
}

var upCmd = &cobra.Command{
	Use:   "up",
	Short: "Запустить VPN",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		res, err := api.Post[api.ApplyResult](ctx, newClient(), api.PathUp, nil)
		if err != nil {
			return err
		}
		return printApply(cmd, res, "VPN запущен")
	},
}

var downCmd = &cobra.Command{
	Use:   "down",
	Short: "Остановить VPN",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		st, err := api.Post[api.Status](ctx, newClient(), api.PathDown, nil)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, st)
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "VPN остановлен")
		return err
	},
}

var restartCmd = &cobra.Command{
	Use:   "restart",
	Short: "Перезапустить ядро с применённым конфигом",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		res, err := api.Post[api.ApplyResult](ctx, newClient(), api.PathRestart, nil)
		if err != nil {
			return err
		}
		return printApply(cmd, res, "ядро перезапущено")
	},
}

var applyCmd = &cobra.Command{
	Use:   "apply",
	Short: "Отрендерить профиль, проверить и применить конфиг",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		res, err := api.Post[api.ApplyResult](ctx, newClient(), api.PathApply, nil)
		if err != nil {
			return err
		}
		return printApply(cmd, res, "конфиг применён")
	},
}
