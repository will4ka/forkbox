package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeScript(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "core.sh")
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStripANSI(t *testing.T) {
	in := "\x1b[36mINFO\x1b[0m [x] ok \x1b]8;;https://u\x07link\x1b]8;;\x07 plain"
	if got := StripANSI(in); got != "INFO [x] ok link plain" {
		t.Fatalf("StripANSI = %q", got)
	}
	if StripANSI("plain") != "plain" {
		t.Fatal("plain line changed")
	}
}

func TestRunnerCapturesStreams(t *testing.T) {
	bin := writeScript(t, "#!/bin/sh\nfor i in 1 2 3; do echo out$i; echo err$i >&2; sleep 0.05; done\n")
	r := &Runner{Bin: bin}
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r.PID() <= 0 {
		t.Fatal("pid not set")
	}
	if err := r.Wait(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.Done():
	default:
		t.Fatal("done not closed")
	}
	lines := r.Lines()
	if len(lines) != 6 {
		t.Fatalf("want 6 lines, got %d: %+v", len(lines), lines)
	}
	var out, errs int
	for _, l := range lines {
		if l.Stream == "stdout" && strings.HasPrefix(l.Line, "out") {
			out++
		}
		if l.Stream == "stderr" && strings.HasPrefix(l.Line, "err") {
			errs++
		}
	}
	if out != 3 || errs != 3 {
		t.Fatalf("out=%d err=%d", out, errs)
	}
}

func TestRunnerStopTrap(t *testing.T) {
	bin := writeScript(t, "#!/bin/sh\ntrap 'exit 0' TERM\nwhile :; do sleep 0.1; done\n")
	r := &Runner{Bin: bin}
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	if err := r.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("stop took %v", d)
	}
	select {
	case <-r.Done():
	default:
		t.Fatal("process still running")
	}
}

func TestRunnerStopKills(t *testing.T) {
	bin := writeScript(t, "#!/bin/sh\ntrap '' TERM\nwhile :; do sleep 0.2; done\n")
	r := &Runner{Bin: bin}
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	pid := r.PID()
	time.Sleep(100 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := r.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("stop took %v", d)
	}
	select {
	case <-r.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("process not killed")
	}
	if err := syscall.Kill(pid, 0); err == nil {
		t.Fatal("process still alive after SIGKILL")
	}
}
