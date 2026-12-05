package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"

	"github.com/spf13/cobra"

	"forklient/internal/api"
)

var (
	logsN      int
	logsSource string
	logsFollow bool
)

var connectionsCmd = &cobra.Command{
	Use:   "connections",
	Short: "Активные соединения ядра",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		conns, err := api.Get[[]api.Connection](ctx, newClient(), api.PathConnections)
		if err != nil {
			return err
		}
		return emit(cmd, conns, renderConnections(conns))
	},
}

var connectionsRmCmd = &cobra.Command{
	Use:   "rm ID",
	Short: "Закрыть соединение",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		if _, err := api.Delete[struct{}](ctx, newClient(), fmt.Sprintf(api.PathConnection, args[0])); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "соединение %s закрыто\n", args[0])
		return err
	},
}

// formatLogLine renders one log entry as "time source line".
func formatLogLine(e api.LogEntry) string {
	return fmt.Sprintf("%s %s %s", e.Time.Local().Format("2006-01-02 15:04:05"), e.Source, e.Line)
}

var logsCmd = &cobra.Command{
	Use:   "logs",
	Short: "Логи демона и ядра",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if logsFollow {
			return followLogs(cmd)
		}
		ctx, cancel := commandContext(cmd)
		defer cancel()
		q := url.Values{}
		q.Set("n", strconv.Itoa(logsN))
		if logsSource != "" {
			q.Set("source", logsSource)
		}
		entries, err := api.Get[[]api.LogEntry](ctx, newClient(), api.PathLogs+"?"+q.Encode())
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(cmd, entries)
		}
		for _, e := range entries {
			fmt.Fprintln(cmd.OutOrStdout(), formatLogLine(e))
		}
		return nil
	},
}

// followLogs streams log events until interrupted.
func followLogs(cmd *cobra.Command) error {
	sources := map[string]bool{}
	for _, s := range parseCSV(logsSource) {
		sources[s] = true
	}
	err := newClient().Events(cmd.Context(), func(ev api.Event) error {
		if ev.Type != api.EventLog {
			return nil
		}
		var entry api.LogEntry
		if err := json.Unmarshal(ev.Data, &entry); err != nil {
			return nil
		}
		if len(sources) > 0 && !sources[entry.Source] {
			return nil
		}
		_, err := fmt.Fprintln(cmd.OutOrStdout(), formatLogLine(entry))
		return err
	})
	if err == context.Canceled {
		return nil
	}
	return err
}

var eventsCmd = &cobra.Command{
	Use:   "events",
	Short: "Все SSE-события демона (отладка)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetEscapeHTML(false)
		err := newClient().Events(cmd.Context(), func(ev api.Event) error {
			return enc.Encode(ev)
		})
		if err == context.Canceled {
			return nil
		}
		return err
	},
}

var debugCmd = &cobra.Command{
	Use:   "debug",
	Short: "Диагностика",
}

var debugSnapshotCmd = &cobra.Command{
	Use:   "snapshot",
	Short: "Снимок состояния для баг-репорта",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := commandContext(cmd)
		defer cancel()
		raw, err := api.Get[json.RawMessage](ctx, newClient(), api.PathSnapshot)
		if err != nil {
			return err
		}
		if len(raw) == 0 {
			raw = json.RawMessage("null")
		}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(raw)
	},
}

func init() {
	connectionsCmd.AddCommand(connectionsRmCmd)
	logsCmd.Flags().IntVarP(&logsN, "lines", "n", 200, "число последних строк")
	logsCmd.Flags().StringVar(&logsSource, "source", "", "источники через запятую: daemon,core,api")
	logsCmd.Flags().BoolVarP(&logsFollow, "follow", "f", false, "следить за логами")
	debugCmd.AddCommand(debugSnapshotCmd)
}
