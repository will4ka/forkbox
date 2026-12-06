package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"forklient/internal/api"
)

// API is the slice of the Control API the TUI needs. The TUI never reads
// state files: everything comes through this seam, which also makes the
// screens testable with a fake.
type API interface {
	Status(ctx context.Context) (api.Status, error)
	Nodes(ctx context.Context) ([]api.Node, error)
	DeleteNode(ctx context.Context, name string) error
	Groups(ctx context.Context) ([]api.Group, error)
	Profiles(ctx context.Context) (api.ProfilesList, error)
	Cores(ctx context.Context) (api.CoresList, error)
	Connections(ctx context.Context) ([]api.Connection, error)

	Apply(ctx context.Context) (api.ApplyResult, error)
	Up(ctx context.Context) (api.ApplyResult, error)
	Down(ctx context.Context) (api.Status, error)
	Restart(ctx context.Context) (api.ApplyResult, error)

	ActivateProfile(ctx context.Context, name string) (api.Status, error)
	SelectNode(ctx context.Context, group, tag string) error
	TestNodes(ctx context.Context, tags []string) (api.JobRef, error)
	InstallCore(ctx context.Context, name string) (api.JobRef, error)
	UpdateCore(ctx context.Context, name string) (api.JobRef, error)
	RemoveCoreVersion(ctx context.Context, name, version string) error
	SetDefaultCore(ctx context.Context, name string) error
	CloseConnection(ctx context.Context, id string) error

	// Profile documents and subscriptions for the editing screens.
	Profile(ctx context.Context, name string) (api.ProfileDoc, error)
	ActiveProfileDoc(ctx context.Context) (api.ProfileDoc, error)
	CreateProfile(ctx context.Context, name, clone string) (api.ProfileDoc, error)
	SaveProfile(ctx context.Context, name, yamlText, ifMatch string) (api.ProfileDoc, error)
	DeleteProfile(ctx context.Context, name string) error
	ValidateProfile(ctx context.Context, yamlText string) (api.ValidateResult, error)

	Subscriptions(ctx context.Context) ([]api.SubscriptionInfo, error)
	AddSubscription(ctx context.Context, url, id string) (api.SubscriptionInfo, error)
	UpdateSubscription(ctx context.Context, id string) (api.SubscriptionInfo, error)
	DeleteSubscription(ctx context.Context, id string) error

	// Geo rule-sets and installed rule-set files for the Routing tab.
	GeoCatalog(ctx context.Context) (api.GeoCatalog, error)
	GeoDownload(ctx context.Context, ids []string) (api.JobRef, error)
	RuleSets(ctx context.Context) ([]api.RuleSetInfo, error)
	UpdateRuleSets(ctx context.Context, ids []string) (api.JobRef, error)
	DeleteRuleSet(ctx context.Context, id string) error

	Logs(ctx context.Context, n int, sources []string) ([]api.LogEntry, error)
	Events(ctx context.Context, handle func(api.Event) error) error
}

// clientAPI is the production implementation on top of *api.Client.
type clientAPI struct{ c *api.Client }

// NewClientAPI adapts a Control API client to the TUI seam.
func NewClientAPI(c *api.Client) API { return &clientAPI{c: c} }

func (r *clientAPI) Status(ctx context.Context) (api.Status, error) {
	return api.Get[api.Status](ctx, r.c, api.PathStatus)
}

func (r *clientAPI) Nodes(ctx context.Context) ([]api.Node, error) {
	return api.Get[[]api.Node](ctx, r.c, api.PathNodes)
}

func (r *clientAPI) DeleteNode(ctx context.Context, name string) error {
	path := fmt.Sprintf(api.PathNode, url.PathEscape(name))
	_, err := api.Delete[struct{}](ctx, r.c, path)
	return err
}

func (r *clientAPI) Groups(ctx context.Context) ([]api.Group, error) {
	return api.Get[[]api.Group](ctx, r.c, api.PathGroups)
}

func (r *clientAPI) Profiles(ctx context.Context) (api.ProfilesList, error) {
	return api.Get[api.ProfilesList](ctx, r.c, api.PathProfiles)
}

func (r *clientAPI) Cores(ctx context.Context) (api.CoresList, error) {
	return api.Get[api.CoresList](ctx, r.c, api.PathCores)
}

func (r *clientAPI) Connections(ctx context.Context) ([]api.Connection, error) {
	return api.Get[[]api.Connection](ctx, r.c, api.PathConnections)
}

func (r *clientAPI) Apply(ctx context.Context) (api.ApplyResult, error) {
	return api.Post[api.ApplyResult](ctx, r.c, api.PathApply, nil)
}

func (r *clientAPI) Up(ctx context.Context) (api.ApplyResult, error) {
	return api.Post[api.ApplyResult](ctx, r.c, api.PathUp, nil)
}

func (r *clientAPI) Down(ctx context.Context) (api.Status, error) {
	return api.Post[api.Status](ctx, r.c, api.PathDown, nil)
}

func (r *clientAPI) Restart(ctx context.Context) (api.ApplyResult, error) {
	return api.Post[api.ApplyResult](ctx, r.c, api.PathRestart, nil)
}

func (r *clientAPI) ActivateProfile(ctx context.Context, name string) (api.Status, error) {
	path := fmt.Sprintf(api.PathProfileActivate, url.PathEscape(name))
	return api.Post[api.Status](ctx, r.c, path, nil)
}

func (r *clientAPI) SelectNode(ctx context.Context, group, tag string) error {
	path := fmt.Sprintf(api.PathGroupSelect, url.PathEscape(group))
	_, err := api.Post[struct{}](ctx, r.c, path, map[string]string{"name": tag})
	return err
}

func (r *clientAPI) TestNodes(ctx context.Context, tags []string) (api.JobRef, error) {
	return api.Post[api.JobRef](ctx, r.c, api.PathNodesTest, api.NodeTestRequest{Tags: tags})
}

func (r *clientAPI) InstallCore(ctx context.Context, name string) (api.JobRef, error) {
	path := fmt.Sprintf(api.PathCoreInstall, url.PathEscape(name))
	return api.Post[api.JobRef](ctx, r.c, path, api.InstallCoreRequest{})
}

func (r *clientAPI) UpdateCore(ctx context.Context, name string) (api.JobRef, error) {
	path := fmt.Sprintf(api.PathCoreUpdate, url.PathEscape(name))
	return api.Post[api.JobRef](ctx, r.c, path, nil)
}

func (r *clientAPI) RemoveCoreVersion(ctx context.Context, name, version string) error {
	path := fmt.Sprintf(api.PathCoreVersion, url.PathEscape(name), url.PathEscape(version))
	_, err := api.Delete[struct{}](ctx, r.c, path)
	return err
}

func (r *clientAPI) SetDefaultCore(ctx context.Context, name string) error {
	path := fmt.Sprintf(api.PathCoreDefault, url.PathEscape(name))
	_, err := api.Post[struct{}](ctx, r.c, path, nil)
	return err
}

func (r *clientAPI) CloseConnection(ctx context.Context, id string) error {
	path := fmt.Sprintf(api.PathConnection, url.PathEscape(id))
	_, err := api.Delete[struct{}](ctx, r.c, path)
	return err
}

func (r *clientAPI) Logs(ctx context.Context, n int, sources []string) ([]api.LogEntry, error) {
	q := url.Values{}
	q.Set("n", fmt.Sprint(n))
	if len(sources) > 0 {
		for i, s := range sources {
			if i > 0 {
				q.Set("source", q.Get("source")+","+s)
			} else {
				q.Set("source", s)
			}
		}
	}
	path := api.PathLogs + "?" + q.Encode()
	return api.Get[[]api.LogEntry](ctx, r.c, path)
}

func (r *clientAPI) Events(ctx context.Context, handle func(api.Event) error) error {
	return r.c.Events(ctx, handle)
}

func (r *clientAPI) Profile(ctx context.Context, name string) (api.ProfileDoc, error) {
	path := fmt.Sprintf(api.PathProfileByName, url.PathEscape(name))
	return api.Get[api.ProfileDoc](ctx, r.c, path)
}

func (r *clientAPI) ActiveProfileDoc(ctx context.Context) (api.ProfileDoc, error) {
	return api.Get[api.ProfileDoc](ctx, r.c, api.PathProfile)
}

func (r *clientAPI) CreateProfile(ctx context.Context, name, clone string) (api.ProfileDoc, error) {
	return api.Post[api.ProfileDoc](ctx, r.c, api.PathProfiles, api.CreateProfileRequest{Name: name, Clone: clone})
}

// SaveProfile sends the document as a JSON envelope around the YAML text (the
// server accepts that and raw YAML alike) and carries the If-Match revision
// in the header, so a concurrent edit is a 409 instead of a silent overwrite.
func (r *clientAPI) SaveProfile(ctx context.Context, name, yamlText, ifMatch string) (api.ProfileDoc, error) {
	path := fmt.Sprintf(api.PathProfileByName, url.PathEscape(name))
	hdr := map[string]string{}
	if ifMatch != "" {
		hdr["If-Match"] = `"` + ifMatch + `"`
	}
	var out api.ProfileDoc
	err := r.c.DoWith(ctx, http.MethodPut, path, hdr, api.ProfileDoc{YAML: yamlText}, &out)
	return out, err
}

func (r *clientAPI) DeleteProfile(ctx context.Context, name string) error {
	path := fmt.Sprintf(api.PathProfileByName, url.PathEscape(name))
	_, err := api.Delete[struct{}](ctx, r.c, path)
	return err
}

func (r *clientAPI) ValidateProfile(ctx context.Context, yamlText string) (api.ValidateResult, error) {
	return api.Post[api.ValidateResult](ctx, r.c, api.PathProfileValidate, api.ProfileDoc{YAML: yamlText})
}

func (r *clientAPI) Subscriptions(ctx context.Context) ([]api.SubscriptionInfo, error) {
	return api.Get[[]api.SubscriptionInfo](ctx, r.c, api.PathSubscriptions)
}

func (r *clientAPI) AddSubscription(ctx context.Context, url, id string) (api.SubscriptionInfo, error) {
	return api.Post[api.SubscriptionInfo](ctx, r.c, api.PathSubscriptions, api.SubscriptionAdd{URL: url, ID: id})
}

func (r *clientAPI) UpdateSubscription(ctx context.Context, id string) (api.SubscriptionInfo, error) {
	path := fmt.Sprintf(api.PathSubUpdate, url.PathEscape(id))
	return api.Post[api.SubscriptionInfo](ctx, r.c, path, nil)
}

func (r *clientAPI) DeleteSubscription(ctx context.Context, id string) error {
	path := fmt.Sprintf(api.PathSubscription, url.PathEscape(id))
	_, err := api.Delete[struct{}](ctx, r.c, path)
	return err
}

// GeoCatalog lists the known geo rule-sets with their install state.
func (r *clientAPI) GeoCatalog(ctx context.Context) (api.GeoCatalog, error) {
	return api.Get[api.GeoCatalog](ctx, r.c, api.PathGeoCatalog)
}

// GeoDownload starts a job downloading the rule-sets with the given ids.
func (r *clientAPI) GeoDownload(ctx context.Context, ids []string) (api.JobRef, error) {
	items := make([]api.GeoRef, 0, len(ids))
	for _, id := range ids {
		items = append(items, api.GeoRef{Code: id})
	}
	return api.Post[api.JobRef](ctx, r.c, api.PathGeoDownload, api.GeoDownloadRequest{Items: items})
}

// RuleSets lists the installed .srs rule-set files.
func (r *clientAPI) RuleSets(ctx context.Context) ([]api.RuleSetInfo, error) {
	return api.Get[[]api.RuleSetInfo](ctx, r.c, api.PathRuleSets)
}

// UpdateRuleSets starts a job refreshing the given or all installed rule-sets.
func (r *clientAPI) UpdateRuleSets(ctx context.Context, ids []string) (api.JobRef, error) {
	return api.Post[api.JobRef](ctx, r.c, api.PathRuleSetsUpdate, api.UpdateRuleSetsRequest{IDs: ids})
}

// DeleteRuleSet removes an installed rule-set that no profile uses.
func (r *clientAPI) DeleteRuleSet(ctx context.Context, id string) error {
	path := fmt.Sprintf(api.PathRuleSet, url.PathEscape(id))
	_, err := api.Delete[struct{}](ctx, r.c, path)
	return err
}
