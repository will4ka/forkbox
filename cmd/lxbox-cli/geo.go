package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"forklient/internal/api"
)

var (
	geoKinds   string
	geoNoWait  bool
	rsIDs      string
	rsNoWait   bool
	coreFile   string
	coreNoWait bool
)

var geoCmd = &cobra.Command{
	Use:   "geo",
	Short: "Geo-каталог и загрузка rule-set",
}

var geoListCmd = &cobra.Command{
	Use:   "list",
	Short: "Каталог стран и категорий",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		cat, err := api.Get[api.GeoCatalog](ctx, newClient(), api.PathGeoCatalog)
		if err != nil {
			return err
		}
		return emit(cmd, cat, renderGeo(cat))
	},
}

var geoDownloadCmd = &cobra.Command{
	Use:   "download КОД...",
	Short: "Скачать SRS стран или категорий",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		kinds := parseCSV(geoKinds)
		if len(kinds) == 0 {
			kinds = []string{"domains", "ips"}
		}
		items := make([]api.GeoRef, 0, len(args))
		for _, code := range args {
			items = append(items, api.GeoRef{Code: code, Kinds: kinds})
		}
		ctx, cancel := commandContext(cmd)
		ref, err := api.Post[api.JobRef](ctx, newClient(), api.PathGeoDownload, api.GeoDownloadRequest{Items: items})
		cancel()
		if err != nil {
			return err
		}
		if geoNoWait {
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "задание %s запущено\n", ref.JobID)
			return err
		}
		job, err := waitJob(cmd, newClient(), ref)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, job)
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "загрузка завершена: %s\n", job.State)
		return err
	},
}

var ruleSetsCmd = &cobra.Command{
	Use:   "rule-sets",
	Short: "Установленные SRS-наборы",
}

var ruleSetsListCmd = &cobra.Command{
	Use:   "list",
	Short: "Список наборов",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		sets, err := api.Get[[]api.RuleSetInfo](ctx, newClient(), api.PathRuleSets)
		if err != nil {
			return err
		}
		return emit(cmd, sets, renderRuleSets(sets))
	},
}

var ruleSetsUpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Обновить наборы",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		ref, err := api.Post[api.JobRef](ctx, newClient(), api.PathRuleSetsUpdate, api.UpdateRuleSetsRequest{IDs: parseCSV(rsIDs)})
		cancel()
		if err != nil {
			return err
		}
		if rsNoWait {
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "задание %s запущено\n", ref.JobID)
			return err
		}
		job, err := waitJob(cmd, newClient(), ref)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, job)
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "наборы обновлены")
		return err
	},
}

var ruleSetsRmCmd = &cobra.Command{
	Use:   "rm ID",
	Short: "Удалить набор",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		if _, err := api.Delete[struct{}](ctx, newClient(), fmt.Sprintf(api.PathRuleSet, args[0])); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "набор %s удалён\n", args[0])
		return err
	},
}

var coresCmd = &cobra.Command{
	Use:   "cores",
	Short: "Доступные ядра",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		list, err := api.Get[api.CoresList](ctx, newClient(), api.PathCores)
		if err != nil {
			return err
		}
		return emit(cmd, list, renderCores(list))
	},
}

var coreCmd = &cobra.Command{
	Use:   "core",
	Short: "Управление ядрами",
}

var coreInstallCmd = &cobra.Command{
	Use:   "install NAME",
	Short: "Установить ядро (файл шлётся в data)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		req := api.InstallCoreRequest{}
		if coreFile != "" {
			data, err := os.ReadFile(coreFile)
			if err != nil {
				return err
			}
			req.Data = data
		}
		ctx, cancel := commandContext(cmd)
		ref, err := api.Post[api.JobRef](ctx, newClient(), fmt.Sprintf(api.PathCoreInstall, args[0]), req)
		cancel()
		if err != nil {
			return err
		}
		if coreNoWait {
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "задание %s запущено\n", ref.JobID)
			return err
		}
		job, err := waitJob(cmd, newClient(), ref)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, job)
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "ядро %s установлено\n", args[0])
		return err
	},
}

var coreUpdateCmd = &cobra.Command{
	Use:   "update NAME",
	Short: "Обновить ядро",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		ref, err := api.Post[api.JobRef](ctx, newClient(), fmt.Sprintf(api.PathCoreUpdate, args[0]), nil)
		cancel()
		if err != nil {
			return err
		}
		job, err := waitJob(cmd, newClient(), ref)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, job)
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "ядро %s обновлено\n", args[0])
		return err
	},
}

var coreRmCmd = &cobra.Command{
	Use:   "rm NAME VERSION",
	Short: "Удалить версию ядра",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		if _, err := api.Delete[struct{}](ctx, newClient(), fmt.Sprintf(api.PathCoreVersion, args[0], args[1])); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "ядро %s %s удалено\n", args[0], args[1])
		return err
	},
}

var coreDefaultCmd = &cobra.Command{
	Use:   "default NAME",
	Short: "Сделать ядро основой для новых профилей",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		if _, err := api.Post[struct{}](ctx, newClient(), fmt.Sprintf(api.PathCoreDefault, args[0]), nil); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "ядро по умолчанию: %s\n", args[0])
		return err
	},
}

func init() {
	geoDownloadCmd.Flags().StringVar(&geoKinds, "kinds", "domains,ips", "типы: domains,ips")
	geoDownloadCmd.Flags().BoolVar(&geoNoWait, "no-wait", false, "не ждать завершения задания")
	geoCmd.AddCommand(geoListCmd, geoDownloadCmd)

	ruleSetsUpdateCmd.Flags().StringVar(&rsIDs, "ids", "", "id наборов через запятую (пусто — все)")
	ruleSetsUpdateCmd.Flags().BoolVar(&rsNoWait, "no-wait", false, "не ждать завершения задания")
	ruleSetsCmd.AddCommand(ruleSetsListCmd, ruleSetsUpdateCmd, ruleSetsRmCmd)

	coreInstallCmd.Flags().StringVar(&coreFile, "file", "", "локальный архив или бинарь ядра")
	coreInstallCmd.Flags().BoolVar(&coreNoWait, "no-wait", false, "не ждать завершения задания")
	coreCmd.AddCommand(coreInstallCmd, coreUpdateCmd, coreRmCmd, coreDefaultCmd)
}
