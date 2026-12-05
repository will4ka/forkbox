// Package state persists the daemon's active profile pointer and applied
// revision. It depends on no other internal package.
package state

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// State is the content of state.yaml.
type State struct {
	ActiveProfile   string    `yaml:"active_profile"`
	AppliedRevision string    `yaml:"applied_revision"`
	Core            string    `yaml:"core"`
	CoreVersion     string    `yaml:"core_version"`
	// Running says whether the VPN should be up: the daemon restores the
	// last applied config on start when it is true. Down clears it.
	Running bool `yaml:"running"`
	// ClashSecret is the shared secret of the core clash API; generated once.
	ClashSecret string `yaml:"clash_secret,omitempty"`
	// DefaultCore is the core used for new profiles; empty means sing-box-lx.
	DefaultCore string    `yaml:"default_core,omitempty"`
	UpdatedAt   time.Time `yaml:"updated_at"`
}

// Load reads the state file. A missing file yields an empty state.
func Load(file string) (*State, error) {
	s := &State{}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("state: read %s: %w", file, err)
	}
	if err := yaml.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("state: parse %s: %w", file, err)
	}
	return s, nil
}

// Save writes the state atomically with the current UTC timestamp.
func Save(file string, s *State) error {
	if s == nil {
		return errors.New("state: nil state")
	}
	s.UpdatedAt = time.Now().UTC()
	data, err := yaml.Marshal(s)
	if err != nil {
		return fmt.Errorf("state: marshal: %w", err)
	}
	return WriteFile(file, data, 0o640)
}

// Dirty reports whether a non-empty revision differs from the applied one.
func (s *State) Dirty(revision string) bool {
	return revision != "" && s.AppliedRevision != revision
}
