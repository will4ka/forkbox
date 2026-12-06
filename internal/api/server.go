package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// ServerOptions configures the unix-socket Control API server.
type ServerOptions struct {
	// SocketPath is the unix socket path, e.g. /run/forklient/control.sock.
	SocketPath string
	// Group optionally owns the socket (chown).
	Group string
	// GroupRW selects 0660 instead of 0600 when true.
	GroupRW bool
	// AllowedUIDs are extra peer uids allowed in addition to root and the
	// server's effective uid.
	AllowedUIDs []int
	// AllowedGIDs are extra peer gids allowed in addition to the server's
	// effective gid.
	AllowedGIDs []int
}

// Server is a unix-socket HTTP/JSON server with SO_PEERCRED authorization.
type Server struct {
	opts    ServerOptions
	handler http.Handler
	ln      net.Listener
	uids    map[uint32]bool
	gids    map[uint32]bool
}

// NewServer returns a server for handler on the configured socket.
func NewServer(opts ServerOptions, handler http.Handler) *Server {
	if handler == nil {
		handler = http.NotFoundHandler()
	}
	s := &Server{opts: opts, handler: handler, uids: map[uint32]bool{}, gids: map[uint32]bool{}}
	for _, uid := range opts.AllowedUIDs {
		s.uids[uint32(uid)] = true
	}
	for _, gid := range opts.AllowedGIDs {
		s.gids[uint32(gid)] = true
	}
	return s
}

// Listen creates the socket. A stale socket file whose owner is gone
// (connection refused) is replaced; a live socket yields an error.
func (s *Server) Listen() error {
	path := s.opts.SocketPath
	if path == "" {
		return errors.New("api: empty socket path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("api: create socket dir: %w", err)
	}
	if _, err := os.Stat(path); err == nil {
		conn, derr := net.DialTimeout("unix", path, 200*time.Millisecond)
		if derr == nil {
			_ = conn.Close()
			return fmt.Errorf("api: socket already in use: %s", path)
		}
		if !errors.Is(derr, syscall.ECONNREFUSED) {
			return fmt.Errorf("api: socket %s in use: %w", path, derr)
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("api: remove stale socket: %w", err)
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return fmt.Errorf("api: listen %s: %w", path, err)
	}
	mode := os.FileMode(0o600)
	if s.opts.GroupRW {
		mode = 0o660
	}
	if err := os.Chmod(path, mode); err != nil {
		_ = ln.Close()
		return fmt.Errorf("api: chmod socket: %w", err)
	}
	if s.opts.Group != "" {
		g, err := user.LookupGroup(s.opts.Group)
		if err != nil {
			_ = ln.Close()
			return fmt.Errorf("api: lookup group %q: %w", s.opts.Group, err)
		}
		gid, err := strconv.Atoi(g.Gid)
		if err != nil {
			_ = ln.Close()
			return fmt.Errorf("api: group %q gid: %w", s.opts.Group, err)
		}
		// The socket group is authorized like an allowed gid: SO_PEERCRED only
		// reports the primary gid, so a member whose primary group differs
		// (the common case) must pass the second check too. File permissions
		// on the socket stay the first barrier.
		s.gids[uint32(gid)] = true
		if err := os.Chown(path, -1, gid); err != nil {
			_ = ln.Close()
			return fmt.Errorf("api: chown socket: %w", err)
		}
	}
	s.ln = ln
	return nil
}

// Serve accepts connections until ctx is cancelled, then shuts down and
// removes the socket file. Listen must have been called first.
func (s *Server) Serve(ctx context.Context) error {
	if s.ln == nil {
		return errors.New("api: server is not listening")
	}
	srv := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	ln := &authListener{Listener: s.ln, allow: s.allow, socketPath: s.opts.SocketPath}

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()

	select {
	case err := <-errCh:
		s.cleanup()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
		<-errCh
		s.cleanup()
		return nil
	}
}

// Close stops the listener and removes the socket file.
func (s *Server) Close() error {
	if s.ln != nil {
		_ = s.ln.Close()
	}
	return s.cleanup()
}

func (s *Server) cleanup() error {
	if s.opts.SocketPath == "" {
		return nil
	}
	if err := os.Remove(s.opts.SocketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// allow reports whether a peer credential is authorized: root, the server's
// effective uid/gid, an explicitly allowed uid/gid, or any of the peer's
// supplementary groups (SO_PEERCRED reports only the primary gid).
func (s *Server) allow(cred *unix.Ucred) bool {
	if cred.Uid == 0 || cred.Uid == uint32(os.Geteuid()) || s.uids[cred.Uid] {
		return true
	}
	if cred.Gid == uint32(os.Getegid()) || s.gids[cred.Gid] {
		return true
	}
	for _, gid := range peerGroups(int(cred.Pid)) {
		if s.gids[gid] {
			return true
		}
	}
	return false
}

// peerGroups returns the supplementary groups of a process from
// /proc/<pid>/status. The pid comes from SO_PEERCRED, so it is the peer's
// own pid and the process is alive while the connection is.
func peerGroups(pid int) []uint32 {
	if pid <= 0 {
		return nil
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "Groups:") {
			continue
		}
		var out []uint32
		for _, f := range strings.Fields(strings.TrimPrefix(line, "Groups:")) {
			gid, err := strconv.ParseUint(f, 10, 32)
			if err != nil {
				continue
			}
			out = append(out, uint32(gid))
		}
		return out
	}
	return nil
}

// authListener validates the peer credentials of every accepted connection.
type authListener struct {
	net.Listener
	allow      func(*unix.Ucred) bool
	socketPath string
}

func (l *authListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if l.authorized(conn) {
			return conn, nil
		}
		writeForbidden(conn)
		_ = conn.Close()
	}
}

func (l *authListener) authorized(conn net.Conn) bool {
	sc, ok := conn.(syscall.Conn)
	if !ok {
		return false
	}
	raw, err := sc.SyscallConn()
	if err != nil {
		return false
	}
	var cred *unix.Ucred
	var credErr error
	if err := raw.Control(func(fd uintptr) {
		cred, credErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil || credErr != nil || cred == nil {
		return false
	}
	return l.allow(cred)
}

const forbiddenBody = `{"error":{"code":"forbidden","message":"peer credentials not allowed"}}`

func writeForbidden(conn net.Conn) {
	resp := "HTTP/1.1 403 Forbidden\r\n" +
		"Content-Type: application/json; charset=utf-8\r\n" +
		"Content-Length: " + strconv.Itoa(len(forbiddenBody)) + "\r\n" +
		"Connection: close\r\n\r\n" + forbiddenBody
	_, _ = conn.Write([]byte(resp))
	_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
}
