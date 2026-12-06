package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"forkbox/internal/api"
)

// Flags of forkbox-cli cores add.
var (
	coresName        string
	coresTitle       string
	coresRenderer    string
	coresPath        string
	coresURL         string
	coresSHA256      string
	coresVersionArgs string
)

var coresAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Добавить пользовательское ядро",
	Long: "Добавляет пользовательское ядро: локальный исполняемый файл (--path)\n" +
		"или загрузку по ссылке (--url). Рендерер — существующий адаптер ядра.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		def := api.CustomCoreDef{
			Name:     coresName,
			Title:    coresTitle,
			Renderer: coresRenderer,
			SHA256:   coresSHA256,
			Path:     coresPath,
			URL:      coresURL,
		}
		if coresPath != "" {
			def.Source = "path"
		} else if coresURL != "" {
			def.Source = "url"
		}
		if coresVersionArgs != "" {
			def.VersionArgs = parseCSV(coresVersionArgs)
		}
		ctx, cancel := commandContext(cmd)
		defer cancel()
		info, err := api.Put[api.CoreInfo](ctx, newClient(), api.PathCoresCustom, def)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, info)
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "ядро %s добавлено: рендерер %s, источник %s\n",
			info.Name, info.Renderer, info.Source)
		return err
	},
}

var coresRmCmd = &cobra.Command{
	Use:   "rm NAME",
	Short: "Удалить пользовательское ядро",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		if err := newClient().DeleteCustomCore(ctx, args[0]); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "ядро %s удалено\n", args[0])
		return err
	},
}

func init() {
	coresAddCmd.Flags().StringVar(&coresName, "name", "", "имя ядра: строчные буквы, цифры, дефис")
	coresAddCmd.Flags().StringVar(&coresTitle, "title", "", "заголовок для списка")
	coresAddCmd.Flags().StringVar(&coresRenderer, "renderer", "", "рендерер: id адаптера, например sing-box")
	coresAddCmd.Flags().StringVar(&coresPath, "path", "", "абсолютный путь к исполняемому файлу")
	coresAddCmd.Flags().StringVar(&coresURL, "url", "", "http(s)-ссылка на бинарь ядра")
	coresAddCmd.Flags().StringVar(&coresSHA256, "sha256", "", "ожидаемая sha256 сумма загрузки (для --url)")
	coresAddCmd.Flags().StringVar(&coresVersionArgs, "version-args", "", "аргументы для чтения версии, например -v")
	coresCmd.AddCommand(coresAddCmd, coresRmCmd)
}
