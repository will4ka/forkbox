// Package singbox renders profiles for the sing-box core family: sing-box-lx,
// upstream sing-box and hiddify-sing-box. One renderer, gated by Caps: the
// profile strategy matrix decides which fields a core gets.
package singbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"forkbox/internal/core"
	"forkbox/internal/profile"
)

// Core names used by profiles and the manifest.
const (
	CoreLX       = "sing-box-lx"
	CoreUpstream = "sing-box"
	CoreHiddify  = "hiddify-sing-box"
)

// checkTimeout bounds a core validation run.
const checkTimeout = 30 * time.Second

// stderrLimit caps the core stderr text in a Check error.
const stderrLimit = 4096

type adapter struct {
	name string
	caps core.Caps
}

// Adapters returns the sing-box family adapters, recommended core first.
func Adapters() []core.Adapter {
	return []core.Adapter{
		adapter{name: CoreLX, caps: capsLX()},
		adapter{name: CoreUpstream, caps: capsUpstream()},
		adapter{name: CoreHiddify, caps: capsHiddify()},
	}
}

func (a adapter) Name() string { return a.name }

func (a adapter) Capabilities() core.Caps { return a.caps }

// Args starts the core with the rendered config.
func (a adapter) Args(cfgPath string) []string { return []string{"run", "-c", cfgPath} }

// CheckArgs validates the config without starting the core.
func (a adapter) CheckArgs(cfgPath string) []string { return []string{"check", "-c", cfgPath} }

// Render renders the profile for this core.
func (a adapter) Render(in core.RenderInput) ([]byte, []string, error) {
	return render(a, in)
}

// Check runs the core binary in check mode. The stderr tail is part of the
// error, because the core owns the config semantics.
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

func capsLX() core.Caps {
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
		GeoSRS:    true,
	}
}

func capsUpstream() core.Caps {
	return core.Caps{
		TUN:   true,
		Mixed: true,
		Strategies: map[profile.Strategy]core.Support{
			profile.Fastest:    core.Exact,
			profile.RoundRobin: core.Unsupported,
			profile.Sticky:     core.Unsupported,
			profile.Failover:   core.Unsupported,
		},
		Stats:     core.StatsClash,
		DelayTest: true,
		GeoSRS:    true,
	}
}

func capsHiddify() core.Caps {
	return core.Caps{
		TUN:   true,
		Mixed: true,
		Strategies: map[profile.Strategy]core.Support{
			profile.Fastest:    core.Exact,
			profile.RoundRobin: core.Exact,
			profile.Sticky:     core.Exact,
			profile.Failover:   core.Unsupported,
		},
		Stats:     core.StatsClash,
		DelayTest: true,
		GeoSRS:    true,
	}
}

// errNilProfile is returned by Render without a profile.
var errNilProfile = errors.New("singbox: nil profile")
