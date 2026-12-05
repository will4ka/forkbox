package core

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sync"
	"syscall"
	"time"
)

// LogLine is one captured output line of a core process.
type LogLine struct {
	Time   time.Time
	Stream string // "stdout" or "stderr"
	Line   string // ANSI color sequences removed
}

// ansiSeq matches CSI/OSC terminal sequences; cores color their logs and the
// lines end up in API payloads and table cells, which need plain text.
var ansiSeq = regexp.MustCompile("\x1b(?:\\[[0-9;?]*[ -/]*[@-~]|\\][^\x07\x1b]*(?:\x07|\x1b\\\\))")

// StripANSI removes terminal escape sequences from a core log line.
func StripANSI(line string) string { return ansiSeq.ReplaceAllString(line, "") }

const (
	ringSize    = 2000
	scanInitBuf = 64 * 1024
	scanMaxBuf  = 256 * 1024
)

// Runner owns one core process: exec, log capture, termination.
type Runner struct {
	Bin    string
	Args   []string
	Dir    string
	Env    []string
	OnLine func(LogLine)

	mu      sync.Mutex
	cmd     *exec.Cmd
	done    chan struct{}
	waitErr error
	lines   []LogLine
	started bool
}

// Start launches the process in its own process group and starts log pumps.
func (r *Runner) Start(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return os.ErrExist
	}
	cmd := exec.Command(r.Bin, r.Args...)
	cmd.Dir = r.Dir
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, r.Env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	r.cmd = cmd
	r.done = make(chan struct{})
	r.started = true
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); r.pump(stdout, "stdout") }()
	go func() { defer wg.Done(); r.pump(stderr, "stderr") }()
	go func() {
		wg.Wait()
		err := cmd.Wait()
		r.mu.Lock()
		r.waitErr = err
		r.started = false
		close(r.done)
		r.mu.Unlock()
	}()
	return nil
}

func (r *Runner) pump(f io.Reader, stream string) {
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, scanInitBuf), scanMaxBuf)
	for sc.Scan() {
		line := LogLine{Time: time.Now(), Stream: stream, Line: StripANSI(sc.Text())}
		r.mu.Lock()
		r.lines = append(r.lines, line)
		if len(r.lines) > ringSize {
			r.lines = r.lines[len(r.lines)-ringSize:]
		}
		cb := r.OnLine
		r.mu.Unlock()
		if cb != nil {
			cb(line)
		}
	}
}

// Wait blocks until the process exits and returns its wait error.
func (r *Runner) Wait() error {
	r.mu.Lock()
	done := r.done
	r.mu.Unlock()
	if done == nil {
		return os.ErrInvalid
	}
	<-done
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.waitErr
}

// Stop terminates the process group: SIGTERM, then SIGKILL after the
// context deadline or five seconds.
func (r *Runner) Stop(ctx context.Context) error {
	r.mu.Lock()
	cmd := r.cmd
	done := r.done
	r.mu.Unlock()
	if cmd == nil || cmd.Process == nil || done == nil {
		return nil
	}
	pid := cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
	case <-timer.C:
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	<-done
	return nil
}

// PID is the process id, or 0 before start.
func (r *Runner) PID() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd == nil || r.cmd.Process == nil {
		return 0
	}
	return r.cmd.Process.Pid
}

// Lines returns a copy of the captured ring buffer.
func (r *Runner) Lines() []LogLine {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]LogLine, len(r.lines))
	copy(out, r.lines)
	return out
}

// Done is closed when the process exits.
func (r *Runner) Done() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.done
}
