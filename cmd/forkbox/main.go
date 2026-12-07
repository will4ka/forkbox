// Command forkbox is the FORKBOX terminal UI. It talks to forkboxd over the
// Control API unix socket; only UI preferences are stored by this command.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"forkbox/internal/api"
	"forkbox/internal/paths"
	"forkbox/internal/tui"
	"forkbox/internal/version"
)

func main() {
	socket := flag.String("socket", paths.Default().SocketPath(), "Control API unix socket path")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("forkbox " + version.Version)
		return
	}

	client := api.NewClient(*socket)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_, err := api.Get[api.Status](ctx, client, api.PathStatus)
	cancel()
	if err != nil {
		var apiErr *api.APIError
		switch {
		case errors.As(err, &apiErr) && apiErr.Status == http.StatusForbidden:
			// The socket is reachable but this user is not in its group.
			fmt.Fprintf(os.Stderr, "forkbox: permission denied on socket %s; add yourself to the group that owns it (usermod -aG forkbox %s) and log in again\n", *socket, os.Getenv("USER"))
		case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ENOENT):
			fmt.Fprintf(os.Stderr, "forkbox: forkboxd does not answer on socket %s; start it with: systemctl start forkbox\n", *socket)
		default:
			fmt.Fprintf(os.Stderr, "forkbox: cannot reach forkboxd on socket %s: %v\n", *socket, err)
		}
		os.Exit(1)
	}

	p := tea.NewProgram(tui.New(tui.NewClientAPI(client), tui.Options{PersistLayout: true}), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "forkbox: %v\n", err)
		os.Exit(1)
	}
}
