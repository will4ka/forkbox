package tui

import (
	"fmt"
	"strings"

	"forkbox/internal/api"
	"github.com/charmbracelet/x/ansi"
)

const trafficSamples = 60

type trafficHistory struct {
	samples [trafficSamples]api.Traffic
	next    int
	count   int
}

func (h *trafficHistory) add(t api.Traffic) {
	h.samples[h.next] = t
	h.next = (h.next + 1) % len(h.samples)
	h.count = min(h.count+1, len(h.samples))
}

func (h *trafficHistory) graphs(width int) (string, string) {
	width = min(max(width, 0), h.count)
	var down, up [trafficSamples]int64
	for i := range width {
		s := h.samples[(h.next-width+i+trafficSamples)%trafficSamples]
		down[i], up[i] = s.Down, s.Up
	}
	return sparkline(down[:width]), sparkline(up[:width])
}

func sparkline(samples []int64) string {
	bars := []rune("▁▂▃▄▅▆▇█")
	var peak int64
	for _, rate := range samples {
		peak = max(peak, rate)
	}
	var out strings.Builder
	for _, rate := range samples {
		level := 0
		if peak > 0 && rate > 0 {
			level = int(float64(rate) / float64(peak) * float64(len(bars)-1))
		}
		out.WriteRune(bars[level])
	}
	return out.String()
}

func (m *Model) liveTrafficLines(w, h int) []string {
	dl, ul, dlTotal, ulTotal := "—", "—", "—", "—"
	if t := m.status.Traffic; t != nil && !m.coreStopped() {
		dl, ul = formatRate(t.Down), formatRate(t.Up)
		dlTotal, ulTotal = formatBytes(t.DownloadTotal), formatBytes(t.UploadTotal)
	}
	rates := styleKey.Render("↓") + " " + dl + "   " + styleOK.Render("↑") + " " + ul
	totals := "Session " + styleKey.Render("↓") + " " + dlTotal + "   " + styleOK.Render("↑") + " " + ulTotal
	head := styleSection.Render("Live traffic")
	if m.traffic.count == 0 || h < 4 {
		return []string{head, rates, styleDim.Render(totals)}
	}
	plain := fmt.Sprintf("↓ %s   ↑ %s", dl, ul)
	graphW := w - 10 - ansi.StringWidth(plain)
	if graphW < 3 {
		return []string{head, rates, styleDim.Render(totals)}
	}
	down, up := m.traffic.graphs(graphW)
	return []string{
		head,
		rates + "    " + styleFocused.Render("dl "+down),
		styleDim.Render(totals) + "    " + styleOK.Render("ul "+up),
	}
}
