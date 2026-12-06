// Package paths holds every filesystem location the client uses.
//
// The daemon is the only writer; CLI and TUI never touch these files directly.
// Tests override the three roots instead of the system locations.
package paths

import "path/filepath"

// Paths is the three writable roots of the client. Default returns the system
// layout (/etc/forklient, /var/lib/forklient, /run/forklient).
type Paths struct {
	ConfigDir string // profiles live under profiles/ here
	DataDir   string // state, cores, caches, rule-sets
	RunDir    string // control socket and per-core runtime dirs
}

// Default returns the production layout.
func Default() Paths {
	return Paths{ConfigDir: "/etc/forklient", DataDir: "/var/lib/forklient", RunDir: "/run/forklient"}
}

// ProfilesDir is where profile YAML files are stored.
func (p Paths) ProfilesDir() string { return filepath.Join(p.ConfigDir, "profiles") }

// ProfileFile is the YAML file of the named profile.
func (p Paths) ProfileFile(name string) string { return filepath.Join(p.ProfilesDir(), name+".yaml") }

// StateFile holds the active profile pointer and the applied revision.
func (p Paths) StateFile() string { return filepath.Join(p.DataDir, "state.yaml") }

// CoresDir holds downloaded cores, one directory per core.
func (p Paths) CoresDir() string { return filepath.Join(p.DataDir, "cores") }

// CacheDir holds subscription bodies and last-good.json.
func (p Paths) CacheDir() string { return filepath.Join(p.DataDir, "cache") }

// LastGood is the saved core binary + config used for rollback.
func (p Paths) LastGood() string { return filepath.Join(p.CacheDir(), "last-good.json") }

// RuleSetsDir holds downloaded .srs files shared by all profiles.
func (p Paths) RuleSetsDir() string { return filepath.Join(p.DataDir, "rule-sets") }

// SocketPath is the Control API unix socket.
func (p Paths) SocketPath() string { return filepath.Join(p.RunDir, "control.sock") }

// CoreDir holds all installed versions of one core.
func (p Paths) CoreDir(name string) string { return filepath.Join(p.CoresDir(), name) }

// CoreCurrent is the symlink to the active version of a core.
func (p Paths) CoreCurrent(name string) string { return filepath.Join(p.CoreDir(name), "current") }

// CoreRunDir is the runtime directory of a running core (config.json, logs).
func (p Paths) CoreRunDir(name string) string { return filepath.Join(p.RunDir, "cores", name) }
