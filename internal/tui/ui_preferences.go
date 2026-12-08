package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"

	"forkbox/internal/state"
)

type uiPreferences struct {
	Blocks []layoutBlock `yaml:"blocks"`
	// HideHints switches off the action bar; absent means shown.
	HideHints bool `yaml:"hide_hints,omitempty"`
}

func (m *Model) initDashboardPreferences() {
	if !m.opts.PersistLayout {
		return
	}
	dir, err := os.UserConfigDir()
	if err == nil {
		m.dashboardPath = filepath.Join(dir, "forkbox", "ui.yaml")
		err = m.readDashboardPreferences()
	}
	if err != nil {
		m.setErrText(fmt.Sprintf("Load UI layout: %v", err))
	}
}

func (m *Model) readDashboardPreferences() error {
	data, err := os.ReadFile(m.dashboardPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var prefs uiPreferences
	if err := yaml.Unmarshal(data, &prefs); err != nil {
		return err
	}
	sort.SliceStable(prefs.Blocks, func(i, j int) bool { return prefs.Blocks[i].Order < prefs.Blocks[j].Order })
	known := make(map[string]bool, len(dashboardBlocks))
	for _, b := range m.dashboardLayout {
		known[b.ID] = true
	}
	var layout []layoutBlock
	for _, b := range append(prefs.Blocks, m.dashboardLayout...) {
		if known[b.ID] {
			delete(known, b.ID)
			b.Order = len(layout) + 1
			layout = append(layout, b)
		}
	}
	m.dashboardLayout = layout
	m.hideHints = prefs.HideHints
	return nil
}

func (m *Model) saveDashboardPreferences(layout []layoutBlock) error {
	if !m.opts.PersistLayout {
		return nil
	}
	if m.dashboardPath == "" {
		return errors.New("no user configuration directory")
	}
	data, err := yaml.Marshal(uiPreferences{Blocks: layout, HideHints: m.hideHints})
	if err != nil {
		return err
	}
	return state.WriteFile(m.dashboardPath, data, 0o600)
}
