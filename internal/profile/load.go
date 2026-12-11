package profile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Load reads a profile file over the defaults of its file stem, then
// normalizes it. Fields absent from the file keep their default values.
func Load(file string) (*Profile, error) {
	stem := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return Parse(data, stem, file)
}

// legacyProfile carries the fields dropped from Profile so old documents
// still load: their single useful bit — the group strategy and probe
// settings — migrates into Balancing.
type legacyProfile struct {
	Groups []Group `yaml:"groups"`
}

// Parse decodes YAML over Default(name) and normalizes the result. src labels
// parse errors, usually the file name.
func Parse(data []byte, name, src string) (*Profile, error) {
	p := Default(name)
	if err := yaml.Unmarshal(data, p); err != nil {
		return nil, fmt.Errorf("%s: %w", src, err)
	}
	// Migrate the legacy groups section: the fastest-pinned group (or the
	// first one) supplies the strategy and probe settings. Members are
	// dropped on purpose — every node of the profile participates. An
	// explicit balancing section in the document wins over the legacy one.
	var legacy legacyProfile
	if err := yaml.Unmarshal(data, &legacy); err == nil && len(legacy.Groups) > 0 {
		var doc struct {
			Balancing yaml.Node `yaml:"balancing"`
		}
		explicitBalancing := false
		if err := yaml.Unmarshal(data, &doc); err == nil {
			explicitBalancing = doc.Balancing.Kind != 0
		}
		if !explicitBalancing {
			g := legacy.Groups[0]
			for _, cand := range legacy.Groups {
				if cand.Strategy == Fastest {
					g = cand
					break
				}
			}
			p.Balancing = Balancing{Strategy: g.Strategy, Test: g.Test, Balancer: g.Balancer}
		}
	}
	// The file stem is the profile's identity: it names the file, the state
	// pointer and the cache. A stray name field inside the document must not
	// point the daemon at a file that does not exist.
	p.Name = name
	Normalize(p)
	return p, nil
}
