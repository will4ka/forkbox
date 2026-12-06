package tui

import (
	"context"
	"strings"
	"sync"

	"forklient/internal/api"
)

// Fake is a scripted API implementation for tests. Every call is recorded in
// Calls as "Method" or "Method:arg1:arg2".
type Fake struct {
	mu  sync.Mutex
	Set struct {
		Status      api.Status
		Nodes       []api.Node
		Groups      []api.Group
		Profiles    api.ProfilesList
		Cores       api.CoresList
		Connections []api.Connection
		Logs        []api.LogEntry
		Apply       api.ApplyResult
		Job         api.JobRef
		Doc         api.ProfileDoc
		Validate    api.ValidateResult
		Subs        []api.SubscriptionInfo
		Catalog     api.GeoCatalog
		RuleSets    []api.RuleSetInfo
	}
	Err error
	// EventsFunc, when set, is used by Events instead of blocking forever.
	EventsFunc func(ctx context.Context, handle func(api.Event) error) error

	Calls []string
	// Saved collects the documents written by SaveProfile in call order, and
	// Validated the texts sent to ValidateProfile.
	Saved     []SavedDoc
	Validated []string
}

// SavedDoc is one document written through the fake.
type SavedDoc struct {
	Name    string
	YAML    string
	IfMatch string
}

func (f *Fake) record(s string) {
	f.mu.Lock()
	f.Calls = append(f.Calls, s)
	f.mu.Unlock()
}

// Called reports whether a call with the given prefix was recorded.
func (f *Fake) Called(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.Calls {
		if c == prefix || strings.HasPrefix(c, prefix+":") {
			return true
		}
	}
	return false
}

func (f *Fake) Status(context.Context) (api.Status, error) {
	f.record("Status")
	return f.Set.Status, f.Err
}

func (f *Fake) Nodes(context.Context) ([]api.Node, error) {
	f.record("Nodes")
	return f.Set.Nodes, f.Err
}

func (f *Fake) DeleteNode(_ context.Context, name string) error {
	f.record("DeleteNode:" + name)
	return f.Err
}

func (f *Fake) Groups(context.Context) ([]api.Group, error) {
	f.record("Groups")
	return f.Set.Groups, f.Err
}

func (f *Fake) Profiles(context.Context) (api.ProfilesList, error) {
	f.record("Profiles")
	return f.Set.Profiles, f.Err
}

func (f *Fake) Cores(context.Context) (api.CoresList, error) {
	f.record("Cores")
	return f.Set.Cores, f.Err
}

func (f *Fake) Connections(context.Context) ([]api.Connection, error) {
	f.record("Connections")
	return f.Set.Connections, f.Err
}

func (f *Fake) Apply(context.Context) (api.ApplyResult, error) {
	f.record("Apply")
	return f.Set.Apply, f.Err
}

func (f *Fake) Up(context.Context) (api.ApplyResult, error) {
	f.record("Up")
	return f.Set.Apply, f.Err
}

func (f *Fake) Down(context.Context) (api.Status, error) {
	f.record("Down")
	return f.Set.Status, f.Err
}

func (f *Fake) Restart(context.Context) (api.ApplyResult, error) {
	f.record("Restart")
	return f.Set.Apply, f.Err
}

func (f *Fake) ActivateProfile(_ context.Context, name string) (api.Status, error) {
	f.record("ActivateProfile:" + name)
	return f.Set.Status, f.Err
}

func (f *Fake) SelectNode(_ context.Context, group, tag string) error {
	f.record("SelectNode:" + group + ":" + tag)
	return f.Err
}

func (f *Fake) TestNodes(_ context.Context, tags []string) (api.JobRef, error) {
	f.record("TestNodes:" + strings.Join(tags, ","))
	return f.Set.Job, f.Err
}

func (f *Fake) InstallCore(_ context.Context, name string) (api.JobRef, error) {
	f.record("InstallCore:" + name)
	return f.Set.Job, f.Err
}

func (f *Fake) UpdateCore(_ context.Context, name string) (api.JobRef, error) {
	f.record("UpdateCore:" + name)
	return f.Set.Job, f.Err
}

func (f *Fake) RemoveCoreVersion(_ context.Context, name, version string) error {
	f.record("RemoveCoreVersion:" + name + ":" + version)
	return f.Err
}

func (f *Fake) SetDefaultCore(_ context.Context, name string) error {
	f.record("SetDefaultCore:" + name)
	return f.Err
}

func (f *Fake) CloseConnection(_ context.Context, id string) error {
	f.record("CloseConnection:" + id)
	return f.Err
}

func (f *Fake) Logs(_ context.Context, n int, sources []string) ([]api.LogEntry, error) {
	f.record("Logs")
	return f.Set.Logs, f.Err
}

func (f *Fake) Events(ctx context.Context, handle func(api.Event) error) error {
	f.record("Events")
	if f.EventsFunc != nil {
		return f.EventsFunc(ctx, handle)
	}
	<-ctx.Done()
	return ctx.Err()
}

func (f *Fake) Profile(_ context.Context, name string) (api.ProfileDoc, error) {
	f.record("Profile:" + name)
	return f.Set.Doc, f.Err
}

func (f *Fake) ActiveProfileDoc(context.Context) (api.ProfileDoc, error) {
	f.record("ActiveProfileDoc")
	return f.Set.Doc, f.Err
}

func (f *Fake) CreateProfile(_ context.Context, name, clone string) (api.ProfileDoc, error) {
	f.record("CreateProfile:" + name + ":" + clone)
	return f.Set.Doc, f.Err
}

func (f *Fake) SaveProfile(_ context.Context, name, yamlText, ifMatch string) (api.ProfileDoc, error) {
	f.record("SaveProfile:" + name)
	f.mu.Lock()
	f.Saved = append(f.Saved, SavedDoc{Name: name, YAML: yamlText, IfMatch: ifMatch})
	f.mu.Unlock()
	return f.Set.Doc, f.Err
}

func (f *Fake) DeleteProfile(_ context.Context, name string) error {
	f.record("DeleteProfile:" + name)
	return f.Err
}

func (f *Fake) ValidateProfile(_ context.Context, yamlText string) (api.ValidateResult, error) {
	f.record("ValidateProfile")
	f.mu.Lock()
	f.Validated = append(f.Validated, yamlText)
	f.mu.Unlock()
	return f.Set.Validate, f.Err
}

func (f *Fake) Subscriptions(context.Context) ([]api.SubscriptionInfo, error) {
	f.record("Subscriptions")
	return f.Set.Subs, f.Err
}

func (f *Fake) AddSubscription(_ context.Context, url, id string) (api.SubscriptionInfo, error) {
	f.record("AddSubscription:" + url + ":" + id)
	return api.SubscriptionInfo{ID: id, URL: url}, f.Err
}

func (f *Fake) UpdateSubscription(_ context.Context, id string) (api.SubscriptionInfo, error) {
	f.record("UpdateSubscription:" + id)
	return api.SubscriptionInfo{ID: id}, f.Err
}

func (f *Fake) DeleteSubscription(_ context.Context, id string) error {
	f.record("DeleteSubscription:" + id)
	return f.Err
}

func (f *Fake) GeoCatalog(context.Context) (api.GeoCatalog, error) {
	f.record("GeoCatalog")
	return f.Set.Catalog, f.Err
}

func (f *Fake) GeoDownload(_ context.Context, ids []string) (api.JobRef, error) {
	f.record("GeoDownload:" + strings.Join(ids, ","))
	return f.Set.Job, f.Err
}

func (f *Fake) RuleSets(context.Context) ([]api.RuleSetInfo, error) {
	f.record("RuleSets")
	return f.Set.RuleSets, f.Err
}

func (f *Fake) UpdateRuleSets(_ context.Context, ids []string) (api.JobRef, error) {
	f.record("UpdateRuleSets:" + strings.Join(ids, ","))
	return f.Set.Job, f.Err
}

func (f *Fake) DeleteRuleSet(_ context.Context, id string) error {
	f.record("DeleteRuleSet:" + id)
	return f.Err
}
