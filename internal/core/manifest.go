package core

import (
	_ "embed"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed manifest.yaml
var manifestYAML []byte

// Platform is one downloadable artifact of a core release.
type Platform struct {
	Asset  string `yaml:"asset"`
	SHA256 string `yaml:"sha256"`
	Size   int64  `yaml:"size"`
}

// Core is a manifest entry: a core release with one artifact per platform.
type Core struct {
	Name         string              `yaml:"name"`
	Title        string              `yaml:"title"`
	Repo         string              `yaml:"repo"`
	Version      string              `yaml:"version"`
	License      string              `yaml:"license"`
	Recommended  bool                `yaml:"recommended"`
	Experimental bool                `yaml:"experimental"`
	Features     []string            `yaml:"features"`
	Platforms    map[string]Platform `yaml:"platforms"`
	Binary       string              `yaml:"binary"`
	VersionArgs  []string            `yaml:"version_args"`
}

// Manifest is the embedded list of installable cores.
type Manifest struct {
	Version int    `yaml:"version"`
	Cores   []Core `yaml:"cores"`
}

// LoadManifest parses the embedded manifest.
func LoadManifest() (*Manifest, error) { return parseManifest(manifestYAML) }

func parseManifest(data []byte) (*Manifest, error) {
	var m Manifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	if len(m.Cores) == 0 {
		return nil, errors.New("manifest has no cores")
	}
	return &m, nil
}

// Get returns the named core from the manifest.
func (m *Manifest) Get(name string) (Core, bool) {
	for _, c := range m.Cores {
		if c.Name == name {
			return c, true
		}
	}
	return Core{}, false
}

// PlatformKey maps the running architecture to a manifest platform key.
func PlatformKey() (string, error) {
	switch runtime.GOARCH {
	case "amd64":
		return "linux-amd64", nil
	case "arm64":
		return "linux-arm64", nil
	}
	return "", fmt.Errorf("unsupported architecture %q", runtime.GOARCH)
}

// DownloadURL is the release download URL of the platform artifact.
func (c Core) DownloadURL(p Platform) string {
	return "https://github.com/" + c.Repo + "/releases/download/" + c.Version + "/" + p.Asset
}

// ParseCoreVersion extracts the core version from a version command output.
// It accepts both "sing-box version 1.14.7-lx.48" and
// "Xray 26.11.9 (Xray, Penetrates Everything.) ...".
func ParseCoreVersion(output string) (string, error) {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		return "", errors.New("empty version output")
	}
	fields := strings.Fields(lines[0])
	for i, f := range fields {
		tok := strings.Trim(f, "()[],;:")
		if strings.EqualFold(tok, "version") && i+1 < len(fields) {
			v := strings.Trim(fields[i+1], "()[],;:")
			if looksLikeVersion(v) {
				return v, nil
			}
		}
	}
	for _, f := range fields {
		tok := strings.Trim(f, "()[],;:")
		if looksLikeVersion(tok) {
			return tok, nil
		}
	}
	return "", fmt.Errorf("no version in output %q", lines[0])
}

func looksLikeVersion(s string) bool {
	// Some cores print a decorated version line; the tag keeps its prefix.
	if strings.HasPrefix(s, "v") || strings.HasPrefix(s, "V") {
		s = s[1:]
	}
	i := strings.IndexByte(s, '.')
	if i <= 0 || i == len(s)-1 {
		return false
	}
	for _, r := range s[:i] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s[i+1] >= '0' && s[i+1] <= '9'
}
