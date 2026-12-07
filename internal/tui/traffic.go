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
	rates := fmt.Sprintf("↓ %s   ↑ %s", dl, ul)
	totals := fmt.Sprintf("Session ↓ %s   ↑ %s", dlTotal, ulTotal)
	if h < 4 {
		return []string{styleBold.Render("Live traffic"), rates, styleDim.Render(totals)}
	}
	leftW := max(ansi.StringWidth(rates), ansi.StringWidth(totals))
	if graphW := w - 4 - leftW - 7; graphW > 0 && m.traffic.count > 0 {
		down, up := m.traffic.graphs(graphW)
		rates = padWidth(rates, leftW) + "    " + styleFocused.Render("dl "+down)
		totals = styleDim.Render(padWidth(totals, leftW)) + "    " + styleOK.Render("ul "+up)
	} else {
		totals = styleDim.Render(totals)
	}
	return splitLines(renderBox("Live traffic", w, h, []string{rates, totals}))
}
