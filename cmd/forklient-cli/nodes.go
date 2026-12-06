package main

import (
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/spf13/cobra"

	"forklient/internal/api"
)

var (
	nodesTestTags   string
	nodesTestURL    string
	nodesTestNoWait bool
)

var nodesCmd = &cobra.Command{
	Use:   "nodes",
	Short: "Ноды запущенного ядра",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		nodes, err := api.Get[[]api.Node](ctx, newClient(), api.PathNodes)
		if err != nil {
			return err
		}
		return emit(cmd, nodes, renderNodes(nodes))
	},
}

var nodesTestCmd = &cobra.Command{
	Use:   "test",
	Short: "Проверить задержку нод",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		ref, err := api.Post[api.JobRef](ctx, newClient(), api.PathNodesTest, api.NodeTestRequest{
			Tags: parseCSV(nodesTestTags),
			URL:  nodesTestURL,
		})
		cancel()
		if err != nil {
			return err
		}
		if nodesTestNoWait {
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
		var nodes []api.Node
		if len(job.Result) > 0 {
			if err := json.Unmarshal(job.Result, &nodes); err != nil {
				return fmt.Errorf("результат задания: %w", err)
			}
		}
		_, err = fmt.Fprint(cmd.OutOrStdout(), renderNodes(nodes))
		return err
	},
}

var nodesRmCmd = &cobra.Command{
	Use:   "rm NAME",
	Short: "Удалить ручную ноду из профиля",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		if _, err := api.Delete[struct{}](ctx, newClient(), fmt.Sprintf(api.PathNode, url.PathEscape(args[0]))); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "нода %s удалена, примените профиль для обновления ядра\n", args[0])
		return err
	},
}

var groupsCmd = &cobra.Command{
	Use:   "groups",
	Short: "Группы исходящих соединений",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		groups, err := api.Get[[]api.Group](ctx, newClient(), api.PathGroups)
		if err != nil {
			return err
		}
		return emit(cmd, groups, renderGroups(groups))
	},
}

var groupsSelectCmd = &cobra.Command{
	Use:   "select GROUP NODE",
	Short: "Выбрать ноду в группе",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		body := struct {
			Name string `json:"name"`
		}{Name: args[1]}
		if _, err := api.Post[struct{}](ctx, newClient(), fmt.Sprintf(api.PathGroupSelect, url.PathEscape(args[0])), body); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "группа %s: выбран %s\n", args[0], args[1])
		return err
	},
}

func init() {
	nodesTestCmd.Flags().StringVar(&nodesTestTags, "tags", "", "теги нод через запятую (пусто — все)")
	nodesTestCmd.Flags().StringVar(&nodesTestURL, "url", "", "URL проверки задержки")
	nodesTestCmd.Flags().BoolVar(&nodesTestNoWait, "no-wait", false, "не ждать завершения задания")
	nodesCmd.AddCommand(nodesTestCmd)
	nodesCmd.AddCommand(nodesRmCmd)
	groupsCmd.AddCommand(groupsSelectCmd)
}
