// Command forklient is the FORKLIENT terminal UI. It talks to forklientd over the
// Control API unix socket and never reads state files itself.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"forklient/internal/api"
	"forklient/internal/paths"
	"forklient/internal/tui"
	"forklient/internal/version"
)

func main() {
	socket := flag.String("socket", paths.Default().SocketPath(), "Control API unix socket path")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("forklient " + version.Version)
		return
	}

	client := api.NewClient(*socket)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_, err := api.Get[api.Status](ctx, client, api.PathStatus)
	cancel()
	if err != nil {
		fmt.Fprintf(os.Stderr, "forklient: forklientd does not answer on socket %s; start it with: systemctl start forklient\n", *socket)
		os.Exit(1)
	}

	p := tea.NewProgram(tui.New(tui.NewClientAPI(client), tui.Options{}), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "forklient: %v\n", err)
		os.Exit(1)
	}
}
