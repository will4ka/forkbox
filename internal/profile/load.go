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

// DocumentName is the name field written in the document, empty when the
// document does not name itself. Callers that save under a fixed file name
// use it to reject a document that names another profile.
func DocumentName(data []byte) string {
	var head struct {
		Name string `yaml:"name"`
	}
	if err := yaml.Unmarshal(data, &head); err != nil {
		return ""
	}
	return head.Name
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
