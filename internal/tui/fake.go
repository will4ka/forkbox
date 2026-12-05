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
	}
	Err error
	// EventsFunc, when set, is used by Events instead of blocking forever.
	EventsFunc func(ctx context.Context, handle func(api.Event) error) error

	Calls []string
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
