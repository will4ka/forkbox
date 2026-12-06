// Command forklient-cli is the scripting front-end of FORKLIENT. It talks to the
// daemon over the Control API unix socket and never reads daemon state files;
// the only offline command is "config gen".
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/spf13/cobra"

	"forklient/internal/api"
	"forklient/internal/paths"
	"forklient/internal/version"
)

var (
	flagSocket      string
	flagJSON        bool
	flagTimeout     time.Duration
	flagWaitTimeout time.Duration
)

var jobPollInterval = 500 * time.Millisecond

var rootCmd = &cobra.Command{
	Use:           "forklient-cli",
	Short:         "Управление VPN-клиентом FORKLIENT через Control API",
	Long:          "forklient-cli управляет демоном forklientd по unix-сокету: статус, профили,\nподписки, маршрутизация, geo-наборы, ядра и логи. Офлайн доступна только\nкоманда config gen.",
	SilenceErrors: true,
	SilenceUsage:  true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

func init() {
	rootCmd.PersistentFlags().StringVar(&flagSocket, "socket", "", "путь к unix-сокету Control API (по умолчанию $FORKLIENT_SOCKET или "+paths.Default().SocketPath()+")")
	rootCmd.PersistentFlags().BoolVar(&flagJSON, "json", false, "печатать JSON ответа вместо таблицы")
	rootCmd.PersistentFlags().DurationVar(&flagTimeout, "timeout", 30*time.Second, "таймаут обычного запроса")
	rootCmd.PersistentFlags().DurationVar(&flagWaitTimeout, "wait-timeout", 10*time.Minute, "таймаут ожидания асинхронного задания")

	rootCmd.AddCommand(
		statusCmd, upCmd, downCmd, restartCmd, applyCmd,
		nodesCmd, groupsCmd, profilesCmd, profileCmd, subsCmd,
		routingCmd, geoCmd, ruleSetsCmd, coresCmd, coreCmd,
		connectionsCmd, logsCmd, eventsCmd, configCmd, debugCmd,
		versionCmd,
	)
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, errorLine(err))
		os.Exit(1)
	}
}

// errorLine renders an error for stderr: API errors as "code: message".
func errorLine(err error) string {
	var ae *api.APIError
	if errors.As(err, &ae) {
		if ae.Code != "" {
			return ae.Code + ": " + ae.Message
		}
		return ae.Message
	}
	return err.Error()
}

// socketPath resolves the control socket from the flag, the environment, then
// the production layout.
func socketPath() string {
	if flagSocket != "" {
		return flagSocket
	}
	if v := os.Getenv("FORKLIENT_SOCKET"); v != "" {
		return v
	}
	return paths.Default().SocketPath()
}

// newClient returns a client bound to the resolved socket.
func newClient() *api.Client { return api.NewClient(socketPath()) }

// commandContext derives a request context with the --timeout budget.
func commandContext(cmd *cobra.Command) (context.Context, context.CancelFunc) {
	return context.WithTimeout(cmd.Context(), flagTimeout)
}

// printJSON writes v as indented JSON without HTML escaping.
func printJSON(cmd *cobra.Command, v any) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// emit prints a table unless --json was requested, in which case it prints v.
func emit(cmd *cobra.Command, v any, table string) error {
	if flagJSON {
		return printJSON(cmd, v)
	}
	_, err := io.WriteString(cmd.OutOrStdout(), table)
	return err
}

// waitJob polls a job until it is done or failed, printing progress to stderr.
func waitJob(cmd *cobra.Command, c *api.Client, ref api.JobRef) (api.Job, error) {
	ctx, cancel := context.WithTimeout(cmd.Context(), flagWaitTimeout)
	defer cancel()

	var last string
	for {
		job, err := api.Get[api.Job](ctx, c, fmt.Sprintf(api.PathJob, ref.JobID))
		if err != nil {
			return job, err
		}
		if job.Progress != nil {
			if line := progressLine(job.Kind, job.Progress); line != last {
				fmt.Fprintln(cmd.ErrOrStderr(), line)
				last = line
			}
		}
		switch job.State {
		case api.JobDone:
			return job, nil
		case api.JobError:
			if job.Error == "" {
				return job, errors.New("задание завершилось с ошибкой")
			}
			return job, errors.New(job.Error)
		}
		select {
		case <-ctx.Done():
			return job, fmt.Errorf("задание %s не завершилось: %w", ref.JobID, ctx.Err())
		case <-time.After(jobPollInterval):
		}
	}
}

// progressLine renders job progress for humans. A node test reports the
// measured delay in Progress.Downloaded with no byte counts.
func progressLine(kind string, p *api.Progress) string {
	if kind == api.JobNodesTest {
		return fmt.Sprintf("тест нод: %s — %d мс", p.ID, p.Downloaded)
	}
	if p.Total <= 0 && p.Downloaded <= 0 {
		return stageLabel(p.Stage)
	}
	return fmt.Sprintf("%s: скачано %d из %d", stageLabel(p.Stage), p.Downloaded, p.Total)
}

// stageLabel translates a job stage for humans.
func stageLabel(stage string) string {
	switch stage {
	case "":
		return "выполняется"
	case "download":
		return "скачивание"
	case "verify":
		return "проверка"
	case "extract":
		return "распаковка"
	case "check":
		return "проверка конфига"
	case "switch":
		return "переключение"
	default:
		return stage
	}
}

// rawDo performs a request with a raw body and arbitrary headers, for the YAML
// profile endpoints that the JSON client cannot express.
func rawDo(ctx context.Context, method, path string, body []byte, contentType string, headers map[string]string, out any) error {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath())
		},
	}
	client := &http.Client{Transport: tr}
	req, err := http.NewRequestWithContext(ctx, method, api.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("api: build request: %w", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("api: request %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		ae := &api.APIError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
		var env struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &env) == nil && env.Error.Code != "" {
			ae.Code = env.Error.Code
			ae.Message = env.Error.Message
		}
		return ae
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil && err != io.EOF {
		return fmt.Errorf("api: decode response: %w", err)
	}
	return nil
}

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Печать версии клиента",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), version.Version)
		return err
	},
}
