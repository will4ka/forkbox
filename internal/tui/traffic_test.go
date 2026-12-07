package tui

import (
	"strings"
	"testing"

	"forkbox/internal/api"
	"github.com/charmbracelet/x/ansi"
)

func TestTrafficHistoryDropsOldestSamples(t *testing.T) {
	var h trafficHistory
	h.add(api.Traffic{Up: 1000, Down: 1000})
	for range trafficSamples {
		h.add(api.Traffic{Up: 1, Down: 1})
	}
	dl, ul := h.graphs(120)
	want := strings.Repeat("█", trafficSamples)
	if dl != want || ul != want {
		t.Fatalf("old sample distorted the chart or history exceeded its limit: %q %q", dl, ul)
	}
}

func TestStatusLiveTrafficShowsRatesTotalsAndSparklines(t *testing.T) {
	m := flowModel(&Fake{})
	for _, down := range []int64{0, 1024, 2048} {
		update(m, apiMsg{key: "status", val: api.Status{State: "running", Traffic: &api.Traffic{
			Down: down, Up: 512, DownloadTotal: 2 << 20, UploadTotal: 3 << 10,
		}}})
	}
	view := ansi.Strip(m.View())
	for _, want := range []string{"Live traffic", "↓ 2.0 KiB/s", "↑ 512 B/s", "Session ↓ 2.0 MiB", "↑ 3.0 KiB", "dl ▁▄█", "ul ███"} {
		if !strings.Contains(view, want) {
			t.Fatalf("traffic panel lacks %q:\n%s", want, view)
		}
	}
	update(m, apiMsg{key: "status", val: api.Status{State: "stopped"}})
	view = ansi.Strip(m.View())
	if !strings.Contains(view, "↓ —") || strings.Contains(view, "KiB/s") || !strings.Contains(view, "dl ▁▄█") {
		t.Fatalf("stopping must clear the rate without dropping history:\n%s", view)
	}
}
