package profile

import (
	"bytes"
	"fmt"

	"gopkg.in/yaml.v3"

	"forklient/internal/state"
)

// Save normalizes and validates the profile, then writes it atomically.
// An invalid profile leaves the target file untouched.
func Save(file string, p *Profile) error {
	Normalize(p)
	if err := Validate(p); err != nil {
		return fmt.Errorf("profile: invalid: %w", err)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(p); err != nil {
		return fmt.Errorf("profile: marshal: %w", err)
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("profile: marshal: %w", err)
	}
	return state.WriteFile(file, buf.Bytes(), 0o640)
}
