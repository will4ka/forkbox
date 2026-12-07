package tui

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"forkbox/internal/api"
)

var updateGolden = flag.Bool("update", false, "update golden files")

const fixtureNow = "2026-12-06T10:00:00Z"

func loadJSON[T any](t *testing.T, name string) T {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("decode %s: %v", name, err)
	}
	return v
}

func fixedNow() time.Time {
	t, _ := time.Parse(time.RFC3339, fixtureNow)
	return t
}

func fixtureFake(t *testing.T) *Fake {
	t.Helper()
	f := &Fake{}
	f.Set.Status = loadJSON[api.Status](t, "status.json")
	f.Set.Nodes = loadJSON[[]api.Node](t, "nodes.json")
	f.Set.Groups = loadJSON[[]api.Group](t, "groups.json")
	f.Set.Profiles = loadJSON[api.ProfilesList](t, "profiles.json")
	f.Set.Cores = loadJSON[api.CoresList](t, "cores.json")
	f.Set.Connections = loadJSON[[]api.Connection](t, "connections.json")
	f.Set.Logs = loadJSON[[]api.LogEntry](t, "logs.json")
	return f
}

func fixtureModel(t *testing.T) *Model {
	t.Helper()
	f := fixtureFake(t)
	m := New(f, Options{PollEvery: time.Second, Now: fixedNow})
	m.width, m.height = 120, 34
	m.resize()
	feed := func(key string, val any) {
		if cmd := update(m, apiMsg{key: key, val: val}); cmd != nil {
			_ = cmd
		}
	}
	feed("status", f.Set.Status)
	feed("nodes", f.Set.Nodes)
	feed("groups", f.Set.Groups)
	feed("profiles", f.Set.Profiles)
	feed("cores", f.Set.Cores)
	feed("connections", f.Set.Connections)
	feed("logs", f.Set.Logs)
	return m
}

func update(m *Model, msg tea.Msg) tea.Cmd {
	_, cmd := m.Update(msg)
	return cmd
}

func key(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func run(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestStatusMsgReplacesStatus(t *testing.T) {
	m := New(&Fake{}, Options{Now: fixedNow})
	update(m, apiMsg{key: "status", val: api.Status{State: "running", Core: "sing-box-lx", CoreVersion: "1.14.7"}})
	if m.status.State != "running" || m.status.Core != "sing-box-lx" {
		t.Fatalf("status not applied: %+v", m.status)
	}
	if !strings.Contains(m.View(), "RUNNING") {
		t.Fatalf("view does not show running state:\n%s", m.View())
	}
}

func TestDirtyShowsNotice(t *testing.T) {
	m := fixtureModel(t)
	if !strings.Contains(m.View(), "Unapplied changes") {
		t.Fatalf("dirty notice missing:\n%s", m.View())
	}
}

func TestTabSwitch(t *testing.T) {
	m := fixtureModel(t)
	update(m, key("2"))
	if m.tab != tabLogs {
		t.Fatalf("tab = %d, want %d", m.tab, tabLogs)
	}
	update(m, key("]"))
	if m.tab != tabConnections {
		t.Fatalf("tab = %d, want %d", m.tab, tabConnections)
	}
	update(m, key("["))
	if m.tab != tabLogs {
		t.Fatalf("tab = %d, want %d", m.tab, tabLogs)
	}
}

func TestConfirmApplyCallsAPI(t *testing.T) {
	f := fixtureFake(t)
	m := New(f, Options{Now: fixedNow})
	update(m, apiMsg{key: "status", val: f.Set.Status})

	update(m, key("A"))
	if m.confirm == nil || m.confirm.kind != "apply" {
		t.Fatalf("apply confirmation not armed")
	}
	cmd := update(m, key("y"))
	if m.confirm != nil {
		t.Fatalf("confirmation not cleared")
	}
	msg := run(cmd)
	update(m, msg)
	if !f.Called("Apply") {
		t.Fatalf("Apply not called, calls: %v", f.Calls)
	}
}

func TestGroupSelectNode(t *testing.T) {
	m := fixtureModel(t)
	f := m.api.(*Fake)
	m.tab = tabSettings
	m.settingsPage = settingsGroups
	update(m, key("enter"))
	if !m.groupDetail {
		t.Fatalf("group detail not opened")
	}
	cmd := update(m, key("enter"))
	msg := run(cmd)
	update(m, msg)
	want := "SelectNode:auto:nl-1"
	if !f.Called(want) {
		t.Fatalf("want %s, calls: %v", want, f.Calls)
	}
}

func TestProgressAndJobEvents(t *testing.T) {
	m := fixtureModel(t)
	m.tab = tabSettings
	m.settingsPage = settingsCores
	prog, _ := json.Marshal(api.JobProgress{
		JobID:    "job-1",
		Progress: api.Progress{ID: "sing-box-lx", Stage: "download", Downloaded: 5, Total: 10},
	})
	update(m, sseMsg{api.Event{Type: api.EventProgress, Data: prog}})
	if got, ok := m.coreProgress("sing-box-lx"); !ok || got != 0.5 {
		t.Fatalf("progress = %v, %v; want 0.5", got, ok)
	}
	if !strings.Contains(m.View(), "50%") {
		t.Fatalf("view does not render progress:\n%s", m.View())
	}

	job, _ := json.Marshal(api.Job{ID: "job-1", Kind: api.JobCoreInstall, State: api.JobDone})
	update(m, sseMsg{api.Event{Type: api.EventJob, Data: job}})
	if m.jobs["job-1"].State != api.JobDone {
		t.Fatalf("job not updated: %+v", m.jobs["job-1"])
	}
	if !strings.Contains(m.View(), "done") {
		t.Fatalf("view does not render job result:\n%s", m.View())
	}
}

func TestLogsRingAndFilter(t *testing.T) {
	m := New(&Fake{}, Options{Now: fixedNow})
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 1200; i++ {
		src := api.SourceDaemon
		if i%2 == 0 {
			src = api.SourceAPI
		}
		m.appendLog(api.LogEntry{Time: base.Add(time.Duration(i) * time.Second), Source: src, Line: "line"})
	}
	if len(m.logs) != maxLogLines {
		t.Fatalf("ring length = %d, want %d", len(m.logs), maxLogLines)
	}
	if m.logs[len(m.logs)-1].Time != base.Add(1199*time.Second) {
		t.Fatalf("ring kept wrong tail")
	}

	m.tab = tabLogs
	m.setLogSource(1) // daemon
	m.refreshLogs()
	view := m.logVP.View()
	if strings.Contains(view, "api") {
		t.Fatalf("api lines leaked into daemon filter:\n%s", view)
	}
	if !strings.Contains(view, "daemon") {
		t.Fatalf("daemon lines missing:\n%s", view)
	}
}

func TestSSEClosedSchedulesReconnect(t *testing.T) {
	m := New(&Fake{}, Options{Now: fixedNow})
	m.sseDelay = time.Second
	cmd := update(m, sseClosedMsg{})
	if cmd == nil {
		t.Fatalf("reconnect not scheduled")
	}
	if m.sseDelay != 2*time.Second {
		t.Fatalf("delay = %v, want 2s", m.sseDelay)
	}
}

func TestGoldenScreens(t *testing.T) {
	m := fixtureModel(t)
	for i := 0; i < tabCount; i++ {
		m.tab = i
		m.refreshLogs()
		got := m.View()
		path := filepath.Join("testdata", "golden", "tab_"+string(rune('0'+i))+".golden")
		if *updateGolden {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatalf("write golden: %v", err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read golden %s (run -update): %v", path, err)
		}
		if got != string(want) {
			t.Errorf("screen %s mismatch\n--- got ---\n%s\n--- want ---\n%s", tabTitles[i], got, want)
		}
	}
}

// renderAll renders every screen at the given size: each tab, the help screen
// and the confirm dialog.
func renderAll(m *Model) map[string]string {
	out := make(map[string]string, tabCount+2)
	for i := 0; i < tabCount; i++ {
		m.tab = i
		m.help = false
		m.confirm = nil
		m.form = nil
		m.refreshLogs()
		out["tab "+tabTitles[i]] = m.View()
	}
	m.help = true
	out["help"] = m.View()
	m.help = false
	m.confirm = &confirmState{kind: "apply", text: "Apply the configuration and restart the core?"}
	out["confirm"] = m.View()
	m.confirm = nil
	return out
}

func TestScreenFitsTerminal(t *testing.T) {
	for _, w := range []int{60, 80, 120} {
		for _, h := range []int{16, 24, 40} {
			m := fixtureModel(t)
			m.width, m.height = w, h
			m.resize()
			for name, view := range renderAll(m) {
				lines := strings.Split(view, "\n")
				if len(lines) != h {
					t.Fatalf("%s at %dx%d: %d lines, want %d", name, w, h, len(lines), h)
				}
				for i, l := range lines {
					if got := ansi.StringWidth(l); got != w {
						t.Fatalf("%s at %dx%d: line %d is %d cells, want %d: %q",
							name, w, h, i, got, w, l)
					}
				}
			}
		}
	}
}

func TestNoRoundedCorners(t *testing.T) {
	m := fixtureModel(t)
	m.width, m.height = 120, 34
	m.resize()
	for name, view := range renderAll(m) {
		for _, r := range view {
			if r >= 0x256D && r <= 0x2570 {
				t.Fatalf("%s: rounded corner glyph %q (U+%04X)", name, r, r)
			}
		}
	}
}
