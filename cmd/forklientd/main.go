// Command forklientd is the FORKLIENT daemon: it owns profiles, cores and the
// running core, and serves the Control API on a unix socket.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"forklient/internal/api"
	"forklient/internal/daemon"
	"forklient/internal/daemonhttp"
	"forklient/internal/paths"
	"forklient/internal/version"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "forklientd:", err)
		os.Exit(1)
	}
}

// intList collects a repeatable integer flag.
type intList []int

func (l *intList) String() string {
	parts := make([]string, len(*l))
	for i, v := range *l {
		parts[i] = strconv.Itoa(v)
	}
	return strings.Join(parts, ",")
}

func (l *intList) Set(s string) error {
	v, err := strconv.Atoi(s)
	if err != nil {
		return err
	}
	*l = append(*l, v)
	return nil
}

// logBridge writes every record to stderr and to the daemon log ring.
type logBridge struct {
	base slog.Handler
	add  func(source, format string, args ...any)
}

func (h *logBridge) Enabled(ctx context.Context, level slog.Level) bool {
	return h.base.Enabled(ctx, level)
}

func (h *logBridge) Handle(ctx context.Context, rec slog.Record) error {
	err := h.base.Handle(ctx, rec)
	var b strings.Builder
	b.WriteString(rec.Message)
	rec.Attrs(func(a slog.Attr) bool {
		b.WriteString(" ")
		b.WriteString(a.Key)
		b.WriteString("=")
		b.WriteString(a.Value.String())
		return true
	})
	h.add(api.SourceDaemon, "%s", b.String())
	return err
}

func (h *logBridge) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &logBridge{base: h.base.WithAttrs(attrs), add: h.add}
}

func (h *logBridge) WithGroup(name string) slog.Handler {
	return &logBridge{base: h.base.WithGroup(name), add: h.add}
}

// sdNotify sends one notification to systemd when NOTIFY_SOCKET is set;
// failures are ignored.
func sdNotify(state string) {
	addr := os.Getenv("NOTIFY_SOCKET")
	if addr == "" {
		return
	}
	conn, err := net.Dial("unixgram", addr)
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
	_, _ = conn.Write([]byte(state))
}

func run() error {
	p := paths.Default()
	fs := flag.NewFlagSet("forklientd", flag.ContinueOnError)
	fs.StringVar(&p.ConfigDir, "config-dir", p.ConfigDir, "configuration directory")
	fs.StringVar(&p.DataDir, "data-dir", p.DataDir, "data directory")
	fs.StringVar(&p.RunDir, "run-dir", p.RunDir, "runtime directory")
	clashListen := fs.String("clash", "127.0.0.1:2090", "host:port for the core clash API")
	pollEvery := fs.Duration("poll", 2*time.Second, "clash API polling interval")
	socketGroup := fs.String("socket-group", "forklient", "group allowed to reach the control socket")
	socketGroupRW := fs.Bool("socket-group-rw", true, "make the control socket group accessible")
	var allowUIDs, allowGIDs intList
	fs.Var(&allowUIDs, "allow-uid", "extra uid allowed to reach the socket (repeatable)")
	fs.Var(&allowGIDs, "allow-gid", "extra gid allowed to reach the socket (repeatable)")
	showVersion := fs.Bool("version", false, "print version and exit")
	if err := fs.Parse(os.Args[1:]); err != nil {
		return err
	}

	if *showVersion {
		fmt.Println("forklientd", version.Version)
		return nil
	}

	// The core is exec'd with its runtime dir as cwd, so the paths must not
	// depend on ours: resolve the directory flags to absolute form.
	for _, dir := range []*string{&p.ConfigDir, &p.DataDir, &p.RunDir} {
		abs, err := filepath.Abs(*dir)
		if err != nil {
			return fmt.Errorf("resolve %s: %w", *dir, err)
		}
		*dir = abs
	}

	var d *daemon.Daemon
	logger := slog.New(&logBridge{
		base: slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}),
		add: func(source, format string, args ...any) {
			if d != nil {
				d.AddLog(source, format, args...)
			}
		},
	})
	slog.SetDefault(logger)

	if os.Geteuid() != 0 {
		logger.Warn("running as non-root: TUN mode requires root")
	}

	if err := os.MkdirAll(p.RunDir, 0o750); err != nil {
		return fmt.Errorf("create run dir: %w", err)
	}
	if *socketGroup != "" {
		g, err := user.LookupGroup(*socketGroup)
		if err != nil {
			logger.Warn("socket group not found, leaving socket permissions to defaults", "group", *socketGroup, "error", err)
			*socketGroup = "" // the warning must be true: a missing group must not abort startup
		} else {
			gid, err := strconv.Atoi(g.Gid)
			if err != nil {
				return fmt.Errorf("group %q gid: %w", *socketGroup, err)
			}
			if err := os.Chown(p.RunDir, -1, gid); err != nil {
				return fmt.Errorf("chown run dir: %w", err)
			}
			if err := os.Chmod(p.RunDir, 0o750); err != nil {
				return fmt.Errorf("chmod run dir: %w", err)
			}
		}
	}

	lock, err := lockDir(p.RunDir)
	if err != nil {
		return err
	}
	defer lock.Close()

	d, err = daemon.New(daemon.Options{
		Paths:       p,
		ClashListen: *clashListen,
		PollEvery:   *pollEvery,
		Group:       *socketGroup,
		GroupRW:     *socketGroupRW,
	})
	if err != nil {
		return err
	}

	srv := api.NewServer(api.ServerOptions{
		SocketPath:  p.SocketPath(),
		Group:       *socketGroup,
		GroupRW:     *socketGroupRW,
		AllowedUIDs: allowUIDs,
		AllowedGIDs: allowGIDs,
	}, daemonhttp.Handler(d))
	if err := srv.Listen(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ctx) }()

	logger.Info("control api listening", "socket", p.SocketPath())
	sdNotify("READY=1")

	runErr := d.Run(ctx)
	sdNotify("STOPPING=1")
	closeErr := d.Close()
	if err := srv.Close(); err != nil && closeErr == nil {
		closeErr = err
	}
	var errs []error
	for _, e := range []error{runErr, closeErr, <-serveErr} {
		if e != nil {
			errs = append(errs, e)
		}
	}
	return errors.Join(errs...)
}

// lockDir takes the exclusive forklientd lock of a run directory. A second daemon
// on the same directory fails with a locking error.
func lockDir(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, "forklientd.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock: %w", err)
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errors.New("another forklientd is running")
		}
		return nil, fmt.Errorf("lock %s: %w", f.Name(), err)
	}
	return f, nil
}
