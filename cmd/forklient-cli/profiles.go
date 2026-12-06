package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/spf13/cobra"

	"forklient/internal/api"
)

var (
	profileCreateClone  string
	profileGetOut       string
	profileSetFile      string
	profileSetName      string
	profileSetIfMatch   string
	profileValidateFile string
)

var profilesCmd = &cobra.Command{
	Use:   "profiles",
	Short: "Список профилей",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		list, err := api.Get[api.ProfilesList](ctx, newClient(), api.PathProfiles)
		if err != nil {
			return err
		}
		return emit(cmd, list, renderProfiles(list))
	},
}

var profilesCreateCmd = &cobra.Command{
	Use:   "create NAME",
	Short: "Создать профиль",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		doc, err := api.Post[api.ProfileDoc](ctx, newClient(), api.PathProfiles, api.CreateProfileRequest{
			Name:  args[0],
			Clone: profileCreateClone,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, doc)
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "профиль %s создан (ревизия %s)\n", doc.Name, shortRev(doc.Revision))
		return err
	},
}

var profilesActivateCmd = &cobra.Command{
	Use:   "activate NAME",
	Short: "Активировать профиль",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		st, err := api.Post[api.Status](ctx, newClient(), fmt.Sprintf(api.PathProfileActivate, args[0]), nil)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, st)
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "профиль %s активирован\n", args[0])
		return err
	},
}

var profilesRmCmd = &cobra.Command{
	Use:   "rm NAME",
	Short: "Удалить профиль",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		if _, err := api.Delete[struct{}](ctx, newClient(), fmt.Sprintf(api.PathProfileByName, args[0])); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "профиль %s удалён\n", args[0])
		return err
	},
}

var profileCmd = &cobra.Command{
	Use:   "profile",
	Short: "Профиль: YAML, сохранение и проверка",
}

var profileGetCmd = &cobra.Command{
	Use:   "get [NAME]",
	Short: "Печать YAML профиля (пусто — активный)",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		var doc api.ProfileDoc
		var err error
		if len(args) == 0 {
			doc, err = api.Get[api.ProfileDoc](ctx, newClient(), api.PathProfile)
		} else {
			doc, err = api.Get[api.ProfileDoc](ctx, newClient(), fmt.Sprintf(api.PathProfileByName, args[0]))
		}
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, doc)
		}
		yaml := []byte(doc.YAML)
		if len(yaml) == 0 {
			yaml = []byte("\n")
		}
		if profileGetOut != "" {
			if err := os.WriteFile(profileGetOut, yaml, 0o600); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "профиль %s сохранён в %s\n", doc.Name, profileGetOut)
			return err
		}
		_, err = cmd.OutOrStdout().Write(yaml)
		return err
	},
}

var profileSetCmd = &cobra.Command{
	Use:   "set",
	Short: "Сохранить YAML профиля из файла",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		data, err := readInput(profileSetFile)
		if err != nil {
			return err
		}
		path := api.PathProfile
		if profileSetName != "" {
			path = fmt.Sprintf(api.PathProfileByName, profileSetName)
		}
		ctx, cancel := commandContext(cmd)
		defer cancel()
		var doc api.ProfileDoc
		if err := rawDo(ctx, http.MethodPut, path, data, "application/yaml",
			map[string]string{"If-Match": profileSetIfMatch}, &doc); err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, doc)
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "профиль %s сохранён: ревизия %s, etag %s\n",
			doc.Name, shortRev(doc.Revision), doc.ETag)
		return err
	},
}

var profileValidateCmd = &cobra.Command{
	Use:   "validate",
	Short: "Проверить YAML профиля без сохранения",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		data, err := readInput(profileValidateFile)
		if err != nil {
			return err
		}
		ctx, cancel := commandContext(cmd)
		defer cancel()
		var res api.ValidateResult
		if err := rawDo(ctx, http.MethodPost, api.PathProfileValidate, data, "application/yaml", nil, &res); err != nil {
			return err
		}
		if flagJSON {
			if err := printJSON(cmd, res); err != nil {
				return err
			}
		}
		for _, e := range res.Errors {
			fmt.Fprintln(cmd.ErrOrStderr(), "ошибка:", e)
		}
		for _, w := range res.Warnings {
			fmt.Fprintln(cmd.ErrOrStderr(), "предупреждение:", w)
		}
		if !res.OK {
			return fmt.Errorf("профиль невалиден: ошибок %d", len(res.Errors))
		}
		if !flagJSON {
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "профиль валиден")
		}
		return err
	},
}

// readInput reads a file, or stdin when path is "-".
func readInput(path string) ([]byte, error) {
	if path == "" {
		return nil, errors.New("укажите --file")
	}
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

func init() {
	profilesCreateCmd.Flags().StringVar(&profileCreateClone, "clone", "", "профиль-источник для копии")
	profilesCmd.AddCommand(profilesCreateCmd, profilesActivateCmd, profilesRmCmd)

	profileGetCmd.Flags().StringVar(&profileGetOut, "out", "", "записать YAML в файл")
	profileSetCmd.Flags().StringVar(&profileSetFile, "file", "", "файл YAML (\"-\" — stdin)")
	profileSetCmd.Flags().StringVar(&profileSetName, "name", "", "имя профиля (пусто — активный)")
	profileSetCmd.Flags().StringVar(&profileSetIfMatch, "if-match", "", "ожидаемый ETag")
	profileValidateCmd.Flags().StringVar(&profileValidateFile, "file", "", "файл YAML (\"-\" — stdin)")
	_ = profileSetCmd.MarkFlagRequired("file")
	_ = profileValidateCmd.MarkFlagRequired("file")
	profileCmd.AddCommand(profileGetCmd, profileSetCmd, profileValidateCmd)
}
