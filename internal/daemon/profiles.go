package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"forklient/internal/api"
	"forklient/internal/configgen"
	"forklient/internal/profile"
	"forklient/internal/subscription"
)

// profileNames lists the profile file stems in sorted order.
func (d *Daemon) profileNames() ([]string, error) {
	entries, err := os.ReadDir(d.paths.ProfilesDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		names = append(names, strings.TrimSuffix(e.Name(), ".yaml"))
	}
	sort.Strings(names)
	return names, nil
}

func (d *Daemon) loadProfile(name string) (*profile.Profile, error) {
	file := d.paths.ProfileFile(name)
	p, err := profile.Load(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, api.Fail(api.CodeNotFound, err, "profile %q not found", name)
		}
		return nil, api.Fail(api.CodeInvalid, err, "profile %q: %v", name, err)
	}
	return p, nil
}

func (d *Daemon) activeProfile() (*profile.Profile, error) {
	d.mu.Lock()
	name := d.st.ActiveProfile
	d.mu.Unlock()
	if name == "" {
		return nil, api.Fail(api.CodeNotFound, nil, "no active profile")
	}
	return d.loadProfile(name)
}

// cacheID mirrors subscription.Fetcher's on-disk id sanitizing.
func cacheID(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	s := strings.Trim(b.String(), ".")
	if s == "" {
		return "sub"
	}
	return s
}

func (d *Daemon) bodyPath(id string) string {
	return filepath.Join(d.paths.CacheDir(), cacheID(id)+".body")
}

func (d *Daemon) metaPath(id string) string {
	return filepath.Join(d.paths.CacheDir(), cacheID(id)+".json")
}

// profileBodies loads the cached subscription bodies of a profile.
func (d *Daemon) profileBodies(p *profile.Profile) map[string][]byte {
	bodies := map[string][]byte{}
	for _, s := range p.Subscriptions {
		if data, err := os.ReadFile(d.bodyPath(s.ID)); err == nil && len(data) > 0 {
			bodies[s.ID] = data
		}
	}
	return bodies
}

func (d *Daemon) revision(p *profile.Profile) string {
	rev, err := configgen.Revision(p, d.profileBodies(p), p.Core, d.coreVersion(p.Core))
	if err != nil {
		return ""
	}
	return rev
}

func fileETag(file string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (d *Daemon) profileDoc(p *profile.Profile) (api.ProfileDoc, error) {
	file := d.paths.ProfileFile(p.Name)
	data, err := os.ReadFile(file)
	if err != nil {
		return api.ProfileDoc{}, err
	}
	d.mu.Lock()
	active := d.st.ActiveProfile == p.Name
	d.mu.Unlock()
	return api.ProfileDoc{
		Name:     p.Name,
		YAML:     string(data),
		Revision: d.revision(p),
		ETag:     fileETag(file),
		Active:   active,
	}, nil
}

// Profiles lists every profile with its revision and dirty flag.
func (d *Daemon) Profiles(ctx context.Context) (api.ProfilesList, error) {
	names, err := d.profileNames()
	if err != nil {
		return api.ProfilesList{}, api.Fail(api.CodeInternal, err, "list profiles")
	}
	d.mu.Lock()
	active := d.st.ActiveProfile
	applied := d.st.AppliedRevision
	d.mu.Unlock()
	out := api.ProfilesList{Active: active, Items: []api.ProfileSummary{}}
	for _, name := range names {
		p, err := d.loadProfile(name)
		if err != nil {
			continue
		}
		rev := d.revision(p)
		item := api.ProfileSummary{
			Name:        p.Name,
			Description: p.Description,
			Core:        p.Core,
			Revision:    rev,
			Active:      name == active,
		}
		if name == active {
			item.Dirty = rev != "" && rev != applied
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// CreateProfile creates a default or cloned profile without activating it.
func (d *Daemon) CreateProfile(ctx context.Context, req api.CreateProfileRequest) (api.ProfileDoc, error) {
	if err := profile.ValidateName(req.Name); err != nil {
		return api.ProfileDoc{}, api.Fail(api.CodeInvalid, err, "%v", err)
	}
	file := d.paths.ProfileFile(req.Name)
	if _, err := os.Stat(file); err == nil {
		return api.ProfileDoc{}, api.Fail(api.CodeConflict, nil, "profile %q already exists", req.Name)
	}
	var p *profile.Profile
	if req.Clone != "" {
		src, err := d.loadProfile(req.Clone)
		if err != nil {
			return api.ProfileDoc{}, err
		}
		p = src
		p.Name = req.Name
		p.Description = ""
	} else {
		p = profile.Default(req.Name)
		d.mu.Lock()
		if d.st.DefaultCore != "" {
			p.Core = d.st.DefaultCore
		}
		d.mu.Unlock()
	}
	if err := profile.Save(file, p); err != nil {
		return api.ProfileDoc{}, api.Fail(api.CodeInvalid, err, "%v", err)
	}
	return d.profileDoc(p)
}

// Profile returns one profile document.
func (d *Daemon) Profile(ctx context.Context, name string) (api.ProfileDoc, error) {
	p, err := d.loadProfile(name)
	if err != nil {
		return api.ProfileDoc{}, err
	}
	return d.profileDoc(p)
}

// SaveProfile writes a profile only; the running core is not touched.
func (d *Daemon) SaveProfile(ctx context.Context, name string, yamlText []byte, ifMatch string) (api.ProfileDoc, error) {
	file := d.paths.ProfileFile(name)
	if _, err := os.Stat(file); err != nil {
		return api.ProfileDoc{}, api.Fail(api.CodeNotFound, err, "profile %q not found", name)
	}
	if ifMatch != "" && ifMatch != fileETag(file) {
		return api.ProfileDoc{}, api.Fail(api.CodeConflict, nil, "profile %q was modified", name)
	}
	p, err := profile.Parse(yamlText, name, file)
	if err != nil {
		return api.ProfileDoc{}, api.Fail(api.CodeInvalid, err, "%v", err)
	}
	// Parse takes the identity from the file name, so a foreign name in the
	// document is checked here, before it is silently rewritten.
	if docName := profile.DocumentName(yamlText); docName != "" && docName != name {
		return api.ProfileDoc{}, api.Fail(api.CodeInvalid, nil, "profile name %q does not match %q", docName, name)
	}
	if err := profile.Validate(p); err != nil {
		return api.ProfileDoc{}, api.Fail(api.CodeInvalid, err, "%v", err)
	}
	if err := profile.Save(file, p); err != nil {
		return api.ProfileDoc{}, api.Fail(api.CodeInvalid, err, "%v", err)
	}
	return d.profileDoc(p)
}

// DeleteProfile removes a profile file; the active profile cannot be deleted.
func (d *Daemon) DeleteProfile(ctx context.Context, name string) error {
	d.mu.Lock()
	active := d.st.ActiveProfile == name
	d.mu.Unlock()
	if active {
		return api.Fail(api.CodeConflict, nil, "cannot delete the active profile")
	}
	file := d.paths.ProfileFile(name)
	if _, err := os.Stat(file); err != nil {
		return api.Fail(api.CodeNotFound, err, "profile %q not found", name)
	}
	if err := os.Remove(file); err != nil {
		return api.Fail(api.CodeInternal, err, "delete profile %q", name)
	}
	return nil
}

// ActivateProfile switches the active profile and restarts the core if it was
// running.
func (d *Daemon) ActivateProfile(ctx context.Context, name string) (api.Status, error) {
	d.applyMu.Lock()
	defer d.applyMu.Unlock()
	p, err := d.loadProfile(name)
	if err != nil {
		return api.Status{}, err
	}
	d.mu.Lock()
	wasRunning := d.st.Running
	eng := d.eng
	d.mu.Unlock()
	if wasRunning && eng != nil {
		if err := eng.Stop(ctx); err != nil {
			return api.Status{}, api.Fail(api.CodeInternal, err, "stop core")
		}
	}
	d.mu.Lock()
	d.st.ActiveProfile = name
	d.saveStateLocked()
	d.mu.Unlock()
	if wasRunning {
		if _, err := d.applyLocked(ctx, p); err != nil {
			st, _ := d.Status(ctx)
			return st, err
		}
	}
	d.publishState()
	return d.Status(ctx)
}

// ActiveProfile returns the document of the active profile.
func (d *Daemon) ActiveProfile(ctx context.Context) (api.ProfileDoc, error) {
	p, err := d.activeProfile()
	if err != nil {
		return api.ProfileDoc{}, err
	}
	return d.profileDoc(p)
}

// SaveActiveProfile saves the active profile document.
func (d *Daemon) SaveActiveProfile(ctx context.Context, yamlText []byte, ifMatch string) (api.ProfileDoc, error) {
	d.mu.Lock()
	name := d.st.ActiveProfile
	d.mu.Unlock()
	if name == "" {
		return api.ProfileDoc{}, api.Fail(api.CodeNotFound, nil, "no active profile")
	}
	return d.SaveProfile(ctx, name, yamlText, ifMatch)
}

// ValidateProfile parses and validates a profile document, then renders it to
// report warnings without touching the core.
func (d *Daemon) ValidateProfile(ctx context.Context, yamlText []byte) (api.ValidateResult, error) {
	res := api.ValidateResult{}
	p, err := profile.Parse(yamlText, "validate", "profile")
	if err != nil {
		res.Errors = append(res.Errors, err.Error())
		return res, nil
	}
	if err := profile.Validate(p); err != nil {
		res.Errors = append(res.Errors, err.Error())
		return res, nil
	}
	subNodes := map[string][]subscription.Node{}
	for _, s := range p.Subscriptions {
		body, err := os.ReadFile(d.bodyPath(s.ID))
		if err != nil {
			subNodes[s.ID] = nil
			continue
		}
		nodes, _, perr := subscription.ParseBody(body)
		if perr != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("subscription %s: %v", s.ID, perr))
			subNodes[s.ID] = nil
			continue
		}
		subNodes[s.ID] = nodes
	}
	ad, ok := d.adapters[p.Core]
	if !ok {
		res.Warnings = append(res.Warnings, fmt.Sprintf("unsupported core %s has no adapter yet", p.Core))
		res.OK = true
		return res, nil
	}
	build, berr := configgen.Build(p, subNodes, configgen.Options{
		Adapter:     ad,
		CoreVersion: d.coreVersion(p.Core),
		RunDir:      d.paths.CoreRunDir(p.Core),
		RuleSetDir:  d.paths.RuleSetsDir(),
		CacheFile:   filepath.Join(d.paths.CacheDir(), "cache.db"),
	})
	if berr != nil {
		res.Warnings = append(res.Warnings, berr.Error())
		res.OK = true
		return res, nil
	}
	res.Warnings = append(res.Warnings, build.Warnings...)
	if missing := d.missingRuleSets(build.Config); len(missing) > 0 {
		res.Warnings = append(res.Warnings, "missing rule sets: "+strings.Join(missing, ", "))
	}
	res.OK = true
	return res, nil
}
