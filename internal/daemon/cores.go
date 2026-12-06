package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"forkbox/internal/api"
	"forkbox/internal/core"
)

// Cores lists the manifest cores and their installed versions.
func (d *Daemon) Cores(ctx context.Context) (api.CoresList, error) {
	list, err := d.inst.List()
	if err != nil {
		return api.CoresList{}, api.Fail(api.CodeInternal, err, "list cores")
	}
	out := api.CoresList{Items: []api.CoreInfo{}}
	for _, cs := range list {
		out.Items = append(out.Items, coreInfo(cs))
		if cs.Core.Recommended {
			out.Recommended = cs.Core.Name
		}
	}
	defs, err := d.customCoreDefs()
	if err != nil {
		return api.CoresList{}, api.Fail(api.CodeInternal, err, "list custom cores")
	}
	for _, def := range defs {
		out.Items = append(out.Items, d.customCoreInfo(def))
	}
	return out, nil
}

func coreInfo(cs core.CoreStatus) api.CoreInfo {
	info := api.CoreInfo{
		Name:         cs.Core.Name,
		Title:        cs.Core.Title,
		Repo:         cs.Core.Repo,
		Version:      cs.Core.Version,
		License:      cs.Core.License,
		Recommended:  cs.Core.Recommended,
		Experimental: cs.Core.Experimental,
		Features:     append([]string(nil), cs.Core.Features...),
		Current:      cs.Current,
		Installed:    []string{},
	}
	want := strings.TrimPrefix(cs.Core.Version, "v")
	found := false
	for _, in := range cs.Installed {
		info.Installed = append(info.Installed, in.Version)
		if in.Version == want {
			found = true
		}
	}
	info.UpdateAvailable = cs.Core.Version != "" && !found
	return info
}

func (d *Daemon) coreInfoByName(name string) (api.CoreInfo, error) {
	list, err := d.inst.List()
	if err != nil {
		return api.CoreInfo{}, err
	}
	for _, cs := range list {
		if cs.Core.Name == name {
			return coreInfo(cs), nil
		}
	}
	return api.CoreInfo{Name: name}, nil
}

// InstallCore starts a core-install job.
func (d *Daemon) InstallCore(ctx context.Context, name string, req api.InstallCoreRequest) (api.JobRef, error) {
	return d.coreInstallJob(ctx, api.JobCoreInstall, name, req)
}

// UpdateCore starts a core-update job installing the manifest release.
func (d *Daemon) UpdateCore(ctx context.Context, name string) (api.JobRef, error) {
	return d.coreInstallJob(ctx, api.JobCoreUpdate, name, api.InstallCoreRequest{})
}

func (d *Daemon) coreInstallJob(ctx context.Context, kind, name string, req api.InstallCoreRequest) (api.JobRef, error) {
	if def, ok := d.customCore(name); ok {
		return d.customInstallJob(ctx, kind, def)
	}
	if _, ok := d.manifest.Get(name); !ok {
		return api.JobRef{}, api.Fail(api.CodeNotFound, nil, "core %q not found in the manifest", name)
	}
	j := d.newJob(kind)
	go func() {
		in := *d.inst
		var installed *core.Installed
		var err error
		switch {
		case len(req.Data) > 0:
			tmpDir := filepath.Join(d.paths.CoresDir(), ".tmp")
			if mkErr := os.MkdirAll(tmpDir, 0o750); mkErr != nil {
				d.fail(j, mkErr)
				return
			}
			suffix, _ := randomHex(4)
			file := filepath.Join(tmpDir, "upload-"+suffix)
			if wErr := os.WriteFile(file, req.Data, 0o600); wErr != nil {
				d.fail(j, wErr)
				return
			}
			defer os.Remove(file)
			installed, err = in.InstallFile(context.Background(), name, file)
		case req.File != "":
			installed, err = in.InstallFile(context.Background(), name, req.File)
		default:
			in.OnProgress = func(p core.Progress) {
				d.progress(j, api.Progress{
					ID: name, Stage: p.Stage, Downloaded: p.Downloaded, Total: p.Total,
				})
			}
			installed, err = in.Install(context.Background(), name, "")
		}
		if err != nil {
			d.fail(j, err)
			return
		}
		d.mu.Lock()
		delete(d.versions, name)
		d.mu.Unlock()
		if installed != nil {
			d.progress(j, api.Progress{ID: name, Stage: "switch", Done: true})
		}
		info, infoErr := d.coreInfoByName(name)
		if infoErr != nil {
			d.fail(j, infoErr)
			return
		}
		d.publishState()
		d.done(j, info)
	}()
	return api.JobRef{JobID: j.ID}, nil
}

// SetDefaultCore selects the core used for new profiles.
func (d *Daemon) SetDefaultCore(ctx context.Context, name string) error {
	if _, ok := d.manifest.Get(name); !ok {
		if _, custom := d.customCore(name); !custom {
			return api.Fail(api.CodeNotFound, nil, "core %q not found in the manifest", name)
		}
	}
	d.mu.Lock()
	d.st.DefaultCore = name
	d.saveStateLocked()
	d.mu.Unlock()
	return nil
}

// RemoveCoreVersion deletes one installed version unless it is current.
func (d *Daemon) RemoveCoreVersion(ctx context.Context, name, version string) error {
	err := d.inst.Remove(name, version)
	if err == nil {
		d.mu.Lock()
		delete(d.versions, name)
		d.mu.Unlock()
		return nil
	}
	if errors.Is(err, core.ErrCurrentVersion) {
		return api.Fail(api.CodeConflict, err, "%v", err)
	}
	if errors.Is(err, os.ErrNotExist) {
		return api.Fail(api.CodeNotFound, err, "core %s version %s is not installed", name, version)
	}
	return api.Fail(api.CodeInternal, err, "remove core version")
}
