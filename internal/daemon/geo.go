package daemon

import (
	"context"

	"forklient/internal/api"
	"forklient/internal/geo"
	"forklient/internal/routing"
)

// GeoCatalog lists the embedded countries and categories with install state.
func (d *Daemon) GeoCatalog(ctx context.Context) (api.GeoCatalog, error) {
	installed, err := d.geoDL.List()
	if err != nil {
		return api.GeoCatalog{}, api.Fail(api.CodeInternal, err, "list rule sets")
	}
	byID := map[string]geo.Installed{}
	for _, it := range installed {
		byID[it.ID] = it
	}
	item := func(it geo.Item, code string) api.GeoItem {
		out := api.GeoItem{
			ID:     it.ID,
			Code:   code,
			Kind:   string(it.Kind),
			Title:  it.Title,
			Source: it.Source,
			TLD:    it.TLD,
			Approx: it.Approx,
		}
		if u, ok := d.catalog.URL(it.ID); ok {
			out.URL = u
		}
		if in, ok := byID[it.ID]; ok {
			out.Installed = true
			out.Size = in.Size
			t := in.ModTime
			out.ModTime = &t
			out.Stale = in.Stale
		}
		return out
	}
	out := api.GeoCatalog{Countries: []api.GeoItem{}, Categories: []api.GeoItem{}}
	for _, c := range d.catalog.Countries {
		out.Countries = append(out.Countries, item(c.Domains, c.Code), item(c.IPs, c.Code))
	}
	for _, c := range d.catalog.Categories {
		code := c.ID
		it := c.Item
		if it.Title == "" {
			it.Title = c.Title
		}
		out.Categories = append(out.Categories, item(it, code))
	}
	return out, nil
}

// GeoDownload starts a job downloading the requested rule sets.
func (d *Daemon) GeoDownload(ctx context.Context, req api.GeoDownloadRequest) (api.JobRef, error) {
	var ids []string
	var warnings []string
	for _, ref := range req.Items {
		if it, ok := d.catalog.Item(ref.Code); ok {
			ids = append(ids, it.ID)
			continue
		}
		country, ok := d.catalog.Country(ref.Code)
		if !ok {
			warnings = append(warnings, "unknown geo item "+ref.Code)
			continue
		}
		kinds := ref.Kinds
		if len(kinds) == 0 {
			kinds = []string{"domains", "ips"}
		}
		for _, kind := range kinds {
			switch kind {
			case "domains":
				ids = append(ids, country.Domains.ID)
			case "ips":
				ids = append(ids, country.IPs.ID)
			default:
				warnings = append(warnings, "unknown kind "+kind+" for "+ref.Code)
			}
		}
	}
	j := d.newJob(api.JobGeoDownload)
	go func() {
		dl := *d.geoDL
		dl.OnProgress = func(p geo.Progress) {
			d.progress(j, api.Progress{
				ID: p.ID, Downloaded: p.Downloaded, Total: p.Total, Done: p.Done,
			})
		}
		results, derr := dl.Download(context.Background(), ids)
		installed := []string{}
		failed := map[string]string{}
		for _, r := range results {
			if r.Err != nil {
				failed[r.ID] = r.Err.Error()
				continue
			}
			installed = append(installed, r.ID)
		}
		payload := map[string]any{
			"installed": installed,
			"errors":    failed,
			"warnings":  warnings,
		}
		if len(ids) > 0 && len(failed) == len(ids) {
			d.fail(j, derr)
			return
		}
		if derr != nil {
			payload["error"] = derr.Error()
		}
		d.done(j, payload)
	}()
	return api.JobRef{JobID: j.ID}, nil
}

// RuleSets lists installed SRS files.
func (d *Daemon) RuleSets(ctx context.Context) ([]api.RuleSetInfo, error) {
	list, err := d.geoDL.List()
	if err != nil {
		return nil, api.Fail(api.CodeInternal, err, "list rule sets")
	}
	out := make([]api.RuleSetInfo, 0, len(list))
	for _, it := range list {
		out = append(out, api.RuleSetInfo{
			ID: it.ID, Path: it.Path, Size: it.Size, ModTime: it.ModTime, Stale: it.Stale,
		})
	}
	return out, nil
}

// UpdateRuleSets starts a job updating the given or all installed rule sets.
func (d *Daemon) UpdateRuleSets(ctx context.Context, req api.UpdateRuleSetsRequest) (api.JobRef, error) {
	ids := append([]string(nil), req.IDs...)
	if len(ids) == 0 {
		list, err := d.geoDL.List()
		if err != nil {
			return api.JobRef{}, api.Fail(api.CodeInternal, err, "list rule sets")
		}
		for _, it := range list {
			ids = append(ids, it.ID)
		}
	}
	j := d.newJob(api.JobRuleSetsUpdate)
	go func() {
		dl := *d.geoDL
		dl.OnProgress = func(p geo.Progress) {
			d.progress(j, api.Progress{
				ID: p.ID, Downloaded: p.Downloaded, Total: p.Total, Done: p.Done,
			})
		}
		results, derr := dl.Download(context.Background(), ids)
		updated := []string{}
		failed := map[string]string{}
		for _, r := range results {
			if r.Err != nil {
				failed[r.ID] = r.Err.Error()
				continue
			}
			updated = append(updated, r.ID)
		}
		if len(ids) > 0 && len(failed) == len(ids) {
			d.fail(j, derr)
			return
		}
		d.done(j, map[string]any{"updated": updated, "errors": failed})
	}()
	return api.JobRef{JobID: j.ID}, nil
}

// DeleteRuleSet removes an unused rule set.
func (d *Daemon) DeleteRuleSet(ctx context.Context, id string) error {
	names, err := d.profileNames()
	if err != nil {
		return api.Fail(api.CodeInternal, err, "list profiles")
	}
	for _, name := range names {
		p, err := d.loadProfile(name)
		if err != nil {
			continue
		}
		for _, rs := range p.RuleSets {
			if rs.ID == id {
				return api.Fail(api.CodeConflict, nil, "rule set is used by profile %s", name)
			}
		}
		compiled, err := routing.Compile(p.Routing.Rules, routing.CompileOptions{
			Catalog: d.catalog,
			DNSTag:  func(routing.Rule) (string, error) { return "direct", nil },
		})
		if err != nil {
			continue
		}
		for _, used := range compiled.RuleSets {
			if used == id {
				return api.Fail(api.CodeConflict, nil, "rule set is used by profile %s", name)
			}
		}
	}
	if err := d.geoDL.Delete(id); err != nil {
		return api.Fail(api.CodeInvalid, err, "%v", err)
	}
	return nil
}
