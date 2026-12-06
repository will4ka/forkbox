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

// Parse decodes YAML over Default(name) and normalizes the result. src labels
// parse errors, usually the file name.
func Parse(data []byte, name, src string) (*Profile, error) {
	p := Default(name)
	if err := yaml.Unmarshal(data, p); err != nil {
		return nil, fmt.Errorf("%s: %w", src, err)
	}
	// The file stem is the profile's identity: it names the file, the state
	// pointer and the cache. A stray name field inside the document must not
	// point the daemon at a file that does not exist.
	p.Name = name
	Normalize(p)
	return p, nil
}
