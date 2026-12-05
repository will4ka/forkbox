package profile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// D returns the duration as a time.Duration.
func (d Duration) D() time.Duration { return time.Duration(d) }

// String renders the duration the same way time.Duration does ("3m0s").
func (d Duration) String() string { return time.Duration(d).String() }

// MarshalYAML emits the duration as a Go duration string.
func (d Duration) MarshalYAML() (any, error) { return time.Duration(d).String(), nil }

// UnmarshalYAML accepts "3m"/"24h" strings, bare seconds, null or empty.
func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := durationFromYAML(n)
	if err != nil {
		return err
	}
	*d = v
	return nil
}

func durationFromYAML(n *yaml.Node) (Duration, error) {
	if n.Kind != yaml.ScalarNode {
		return 0, fmt.Errorf("invalid duration: expected scalar, got %s", n.Tag)
	}
	if n.Tag == "!!null" {
		return 0, nil
	}
	if n.Tag != "!!str" {
		if secs, err := strconv.ParseFloat(strings.TrimSpace(n.Value), 64); err == nil {
			return Duration(secs * float64(time.Second)), nil
		}
	}
	s := strings.TrimSpace(n.Value)
	if s == "" {
		return 0, nil
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q: %w", s, err)
	}
	return Duration(v), nil
}

// MarshalJSON emits the duration as a JSON string ("3m0s").
func (d Duration) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON accepts strings, bare seconds, null or empty.
func (d *Duration) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*d = 0
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return fmt.Errorf("invalid duration: %w", err)
		}
		s = strings.TrimSpace(s)
		if s == "" {
			*d = 0
			return nil
		}
		v, err := time.ParseDuration(s)
		if err != nil {
			return fmt.Errorf("invalid duration %q: %w", s, err)
		}
		*d = Duration(v)
		return nil
	}
	var secs float64
	if err := json.Unmarshal(b, &secs); err != nil {
		return fmt.Errorf("invalid duration %s", string(b))
	}
	*d = Duration(secs * float64(time.Second))
	return nil
}
