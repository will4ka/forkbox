// Package mihomo renders profiles for the Mihomo core (MetaCubeX/mihomo,
// formerly Clash.Meta). Mihomo speaks YAML, not sing-box JSON: the renderer
// converts the profile, the resolved node outbounds and the compiled routing
// rules into a clash-style config, degrading what the core cannot express.
package mihomo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"forkbox/internal/core"
	"forkbox/internal/profile"
)

// Core is the core name used by profiles and the manifest.
const Core = "mihomo"

// checkTimeout bounds a core validation run.
// checkTimeout is longer than for the other cores: the first check on a
// booted system also downloads GeoIP.dat and GeoSite.dat when the profile
// has GEOIP/GEOSITE rules.
const checkTimeout = 2 * time.Minute

// stderrLimit caps the core stderr text in a Check error.
const stderrLimit = 4096

// errNilProfile is returned by Render without a profile.
var errNilProfile = errors.New("mihomo: nil profile")

type adapter struct {
	name string
	caps core.Caps
}

// Adapters returns the mihomo adapter.
func Adapters() []core.Adapter {
	return []core.Adapter{adapter{name: Core, caps: caps()}}
}

func (a adapter) Name() string { return a.name }

func (a adapter) Capabilities() core.Caps { return a.caps }

// Args starts the core. The config lives in the core run directory; the same
// directory is passed as -d so mihomo can cache geo data next to the config.
func (a adapter) Args(cfgPath string) []string {
	return []string{"-d", filepath.Dir(cfgPath), "-f", cfgPath}
}

// CheckArgs validates the config without starting the core. The home
// directory is the run directory, as in Args: without -d mihomo would create
// ~/.config/mihomo, which is read-only under the systemd sandbox, and would
// keep GeoIP.dat/GeoSite.dat outside the run directory.
func (a adapter) CheckArgs(cfgPath string) []string {
	return []string{"-t", "-d", filepath.Dir(cfgPath), "-f", cfgPath}
}

// Render renders the profile for this core.
func (a adapter) Render(in core.RenderInput) ([]byte, []string, error) {
	return render(a, in)
}

// Check runs the core binary in test mode. The output tail is part of the
// error, because the core owns the config semantics. Both streams are kept:
// mihomo reports a bad config on stdout, sing-box and xray on stderr.
func (a adapter) Check(bin, cfgPath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, a.CheckArgs(cfgPath)...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(out.String())
		if len(msg) > stderrLimit {
			msg = msg[:stderrLimit] + "..."
		}
		if msg == "" {
			return fmt.Errorf("%s: check failed: %w", a.name, err)
		}
		return fmt.Errorf("%s: check failed: %w: %s", a.name, err, msg)
	}
	return nil
}

// caps: tun, local ports, clash API, delay test. Every balancing strategy has
// a proxy-group equivalent (url-test, fallback, load-balance). GeoSRS is false
// because mihomo reads .dat geodata, never sing-box .srs files.
func caps() core.Caps {
	return core.Caps{
		TUN:   true,
		Mixed: true,
		Strategies: map[profile.Strategy]core.Support{
			profile.Fastest:    core.Exact,
			profile.RoundRobin: core.Exact,
			profile.Sticky:     core.Exact,
			profile.Failover:   core.Exact,
		},
		Stats:     core.StatsClash,
		DelayTest: true,
		GeoSRS:    false,
	}
}
