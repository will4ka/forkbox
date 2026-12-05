package daemon

import "forklient/internal/api"

// Daemon is the only api.Service implementation of the daemon.
var _ api.Service = (*Daemon)(nil)
