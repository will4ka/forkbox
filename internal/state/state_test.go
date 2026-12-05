package state_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forklient/internal/state"
)

func TestLoadMissing(t *testing.T) {
	s, err := state.Load(filepath.Join(t.TempDir(), "state.yaml"))
	if err != nil {
		t.Fatalf("missing file must not error: %v", err)
	}
	if s == nil || s.ActiveProfile != "" || s.AppliedRevision != "" {
		t.Fatalf("want empty state, got %+v", s)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.yaml")
	in := &state.State{ActiveProfile: "work", AppliedRevision: "abc", Core: "sing-box-lx", CoreVersion: "1.14.7"}
	if err := state.Save(file, in); err != nil {
		t.Fatalf("save: %v", err)
	}
	if in.UpdatedAt.IsZero() {
		t.Fatal("Save must stamp UpdatedAt")
	}
	out, err := state.Load(file)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if out.ActiveProfile != in.ActiveProfile || out.AppliedRevision != in.AppliedRevision ||
		out.Core != in.Core || out.CoreVersion != in.CoreVersion || !out.UpdatedAt.Equal(in.UpdatedAt) {
		t.Fatalf("round trip: %+v", out)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("perm: %v", info.Mode().Perm())
	}
}

func TestDirty(t *testing.T) {
	cases := []struct {
		applied string
		rev     string
		want    bool
	}{
		{"r1", "r2", true},
		{"r1", "r1", false},
		{"", "r1", true},
		{"r1", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		s := &state.State{AppliedRevision: c.applied}
		if got := s.Dirty(c.rev); got != c.want {
			t.Fatalf("Dirty(%q) with applied %q: got %v want %v", c.rev, c.applied, got, c.want)
		}
	}
}

func TestWriteFileReplacesAtomically(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.yaml")
	if err := state.WriteFile(file, []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := state.WriteFile(file, []byte("two\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "two\n" {
		t.Fatalf("content: %q", data)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestWriteFileCreatesDir(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a", "b", "file.yaml")
	if err := state.WriteFile(file, []byte("x"), 0o640); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
}

func TestWriteFileReadOnlyDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "state.yaml")
	if err := os.WriteFile(file, []byte("old\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)

	err := state.WriteFile(file, []byte("new\n"), 0o640)
	if err == nil {
		t.Fatal("expected error writing into a read-only directory")
	}
	data, readErr := os.ReadFile(file)
	if readErr != nil {
		t.Fatalf("old file must stay readable: %v", readErr)
	}
	if string(data) != "old\n" {
		t.Fatalf("old file must stay intact: %q", data)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp") {
			t.Fatalf("temp file left behind: %v", e.Name())
		}
	}
}

func TestSaveNilState(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.yaml")
	if err := state.Save(file, nil); err == nil {
		t.Fatal("expected error")
	}
	if _, statErr := os.Stat(file); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("nothing must be written: %v", statErr)
	}
}

func TestLoadCorrupt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.yaml")
	if err := os.WriteFile(file, []byte("active_profile: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := state.Load(file)
	if err == nil {
		t.Fatal("expected parse error")
	}
	if !strings.Contains(err.Error(), "state.yaml") {
		t.Fatalf("error must name the file: %v", err)
	}
}

func TestUpdatedAtIsUTC(t *testing.T) {
	s := &state.State{ActiveProfile: "x"}
	if err := state.Save(filepath.Join(t.TempDir(), "state.yaml"), s); err != nil {
		t.Fatal(err)
	}
	if s.UpdatedAt.Location() != time.UTC {
		t.Fatalf("UpdatedAt must be UTC: %v (%v)", s.UpdatedAt, s.UpdatedAt.Location())
	}
}
