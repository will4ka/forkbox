// Package daemon is the lxboxd service: profiles, subscriptions, rule sets,
// cores, the engine lifecycle and the business logic behind the Control API.
//
// daemon.go is the fixed skeleton of the package: the constructor and the
// process-level methods keep their signatures because cmd/lxboxd is written
// against them in parallel. Implementation files add fields and methods.
package daemon

import (
	"context"
	"errors"
	"time"

	"forklient/internal/api"
	"forklient/internal/paths"
)

// Options configures the daemon. Zero values select the defaults.
type Options struct {
	Paths       paths.Paths   // roots; zero value means paths.Default()
	ClashListen string        // host:port of the core clash API, default 127.0.0.1:2090
	PollEvery   time.Duration // clash API polling interval, default 2s
	Group       string        // group allowed to reach the control socket, optional
	GroupRW     bool          // make the control socket group-accessible
}

// Daemon implements api.Service.
type Daemon struct {
	// fields are added by the implementation files of this package
}

// New builds the daemon, loads persisted state and prepares directories. It
// does not start the core.
func New(opts Options) (*Daemon, error) {
	return nil, errors.New("daemon: not implemented")
}

// Run restores the persisted runtime state, starts the background loops and
// blocks until ctx is cancelled.
func (d *Daemon) Run(ctx context.Context) error {
	return errors.New("daemon: not implemented")
}

// Events is the SSE hub exposed at /v1/events and used by the log follow stream.
func (d *Daemon) Events() *api.Hub {
	return nil
}

// Close stops the core if it is running and persists state.
func (d *Daemon) Close() error {
	return errors.New("daemon: not implemented")
}
