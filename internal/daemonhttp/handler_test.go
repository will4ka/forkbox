package daemonhttp

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"forkbox/internal/api"
)

// fakeService is an api.Service whose behaviour is just enough for the route
// round-trips; err makes every method fail with an injected error.
type fakeService struct {
	hub *api.Hub

	mu        sync.Mutex
	err       error
	profiles  map[string]api.ProfileDoc
	active    string
	logs      []api.LogEntry
	jobs      map[string]api.Job
	installed []byte
	selected  map[string]string
	// deletedNodes collects the names passed to DeleteNode.
	deletedNodes []string
	// custom collects custom core definitions saved through the API.
	custom map[string]api.CustomCoreDef
}

func newFake() *fakeService {
	return &fakeService{
		hub:      api.NewHub(16),
		profiles: map[string]api.ProfileDoc{},
		jobs:     map[string]api.Job{"job-1": {ID: "job-1", Kind: api.JobNodesTest, State: api.JobDone}},
		selected: map[string]string{},
		custom:   map[string]api.CustomCoreDef{},
	}
}

func (f *fakeService) errNow() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *fakeService) setErr(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
}

func etagOf(yaml string) string {
	sum := sha256.Sum256([]byte(yaml))
	return hex.EncodeToString(sum[:])
}

func (f *fakeService) doc(name, yaml string) api.ProfileDoc {
	return api.ProfileDoc{
		Name:     name,
		YAML:     yaml,
		ETag:     etagOf(yaml),
		Revision: etagOf(yaml)[:8],
		Active:   name == f.active,
	}
}

func (f *fakeService) Up(ctx context.Context) (api.ApplyResult, error) {
	if err := f.errNow(); err != nil {
		return api.ApplyResult{}, err
	}
	return api.ApplyResult{OK: true, Revision: "r1"}, nil
}

func (f *fakeService) Down(ctx context.Context) (api.Status, error) {
	if err := f.errNow(); err != nil {
		return api.Status{}, err
	}
	return api.Status{State: "stopped"}, nil
}

func (f *fakeService) Restart(ctx context.Context) (api.ApplyResult, error) {
	if err := f.errNow(); err != nil {
		return api.ApplyResult{}, err
	}
	return api.ApplyResult{OK: true, Revision: "r2"}, nil
}

func (f *fakeService) Apply(ctx context.Context) (api.ApplyResult, error) {
	if err := f.errNow(); err != nil {
		return api.ApplyResult{}, err
	}
	return api.ApplyResult{OK: true, Revision: "r3"}, nil
}

func (f *fakeService) Status(ctx context.Context) (api.Status, error) {
	if err := f.errNow(); err != nil {
		return api.Status{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return api.Status{State: "running", ActiveProfile: f.active, Revision: "r1"}, nil
}

func (f *fakeService) Nodes(ctx context.Context) ([]api.Node, error) {
	if err := f.errNow(); err != nil {
		return nil, err
	}
	return []api.Node{{Tag: "a", Name: "A"}}, nil
}

func (f *fakeService) TestNodes(ctx context.Context, req api.NodeTestRequest) (api.JobRef, error) {
	if err := f.errNow(); err != nil {
		return api.JobRef{}, err
	}
	return api.JobRef{JobID: "job-1"}, nil
}

func (f *fakeService) Groups(ctx context.Context) ([]api.Group, error) {
	if err := f.errNow(); err != nil {
		return nil, err
	}
	return []api.Group{{Tag: "g", Selected: "a"}}, nil
}

func (f *fakeService) DeleteNode(ctx context.Context, name string) error {
	if err := f.errNow(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletedNodes = append(f.deletedNodes, name)
	return nil
}

func (f *fakeService) SelectNode(ctx context.Context, group, tag string) error {
	if err := f.errNow(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.selected[group] = tag
	return nil
}

func (f *fakeService) Connections(ctx context.Context) ([]api.Connection, error) {
	if err := f.errNow(); err != nil {
		return nil, err
	}
	return []api.Connection{{ID: "c1", Host: "example"}}, nil
}

func (f *fakeService) CloseConnection(ctx context.Context, id string) error {
	return f.errNow()
}

func (f *fakeService) Job(ctx context.Context, id string) (api.Job, error) {
	if err := f.errNow(); err != nil {
		return api.Job{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	job, ok := f.jobs[id]
	if !ok {
		return api.Job{}, api.Fail(api.CodeNotFound, nil, "job %q", id)
	}
	return job, nil
}

func (f *fakeService) Profiles(ctx context.Context) (api.ProfilesList, error) {
	if err := f.errNow(); err != nil {
		return api.ProfilesList{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := api.ProfilesList{Active: f.active}
	for _, doc := range f.profiles {
		out.Items = append(out.Items, api.ProfileSummary{Name: doc.Name, Active: doc.Active})
	}
	return out, nil
}

func (f *fakeService) CreateProfile(ctx context.Context, req api.CreateProfileRequest) (api.ProfileDoc, error) {
	if err := f.errNow(); err != nil {
		return api.ProfileDoc{}, err
	}
	if req.Name == "" {
		return api.ProfileDoc{}, api.Fail(api.CodeInvalid, nil, "empty name")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	doc := f.doc(req.Name, "log:\n  level: info\n")
	f.profiles[req.Name] = doc
	return doc, nil
}

func (f *fakeService) Profile(ctx context.Context, name string) (api.ProfileDoc, error) {
	if err := f.errNow(); err != nil {
		return api.ProfileDoc{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	doc, ok := f.profiles[name]
	if !ok {
		return api.ProfileDoc{}, api.Fail(api.CodeNotFound, nil, "profile %q", name)
	}
	return doc, nil
}

func (f *fakeService) SaveProfile(ctx context.Context, name string, yamlText []byte, ifMatch string) (api.ProfileDoc, error) {
	if err := f.errNow(); err != nil {
		return api.ProfileDoc{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	old, ok := f.profiles[name]
	if !ok {
		return api.ProfileDoc{}, api.Fail(api.CodeNotFound, nil, "profile %q", name)
	}
	if ifMatch != "" && ifMatch != old.ETag {
		return api.ProfileDoc{}, api.Fail(api.CodeConflict, nil, "profile %q changed", name)
	}
	doc := f.doc(name, string(yamlText))
	f.profiles[name] = doc
	return doc, nil
}

func (f *fakeService) DeleteProfile(ctx context.Context, name string) error {
	if err := f.errNow(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.profiles[name]; !ok {
		return api.Fail(api.CodeNotFound, nil, "profile %q", name)
	}
	delete(f.profiles, name)
	if f.active == name {
		f.active = ""
	}
	return nil
}

func (f *fakeService) ActivateProfile(ctx context.Context, name string) (api.Status, error) {
	if err := f.errNow(); err != nil {
		return api.Status{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.profiles[name]; !ok {
		return api.Status{}, api.Fail(api.CodeNotFound, nil, "profile %q", name)
	}
	f.active = name
	return api.Status{State: "running", ActiveProfile: name}, nil
}

func (f *fakeService) ActiveProfile(ctx context.Context) (api.ProfileDoc, error) {
	if err := f.errNow(); err != nil {
		return api.ProfileDoc{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	doc, ok := f.profiles[f.active]
	if !ok {
		return api.ProfileDoc{}, api.Fail(api.CodeNotFound, nil, "no active profile")
	}
	return doc, nil
}

func (f *fakeService) SaveActiveProfile(ctx context.Context, yamlText []byte, ifMatch string) (api.ProfileDoc, error) {
	if err := f.errNow(); err != nil {
		return api.ProfileDoc{}, err
	}
	f.mu.Lock()
	name := f.active
	f.mu.Unlock()
	return f.SaveProfile(ctx, name, yamlText, ifMatch)
}

func (f *fakeService) ValidateProfile(ctx context.Context, yamlText []byte) (api.ValidateResult, error) {
	if err := f.errNow(); err != nil {
		return api.ValidateResult{}, err
	}
	return api.ValidateResult{OK: len(yamlText) > 0}, nil
}

func (f *fakeService) Subscriptions(ctx context.Context) ([]api.SubscriptionInfo, error) {
	if err := f.errNow(); err != nil {
		return nil, err
	}
	return []api.SubscriptionInfo{{ID: "s1", Host: "example.org"}}, nil
}

func (f *fakeService) AddSubscription(ctx context.Context, req api.SubscriptionAdd) (api.SubscriptionInfo, error) {
	if err := f.errNow(); err != nil {
		return api.SubscriptionInfo{}, err
	}
	id := req.ID
	if id == "" {
		id = "s2"
	}
	return api.SubscriptionInfo{ID: id, Host: "example.org"}, nil
}

func (f *fakeService) UpdateSubscription(ctx context.Context, id string) (api.SubscriptionInfo, error) {
	if err := f.errNow(); err != nil {
		return api.SubscriptionInfo{}, err
	}
	return api.SubscriptionInfo{ID: id, NodeCount: 3}, nil
}

func (f *fakeService) DeleteSubscription(ctx context.Context, id string) error {
	return f.errNow()
}

func (f *fakeService) GeoCatalog(ctx context.Context) (api.GeoCatalog, error) {
	if err := f.errNow(); err != nil {
		return api.GeoCatalog{}, err
	}
	return api.GeoCatalog{Countries: []api.GeoItem{{ID: "geoip-ru", Code: "RU"}}}, nil
}

func (f *fakeService) GeoDownload(ctx context.Context, req api.GeoDownloadRequest) (api.JobRef, error) {
	if err := f.errNow(); err != nil {
		return api.JobRef{}, err
	}
	return api.JobRef{JobID: "geo-1"}, nil
}

func (f *fakeService) RuleSets(ctx context.Context) ([]api.RuleSetInfo, error) {
	if err := f.errNow(); err != nil {
		return nil, err
	}
	return []api.RuleSetInfo{{ID: "geoip-ru"}}, nil
}

func (f *fakeService) UpdateRuleSets(ctx context.Context, req api.UpdateRuleSetsRequest) (api.JobRef, error) {
	if err := f.errNow(); err != nil {
		return api.JobRef{}, err
	}
	return api.JobRef{JobID: "rs-1"}, nil
}

func (f *fakeService) DeleteRuleSet(ctx context.Context, id string) error {
	return f.errNow()
}

func (f *fakeService) Cores(ctx context.Context) (api.CoresList, error) {
	if err := f.errNow(); err != nil {
		return api.CoresList{}, err
	}
	return api.CoresList{Items: []api.CoreInfo{{Name: "lx"}}, Recommended: "lx"}, nil
}

func (f *fakeService) InstallCore(ctx context.Context, name string, req api.InstallCoreRequest) (api.JobRef, error) {
	if err := f.errNow(); err != nil {
		return api.JobRef{}, err
	}
	f.mu.Lock()
	f.installed = req.Data
	f.mu.Unlock()
	return api.JobRef{JobID: "core-1"}, nil
}

func (f *fakeService) UpdateCore(ctx context.Context, name string) (api.JobRef, error) {
	if err := f.errNow(); err != nil {
		return api.JobRef{}, err
	}
	return api.JobRef{JobID: "core-2"}, nil
}

func (f *fakeService) SetDefaultCore(ctx context.Context, name string) error {
	return f.errNow()
}

func (f *fakeService) RemoveCoreVersion(ctx context.Context, name, version string) error {
	return f.errNow()
}

func (f *fakeService) PutCustomCore(ctx context.Context, def api.CustomCoreDef) (api.CoreInfo, error) {
	if err := f.errNow(); err != nil {
		return api.CoreInfo{}, err
	}
	if def.Name == "" || def.Renderer == "" {
		return api.CoreInfo{}, api.Fail(api.CodeInvalid, nil, "name and renderer are required")
	}
	f.mu.Lock()
	f.custom[def.Name] = def
	f.mu.Unlock()
	return api.CoreInfo{
		Name: def.Name, Title: def.Title, Custom: true, Renderer: def.Renderer,
		Source: def.Source, Path: def.Path, URL: def.URL, Version: "1.0.0",
	}, nil
}

func (f *fakeService) DeleteCustomCore(ctx context.Context, name string) error {
	if err := f.errNow(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.custom[name]; !ok {
		return api.Fail(api.CodeNotFound, nil, "custom core %q not found", name)
	}
	delete(f.custom, name)
	return nil
}

func (f *fakeService) RuntimeConfig(ctx context.Context) (json.RawMessage, error) {
	if err := f.errNow(); err != nil {
		return nil, err
	}
	return json.RawMessage(`{"log":{"level":"info"}}`), nil
}

func (f *fakeService) Snapshot(ctx context.Context) (json.RawMessage, error) {
	if err := f.errNow(); err != nil {
		return nil, err
	}
	return json.RawMessage(`{"version":"test"}`), nil
}

func (f *fakeService) Logs(ctx context.Context, n int, sources []string) ([]api.LogEntry, error) {
	if err := f.errNow(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []api.LogEntry
	for _, entry := range f.logs {
		if len(sources) == 0 || contains(sources, entry.Source) {
			out = append(out, entry)
		}
	}
	if n > 0 && len(out) > n {
		out = out[len(out)-n:]
	}
	return out, nil
}

func (f *fakeService) AddLog(source, format string, args ...any) {
	entry := api.LogEntry{Time: time.Now(), Source: source, Line: strings.TrimSpace(fmt.Sprintf(format, args...))}
	f.mu.Lock()
	f.logs = append(f.logs, entry)
	f.mu.Unlock()
	f.hub.Publish(api.EventLog, entry)
}

func (f *fakeService) Events() *api.Hub { return f.hub }

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

// startServer serves Handler(f) on a real unix socket in a temp dir.
func startServer(t *testing.T, f *fakeService) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "control.sock")
	srv := api.NewServer(api.ServerOptions{SocketPath: sock}, Handler(f))
	if err := srv.Listen(); err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		_ = srv.Close()
	})
	return sock
}

// rawRequest performs one request over the socket with extra headers.
func rawRequest(t *testing.T, sock, method, path string, body io.Reader, hdr map[string]string) *http.Response {
	t.Helper()
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}}
	req, err := http.NewRequest(method, api.BaseURL+path, body)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp
}

func TestStatusAndPower(t *testing.T) {
	f := newFake()
	sock := startServer(t, f)
	ctx := context.Background()
	c := api.NewClient(sock)

	st, err := api.Get[api.Status](ctx, c, api.PathStatus)
	if err != nil || st.State != "running" {
		t.Fatalf("status = %+v, %v", st, err)
	}
	if _, err := api.Post[api.ApplyResult](ctx, c, api.PathUp, nil); err != nil {
		t.Fatalf("up: %v", err)
	}
	if _, err := api.Post[api.ApplyResult](ctx, c, api.PathRestart, nil); err != nil {
		t.Fatalf("restart: %v", err)
	}
	if _, err := api.Post[api.ApplyResult](ctx, c, api.PathApply, nil); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, err := api.Post[api.Status](ctx, c, api.PathDown, nil); err != nil {
		t.Fatalf("down: %v", err)
	}
	if nodes, err := api.Get[[]api.Node](ctx, c, api.PathNodes); err != nil || len(nodes) != 1 {
		t.Fatalf("nodes = %+v, %v", nodes, err)
	}
	if _, err := api.Post[api.JobRef](ctx, c, api.PathNodesTest, api.NodeTestRequest{}); err != nil {
		t.Fatalf("nodes/test: %v", err)
	}
	if _, err := api.Get[[]api.Group](ctx, c, api.PathGroups); err != nil {
		t.Fatalf("groups: %v", err)
	}
	if err := c.Do(ctx, http.MethodPost, "/v1/groups/g/select", map[string]string{"name": "a"}, nil); err != nil {
		t.Fatalf("select: %v", err)
	}
	if f.selected["g"] != "a" {
		t.Fatalf("selected = %q", f.selected["g"])
	}
	if _, err := api.Get[[]api.Connection](ctx, c, api.PathConnections); err != nil {
		t.Fatalf("connections: %v", err)
	}
	if err := c.Do(ctx, http.MethodDelete, "/v1/connections/c1", nil, nil); err != nil {
		t.Fatalf("close connection: %v", err)
	}
}

func TestProfileRoundTrip(t *testing.T) {
	f := newFake()
	sock := startServer(t, f)
	ctx := context.Background()
	c := api.NewClient(sock)

	created, err := api.Post[api.ProfileDoc](ctx, c, api.PathProfiles, api.CreateProfileRequest{Name: "work"})
	if err != nil || created.Name != "work" || created.ETag == "" {
		t.Fatalf("create = %+v, %v", created, err)
	}

	resp := rawRequest(t, sock, http.MethodGet, "/v1/profiles/work", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get status = %d", resp.StatusCode)
	}
	gotETag := resp.Header.Get("ETag")
	if gotETag != `"`+created.ETag+`"` {
		t.Fatalf("etag header = %q, want quoted %q", gotETag, created.ETag)
	}
	var fetched api.ProfileDoc
	if err := json.NewDecoder(resp.Body).Decode(&fetched); err != nil {
		t.Fatalf("decode: %v", err)
	}
	_ = resp.Body.Close()
	if fetched.Name != "work" || fetched.YAML != created.YAML {
		t.Fatalf("fetched = %+v", fetched)
	}

	// Save with the current ETag.
	resp = rawRequest(t, sock, http.MethodPut, "/v1/profiles/work",
		strings.NewReader("log:\n  level: debug\n"),
		map[string]string{"Content-Type": "text/yaml", "If-Match": gotETag})
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("save status = %d body %s", resp.StatusCode, b)
	}
	var saved api.ProfileDoc
	if err := json.NewDecoder(resp.Body).Decode(&saved); err != nil {
		t.Fatalf("decode save: %v", err)
	}
	_ = resp.Body.Close()
	if saved.YAML != "log:\n  level: debug\n" || saved.ETag == created.ETag {
		t.Fatalf("saved = %+v", saved)
	}

	// Stale ETag is a conflict.
	resp = rawRequest(t, sock, http.MethodPut, "/v1/profiles/work",
		strings.NewReader(`{"yaml":"log:\n  level: warn\n"}`),
		map[string]string{"Content-Type": "application/json", "If-Match": gotETag})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale save status = %d", resp.StatusCode)
	}
	var env struct {
		Error api.Error `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode conflict: %v", err)
	}
	_ = resp.Body.Close()
	if env.Error.Code != api.CodeConflict {
		t.Fatalf("conflict code = %q", env.Error.Code)
	}

	if err := c.Do(ctx, http.MethodDelete, "/v1/profiles/work", nil, nil); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := api.Get[api.ProfileDoc](ctx, c, "/v1/profiles/work"); err == nil {
		t.Fatal("deleted profile still readable")
	}
}

func TestProfilesListActivate(t *testing.T) {
	f := newFake()
	sock := startServer(t, f)
	ctx := context.Background()
	c := api.NewClient(sock)

	if _, err := api.Post[api.ProfileDoc](ctx, c, api.PathProfiles, api.CreateProfileRequest{Name: "home"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	list, err := api.Get[api.ProfilesList](ctx, c, api.PathProfiles)
	if err != nil || len(list.Items) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	st, err := api.Post[api.Status](ctx, c, "/v1/profiles/home/activate", nil)
	if err != nil || st.ActiveProfile != "home" {
		t.Fatalf("activate = %+v, %v", st, err)
	}

	resp := rawRequest(t, sock, http.MethodGet, api.PathProfile, nil, nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("ETag") == "" {
		t.Fatalf("active profile status = %d etag %q", resp.StatusCode, resp.Header.Get("ETag"))
	}
	etag := resp.Header.Get("ETag")
	_ = resp.Body.Close()

	resp = rawRequest(t, sock, http.MethodPut, api.PathProfile,
		strings.NewReader("log:\n  level: warn\n"),
		map[string]string{"Content-Type": "text/yaml", "If-Match": etag})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save active status = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	resp = rawRequest(t, sock, http.MethodPost, api.PathProfileValidate,
		strings.NewReader("log:\n  level: warn\n"), map[string]string{"Content-Type": "text/yaml"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("validate status = %d", resp.StatusCode)
	}
	var v api.ValidateResult
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil || !v.OK {
		t.Fatalf("validate = %+v, %v", v, err)
	}
	_ = resp.Body.Close()
}

func TestSubscriptionsGeoRuleSetsCores(t *testing.T) {
	f := newFake()
	sock := startServer(t, f)
	ctx := context.Background()
	c := api.NewClient(sock)

	if _, err := api.Get[[]api.SubscriptionInfo](ctx, c, api.PathSubscriptions); err != nil {
		t.Fatalf("subscriptions: %v", err)
	}
	added, err := api.Post[api.SubscriptionInfo](ctx, c, api.PathSubscriptions, api.SubscriptionAdd{URL: "https://example.org/sub"})
	if err != nil || added.ID == "" {
		t.Fatalf("add subscription = %+v, %v", added, err)
	}
	if updated, err := api.Post[api.SubscriptionInfo](ctx, c, "/v1/subscriptions/s1/update", nil); err != nil || updated.ID != "s1" {
		t.Fatalf("update subscription = %+v, %v", updated, err)
	}
	if err := c.Do(ctx, http.MethodDelete, "/v1/subscriptions/s1", nil, nil); err != nil {
		t.Fatalf("delete subscription: %v", err)
	}

	if cat, err := api.Get[api.GeoCatalog](ctx, c, api.PathGeoCatalog); err != nil || len(cat.Countries) != 1 {
		t.Fatalf("geo catalog = %+v, %v", cat, err)
	}
	if ref, err := api.Post[api.JobRef](ctx, c, api.PathGeoDownload, api.GeoDownloadRequest{}); err != nil || ref.JobID != "geo-1" {
		t.Fatalf("geo download = %+v, %v", ref, err)
	}
	if _, err := api.Get[[]api.RuleSetInfo](ctx, c, api.PathRuleSets); err != nil {
		t.Fatalf("rule sets: %v", err)
	}
	if ref, err := api.Post[api.JobRef](ctx, c, api.PathRuleSetsUpdate, api.UpdateRuleSetsRequest{}); err != nil || ref.JobID != "rs-1" {
		t.Fatalf("rule sets update = %+v, %v", ref, err)
	}
	if err := c.Do(ctx, http.MethodDelete, "/v1/rule-sets/geoip-ru", nil, nil); err != nil {
		t.Fatalf("delete rule set: %v", err)
	}

	if cores, err := api.Get[api.CoresList](ctx, c, api.PathCores); err != nil || len(cores.Items) != 1 {
		t.Fatalf("cores = %+v, %v", cores, err)
	}
	ref, err := api.Post[api.JobRef](ctx, c, "/v1/cores/lx/install", api.InstallCoreRequest{Data: []byte("hello")})
	if err != nil || ref.JobID != "core-1" {
		t.Fatalf("install core = %+v, %v", ref, err)
	}
	if string(f.installed) != "hello" {
		t.Fatalf("installed data = %q", f.installed)
	}
	if ref, err := api.Post[api.JobRef](ctx, c, "/v1/cores/lx/update", nil); err != nil || ref.JobID != "core-2" {
		t.Fatalf("update core = %+v, %v", ref, err)
	}
	if err := c.Do(ctx, http.MethodPut, "/v1/cores/lx/default", nil, nil); err != nil {
		t.Fatalf("default core: %v", err)
	}
	if err := c.Do(ctx, http.MethodDelete, "/v1/cores/lx/v1.0.0", nil, nil); err != nil {
		t.Fatalf("remove core version: %v", err)
	}
}

func TestJobsLogsRuntime(t *testing.T) {
	f := newFake()
	f.logs = []api.LogEntry{
		{Time: time.Now(), Source: api.SourceDaemon, Line: "one"},
		{Time: time.Now(), Source: api.SourceCore, Line: "two"},
		{Time: time.Now(), Source: api.SourceCore, Line: "three"},
	}
	sock := startServer(t, f)
	ctx := context.Background()
	c := api.NewClient(sock)

	job, err := api.Get[api.Job](ctx, c, "/v1/jobs/job-1")
	if err != nil || job.State != api.JobDone {
		t.Fatalf("job = %+v, %v", job, err)
	}

	all, err := api.Get[[]api.LogEntry](ctx, c, api.PathLogs)
	if err != nil || len(all) != 3 {
		t.Fatalf("logs = %+v, %v", all, err)
	}
	last, err := api.Get[[]api.LogEntry](ctx, c, api.PathLogs+"?n=1")
	if err != nil || len(last) != 1 || last[0].Line != "three" {
		t.Fatalf("logs n=1 = %+v, %v", last, err)
	}
	filtered, err := api.Get[[]api.LogEntry](ctx, c, api.PathLogs+"?source=daemon")
	if err != nil || len(filtered) != 1 || filtered[0].Source != api.SourceDaemon {
		t.Fatalf("logs source = %+v, %v", filtered, err)
	}

	resp := rawRequest(t, sock, http.MethodGet, api.PathRuntimeConfig, nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("runtime config status = %d type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if strings.TrimSpace(string(body)) != `{"log":{"level":"info"}}` {
		t.Fatalf("runtime config body = %s", body)
	}
	if raw, err := api.Get[json.RawMessage](ctx, c, api.PathSnapshot); err != nil || !strings.Contains(string(raw), "test") {
		t.Fatalf("snapshot = %s, %v", raw, err)
	}
}

// frames parses SSE frames from r into a channel of events.
func frames(r io.Reader) <-chan api.Event {
	out := make(chan api.Event, 16)
	go func() {
		defer close(out)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		var ev api.Event
		var data []byte
		var id uint64
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if ev.Type != "" || len(data) > 0 {
					ev.ID = id
					if len(data) > 0 {
						ev.Data = json.RawMessage(data)
					}
					out <- ev
				}
				ev, data, id = api.Event{}, nil, 0
			case strings.HasPrefix(line, ":"):
			case strings.HasPrefix(line, "event: "):
				ev.Type = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				if data == nil {
					data = []byte(strings.TrimPrefix(line, "data: "))
				} else {
					data = append(append(data, '\n'), strings.TrimPrefix(line, "data: ")...)
				}
			case strings.HasPrefix(line, "id: "):
				var n uint64
				if _, err := fmt.Sscanf(line, "id: %d", &n); err == nil {
					id = n
				}
			}
		}
	}()
	return out
}

func receive(t *testing.T, ch <-chan api.Event, what string) api.Event {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatalf("%s: stream closed", what)
		}
		return ev
	case <-time.After(3 * time.Second):
		t.Fatalf("%s: timeout", what)
	}
	return api.Event{}
}

func TestEventsStream(t *testing.T) {
	f := newFake()
	sock := startServer(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	got := make(chan api.Event, 8)
	go func() {
		_ = api.NewClient(sock).Events(ctx, func(ev api.Event) error {
			got <- ev
			return nil
		})
	}()
	time.Sleep(100 * time.Millisecond)

	f.hub.Publish(api.EventState, api.Status{State: "running"})
	f.hub.Publish(api.EventTraffic, api.Traffic{Up: 1})
	f.hub.Publish(api.EventNodes, []api.Node{{Tag: "a"}})

	want := []string{api.EventState, api.EventTraffic, api.EventNodes}
	var lastID uint64
	for _, typ := range want {
		ev := receive(t, got, typ)
		if ev.Type != typ {
			t.Fatalf("event type = %q, want %q", ev.Type, typ)
		}
		if lastID != 0 && ev.ID <= lastID {
			t.Fatalf("event ids out of order: %d after %d", ev.ID, lastID)
		}
		lastID = ev.ID
	}
}

func TestLogsFollow(t *testing.T) {
	f := newFake()
	f.logs = []api.LogEntry{
		{Time: time.Now(), Source: api.SourceDaemon, Line: "old daemon"},
		{Time: time.Now(), Source: api.SourceCore, Line: "old core"},
	}
	sock := startServer(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api.BaseURL+api.PathLogs+"?follow=1", nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		t.Fatalf("follow: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("follow status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("follow content type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("cache control = %q", cc)
	}

	br := bufio.NewReader(resp.Body)
	stream := frames(br)
	// Backlog: both stored lines, oldest first, as log frames.
	first := receive(t, stream, "backlog 1")
	second := receive(t, stream, "backlog 2")
	if first.Type != api.EventLog || second.Type != api.EventLog {
		t.Fatalf("backlog types = %q, %q", first.Type, second.Type)
	}
	if !strings.Contains(string(first.Data), "old daemon") || !strings.Contains(string(second.Data), "old core") {
		t.Fatalf("backlog data = %s | %s", first.Data, second.Data)
	}

	// Live: a non-log event is skipped, a daemon log is delivered.
	f.hub.Publish(api.EventTraffic, api.Traffic{Up: 5})
	f.hub.Publish(api.EventLog, api.LogEntry{Time: time.Now(), Source: api.SourceDaemon, Line: "live"})
	live := receive(t, stream, "live")
	if live.Type != api.EventLog || !strings.Contains(string(live.Data), "live") {
		t.Fatalf("live = %+v", live)
	}
	select {
	case ev := <-stream:
		t.Fatalf("unexpected extra frame: %+v", ev)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestLogsFollowSourceFilter(t *testing.T) {
	f := newFake()
	f.logs = []api.LogEntry{
		{Time: time.Now(), Source: api.SourceDaemon, Line: "d1"},
		{Time: time.Now(), Source: api.SourceCore, Line: "c1"},
	}
	sock := startServer(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api.BaseURL+api.PathLogs+"?follow=1&source=core&n=10", nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		t.Fatalf("follow: %v", err)
	}
	defer resp.Body.Close()
	stream := frames(bufio.NewReader(resp.Body))

	backlog := receive(t, stream, "backlog")
	if !strings.Contains(string(backlog.Data), "c1") {
		t.Fatalf("backlog = %s, want core only", backlog.Data)
	}
	f.hub.Publish(api.EventLog, api.LogEntry{Time: time.Now(), Source: api.SourceDaemon, Line: "d2"})
	f.hub.Publish(api.EventLog, api.LogEntry{Time: time.Now(), Source: api.SourceCore, Line: "c2"})
	live := receive(t, stream, "live")
	if !strings.Contains(string(live.Data), "c2") {
		t.Fatalf("live = %s, want c2", live.Data)
	}
}

func TestErrors(t *testing.T) {
	f := newFake()
	sock := startServer(t, f)
	ctx := context.Background()
	c := api.NewClient(sock)

	// ServiceError keeps its code and status.
	f.setErr(api.Fail(api.CodeNotFound, nil, "no profile"))
	_, err := api.Get[api.Status](ctx, c, api.PathStatus)
	var apiErr *api.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound || apiErr.Code != api.CodeNotFound {
		t.Fatalf("service error = %v", err)
	}

	// A service error with a conflict code maps to 409.
	f.setErr(api.Fail(api.CodeConflict, nil, "changed"))
	_, err = api.Get[api.Status](ctx, c, api.PathStatus)
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict {
		t.Fatalf("conflict = %v", err)
	}

	// Any other error is internal and appended to the daemon log.
	f.setErr(errors.New("boom"))
	_, err = api.Get[api.Status](ctx, c, api.PathStatus)
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusInternalServerError || apiErr.Code != api.CodeInternal {
		t.Fatalf("internal = %v", err)
	}
	f.setErr(nil)
	if logs, _ := f.Logs(ctx, 0, []string{api.SourceAPI}); len(logs) == 0 {
		t.Fatal("internal failure not logged to the api source")
	}

	// Broken JSON is invalid.
	resp := rawRequest(t, sock, http.MethodPost, api.PathProfiles, strings.NewReader("{not json"),
		map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad json status = %d", resp.StatusCode)
	}
	var env struct {
		Error api.Error `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil || env.Error.Code != api.CodeInvalid {
		t.Fatalf("bad json envelope = %+v, %v", env, err)
	}
	_ = resp.Body.Close()

	// Unknown routes answer the JSON not_found envelope.
	resp = rawRequest(t, sock, http.MethodGet, "/v1/nope", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown route status = %d", resp.StatusCode)
	}
	env = struct {
		Error api.Error `json:"error"`
	}{}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil || env.Error.Code != api.CodeNotFound {
		t.Fatalf("unknown route envelope = %+v, %v", env, err)
	}
	_ = resp.Body.Close()

	// An invalid n parameter is invalid, not internal.
	resp = rawRequest(t, sock, http.MethodGet, api.PathLogs+"?n=x", nil, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid n status = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
}

// TestDeleteNodeRoute: DELETE /v1/nodes/{name} reaches the service and its
// errors keep their code.
func TestDeleteNodeRoute(t *testing.T) {
	f := newFake()
	sock := startServer(t, f)
	ctx := context.Background()
	c := api.NewClient(sock)

	if _, err := api.Delete[struct{}](ctx, c, fmt.Sprintf(api.PathNode, "nl-1")); err != nil {
		t.Fatalf("delete node: %v", err)
	}
	if len(f.deletedNodes) != 1 || f.deletedNodes[0] != "nl-1" {
		t.Fatalf("deleted = %v, want [nl-1]", f.deletedNodes)
	}
	f.setErr(api.Fail(api.CodeConflict, nil, "node \"s1\" comes from subscription sub1"))
	_, err := api.Delete[struct{}](ctx, c, fmt.Sprintf(api.PathNode, "s1"))
	var ae *api.APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusConflict || ae.Code != api.CodeConflict {
		t.Fatalf("subscription node delete: %v, want 409 conflict", err)
	}
}

func TestCoresCustomRoutes(t *testing.T) {
	f := newFake()
	sock := startServer(t, f)
	ctx := context.Background()
	c := api.NewClient(sock)

	def := api.CustomCoreDef{
		Name: "mybox", Title: "My Box", Renderer: "sing-box",
		Source: "path", Path: "/usr/local/bin/mybox",
	}
	info, err := c.PutCustomCore(ctx, def)
	if err != nil {
		t.Fatalf("put custom core: %v", err)
	}
	if !info.Custom || info.Renderer != "sing-box" || info.Source != "path" || info.Path != def.Path {
		t.Fatalf("custom core item = %+v", info)
	}
	if got := f.custom["mybox"]; got.Path != def.Path {
		t.Fatalf("saved definition = %+v", got)
	}
	if _, err := c.PutCustomCore(ctx, api.CustomCoreDef{}); err == nil || errCode(err) != api.CodeInvalid {
		t.Fatalf("invalid definition = %v", err)
	}
	if err := c.DeleteCustomCore(ctx, "mybox"); err != nil {
		t.Fatalf("delete custom core: %v", err)
	}
	if err := c.DeleteCustomCore(ctx, "mybox"); err == nil || errCode(err) != api.CodeNotFound {
		t.Fatalf("delete unknown = %v", err)
	}
}

// errCode returns the API envelope code of a client error.
func errCode(err error) string {
	var ae *api.APIError
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}
