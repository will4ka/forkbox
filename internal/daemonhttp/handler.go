// Package daemonhttp maps the Control API routes of docs/architecture.md §6
// onto an api.Service. It holds no business logic: routing, request decoding,
// error codes and the SSE streams only.
package daemonhttp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"forkbox/internal/api"
)

const (
	// maxJSONBody bounds regular JSON request bodies (1 MiB).
	maxJSONBody = 1 << 20
	// maxYAMLBody bounds raw YAML profile bodies (1 MiB).
	maxYAMLBody = 1 << 20
	// maxCoreBody bounds core install uploads (300 MiB).
	maxCoreBody = 300 << 20
	// defaultLogs is the default backlog size of GET /v1/logs.
	defaultLogs = 200
	// logPing is the interval of SSE comments on the log follow stream.
	logPing = 15 * time.Second
)

// Handler returns the Control API HTTP handler backed by svc.
func Handler(svc api.Service) http.Handler {
	h := &handler{svc: svc}
	mux := http.NewServeMux()
	h.routes(mux)
	return mux
}

type handler struct {
	svc api.Service
}

// pattern turns an api path template into a ServeMux pattern: "%s" becomes a
// path variable named after vars, in order.
func pattern(method, tmpl string, vars ...string) string {
	p := tmpl
	for _, v := range vars {
		p = strings.Replace(p, "%s", "{"+v+"}", 1)
	}
	return method + " " + p
}

func (h *handler) routes(mux *http.ServeMux) {
	mux.HandleFunc(pattern("GET", api.PathStatus), h.status)
	mux.HandleFunc(pattern("POST", api.PathUp), h.up)
	mux.HandleFunc(pattern("POST", api.PathDown), h.down)
	mux.HandleFunc(pattern("POST", api.PathRestart), h.restart)
	mux.HandleFunc(pattern("POST", api.PathApply), h.apply)

	mux.HandleFunc(pattern("GET", api.PathNodes), h.nodes)
	mux.HandleFunc(pattern("DELETE", api.PathNode, "name"), h.deleteNode)
	mux.HandleFunc(pattern("POST", api.PathNodesTest), h.nodesTest)
	mux.HandleFunc(pattern("GET", api.PathGroups), h.groups)
	mux.HandleFunc(pattern("POST", api.PathGroupSelect, "group"), h.groupSelect)
	mux.HandleFunc(pattern("GET", api.PathConnections), h.connections)
	mux.HandleFunc(pattern("DELETE", api.PathConnection, "id"), h.closeConnection)

	mux.HandleFunc(pattern("GET", api.PathProfiles), h.profiles)
	mux.HandleFunc(pattern("POST", api.PathProfiles), h.createProfile)
	mux.HandleFunc(pattern("GET", api.PathProfileByName, "name"), h.profile)
	mux.HandleFunc(pattern("PUT", api.PathProfileByName, "name"), h.saveProfile)
	mux.HandleFunc(pattern("DELETE", api.PathProfileByName, "name"), h.deleteProfile)
	mux.HandleFunc(pattern("POST", api.PathProfileActivate, "name"), h.activateProfile)
	mux.HandleFunc(pattern("GET", api.PathProfile), h.activeProfile)
	mux.HandleFunc(pattern("PUT", api.PathProfile), h.saveActiveProfile)
	mux.HandleFunc(pattern("POST", api.PathProfileValidate), h.validateProfile)

	mux.HandleFunc(pattern("GET", api.PathSubscriptions), h.subscriptions)
	mux.HandleFunc(pattern("POST", api.PathSubscriptions), h.addSubscription)
	mux.HandleFunc(pattern("POST", api.PathSubUpdate, "id"), h.updateSubscription)
	mux.HandleFunc(pattern("DELETE", api.PathSubscription, "id"), h.deleteSubscription)

	mux.HandleFunc(pattern("GET", api.PathGeoCatalog), h.geoCatalog)
	mux.HandleFunc(pattern("POST", api.PathGeoDownload), h.geoDownload)
	mux.HandleFunc(pattern("GET", api.PathRuleSets), h.ruleSets)
	mux.HandleFunc(pattern("POST", api.PathRuleSetsUpdate), h.updateRuleSets)
	mux.HandleFunc(pattern("DELETE", api.PathRuleSet, "id"), h.deleteRuleSet)

	mux.HandleFunc(pattern("GET", api.PathCores), h.cores)
	mux.HandleFunc(pattern("PUT", api.PathCoresCustom), h.putCustomCore)
	mux.HandleFunc(pattern("DELETE", api.PathCoreCustom, "name"), h.deleteCustomCore)
	mux.HandleFunc(pattern("POST", api.PathCoreInstall, "name"), h.installCore)
	mux.HandleFunc(pattern("POST", api.PathCoreUpdate, "name"), h.updateCore)
	mux.HandleFunc(pattern("PUT", api.PathCoreDefault, "name"), h.setDefaultCore)
	mux.HandleFunc(pattern("DELETE", api.PathCoreVersion, "name", "version"), h.removeCoreVersion)

	mux.HandleFunc(pattern("GET", api.PathRuntimeConfig), h.runtimeConfig)
	mux.HandleFunc(pattern("GET", api.PathSnapshot), h.snapshot)
	mux.HandleFunc(pattern("GET", api.PathJob, "id"), h.job)
	mux.HandleFunc(pattern("GET", api.PathLogs), h.logs)
	if hub := h.svc.Events(); hub != nil {
		mux.Handle(pattern("GET", api.PathEvents), hub.Handler())
	}

	mux.HandleFunc("/", h.notFound)
}

// decodeJSON decodes a JSON body bounded by maxBytes into dst.
func (h *handler) decodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		h.fail(w, api.Fail(api.CodeInvalid, err, "invalid JSON body"))
		return false
	}
	return true
}

// bodyYAML returns the profile YAML of the request body: either the yaml
// field of a ProfileDoc or the raw body for a non-JSON content type.
func (h *handler) bodyYAML(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxYAMLBody)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		h.fail(w, api.Fail(api.CodeInvalid, err, "read body"))
		return nil, false
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var doc api.ProfileDoc
		if err := json.Unmarshal(data, &doc); err != nil {
			h.fail(w, api.Fail(api.CodeInvalid, err, "invalid JSON body"))
			return nil, false
		}
		data = []byte(doc.YAML)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		h.fail(w, api.Fail(api.CodeInvalid, nil, "empty profile body"))
		return nil, false
	}
	return data, true
}

// respond writes v as JSON with status.
func (h *handler) respond(w http.ResponseWriter, status int, v any) {
	api.WriteJSON(w, status, v)
}

// fail maps err onto the API error envelope and logs 5xx failures.
func (h *handler) fail(w http.ResponseWriter, err error) {
	code := api.CodeOf(err)
	msg := err.Error()
	var se *api.ServiceError
	if errors.As(err, &se) {
		msg = se.Message
	}
	status := api.HTTPStatus(code)
	if status >= http.StatusInternalServerError {
		h.svc.AddLog(api.SourceAPI, "%s", msg)
	}
	api.WriteError(w, status, code, msg)
}

// ifMatch strips the quotes of an ETag header value.
func ifMatch(r *http.Request) string {
	return strings.Trim(r.Header.Get("If-Match"), `"`)
}

// setETag sets the ETag response header when the document has a revision.
func setETag(w http.ResponseWriter, doc api.ProfileDoc) {
	if doc.ETag != "" {
		w.Header().Set("ETag", strconv.Quote(doc.ETag))
	}
}

func (h *handler) notFound(w http.ResponseWriter, r *http.Request) {
	api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "no such endpoint: "+r.URL.Path)
}

func (h *handler) status(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Status(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) up(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Up(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) down(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Down(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) restart(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Restart(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) apply(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Apply(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) nodes(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Nodes(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) deleteNode(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteNode(r.Context(), r.PathValue("name")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) nodesTest(w http.ResponseWriter, r *http.Request) {
	var req api.NodeTestRequest
	if !h.decodeJSON(w, r, &req, maxJSONBody) {
		return
	}
	ref, err := h.svc.TestNodes(r.Context(), req)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusAccepted, ref)
}

func (h *handler) groups(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Groups(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) groupSelect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !h.decodeJSON(w, r, &body, maxJSONBody) {
		return
	}
	if err := h.svc.SelectNode(r.Context(), r.PathValue("group"), body.Name); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) connections(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Connections(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) closeConnection(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.CloseConnection(r.Context(), r.PathValue("id")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) profiles(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Profiles(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) createProfile(w http.ResponseWriter, r *http.Request) {
	var req api.CreateProfileRequest
	if !h.decodeJSON(w, r, &req, maxJSONBody) {
		return
	}
	doc, err := h.svc.CreateProfile(r.Context(), req)
	if err != nil {
		h.fail(w, err)
		return
	}
	setETag(w, doc)
	h.respond(w, http.StatusCreated, doc)
}

func (h *handler) profile(w http.ResponseWriter, r *http.Request) {
	doc, err := h.svc.Profile(r.Context(), r.PathValue("name"))
	if err != nil {
		h.fail(w, err)
		return
	}
	setETag(w, doc)
	h.respond(w, http.StatusOK, doc)
}

func (h *handler) saveProfile(w http.ResponseWriter, r *http.Request) {
	data, ok := h.bodyYAML(w, r)
	if !ok {
		return
	}
	doc, err := h.svc.SaveProfile(r.Context(), r.PathValue("name"), data, ifMatch(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	setETag(w, doc)
	h.respond(w, http.StatusOK, doc)
}

func (h *handler) deleteProfile(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteProfile(r.Context(), r.PathValue("name")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) activateProfile(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.ActivateProfile(r.Context(), r.PathValue("name"))
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) activeProfile(w http.ResponseWriter, r *http.Request) {
	doc, err := h.svc.ActiveProfile(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	setETag(w, doc)
	h.respond(w, http.StatusOK, doc)
}

func (h *handler) saveActiveProfile(w http.ResponseWriter, r *http.Request) {
	data, ok := h.bodyYAML(w, r)
	if !ok {
		return
	}
	doc, err := h.svc.SaveActiveProfile(r.Context(), data, ifMatch(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	setETag(w, doc)
	h.respond(w, http.StatusOK, doc)
}

func (h *handler) validateProfile(w http.ResponseWriter, r *http.Request) {
	data, ok := h.bodyYAML(w, r)
	if !ok {
		return
	}
	v, err := h.svc.ValidateProfile(r.Context(), data)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) subscriptions(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Subscriptions(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) addSubscription(w http.ResponseWriter, r *http.Request) {
	var req api.SubscriptionAdd
	if !h.decodeJSON(w, r, &req, maxJSONBody) {
		return
	}
	v, err := h.svc.AddSubscription(r.Context(), req)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusCreated, v)
}

func (h *handler) updateSubscription(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.UpdateSubscription(r.Context(), r.PathValue("id"))
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) deleteSubscription(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteSubscription(r.Context(), r.PathValue("id")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) geoCatalog(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.GeoCatalog(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) geoDownload(w http.ResponseWriter, r *http.Request) {
	var req api.GeoDownloadRequest
	if !h.decodeJSON(w, r, &req, maxJSONBody) {
		return
	}
	ref, err := h.svc.GeoDownload(r.Context(), req)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusAccepted, ref)
}

func (h *handler) ruleSets(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.RuleSets(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) updateRuleSets(w http.ResponseWriter, r *http.Request) {
	var req api.UpdateRuleSetsRequest
	if !h.decodeJSON(w, r, &req, maxJSONBody) {
		return
	}
	ref, err := h.svc.UpdateRuleSets(r.Context(), req)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusAccepted, ref)
}

func (h *handler) deleteRuleSet(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteRuleSet(r.Context(), r.PathValue("id")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) cores(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Cores(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) putCustomCore(w http.ResponseWriter, r *http.Request) {
	var def api.CustomCoreDef
	if !h.decodeJSON(w, r, &def, maxJSONBody) {
		return
	}
	info, err := h.svc.PutCustomCore(r.Context(), def)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, info)
}

func (h *handler) deleteCustomCore(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteCustomCore(r.Context(), r.PathValue("name")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) installCore(w http.ResponseWriter, r *http.Request) {
	var req api.InstallCoreRequest
	if !h.decodeJSON(w, r, &req, maxCoreBody) {
		return
	}
	ref, err := h.svc.InstallCore(r.Context(), r.PathValue("name"), req)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusAccepted, ref)
}

func (h *handler) updateCore(w http.ResponseWriter, r *http.Request) {
	ref, err := h.svc.UpdateCore(r.Context(), r.PathValue("name"))
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusAccepted, ref)
}

func (h *handler) setDefaultCore(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.SetDefaultCore(r.Context(), r.PathValue("name")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) removeCoreVersion(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.RemoveCoreVersion(r.Context(), r.PathValue("name"), r.PathValue("version")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) runtimeConfig(w http.ResponseWriter, r *http.Request) {
	raw, err := h.svc.RuntimeConfig(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	writeRaw(w, raw)
}

func (h *handler) snapshot(w http.ResponseWriter, r *http.Request) {
	raw, err := h.svc.Snapshot(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	writeRaw(w, raw)
}

// writeRaw writes an already encoded JSON document as is.
func writeRaw(w http.ResponseWriter, raw json.RawMessage) {
	if len(raw) == 0 {
		raw = json.RawMessage("null")
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (h *handler) job(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Job(r.Context(), r.PathValue("id"))
	if err != nil {
		h.fail(w, err)
		return
	}
	h.respond(w, http.StatusOK, v)
}

func (h *handler) logs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	n := defaultLogs
	if s := q.Get("n"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil || v < 0 {
			h.fail(w, api.Fail(api.CodeInvalid, err, "invalid n %q", s))
			return
		}
		n = v
	}
	sources := splitCSV(q.Get("source"))
	if q.Get("follow") != "1" {
		entries, err := h.svc.Logs(r.Context(), n, sources)
		if err != nil {
			h.fail(w, err)
			return
		}
		h.respond(w, http.StatusOK, entries)
		return
	}
	h.followLogs(w, r, n, sources)
}

// followLogs streams the backlog and then live log events as SSE frames.
func (h *handler) followLogs(w http.ResponseWriter, r *http.Request, n int, sources []string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		h.fail(w, api.Fail(api.CodeInternal, nil, "streaming unsupported"))
		return
	}
	backlog, err := h.svc.Logs(r.Context(), n, sources)
	if err != nil {
		h.fail(w, err)
		return
	}

	hdr := w.Header()
	hdr.Set("Content-Type", "text/event-stream; charset=utf-8")
	hdr.Set("Cache-Control", "no-cache")
	hdr.Set("Connection", "keep-alive")
	hdr.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, ": connected\n\n")
	for _, entry := range backlog {
		if err := writeLogFrame(w, 0, entry); err != nil {
			return
		}
	}
	flusher.Flush()

	events, unsubscribe := h.svc.Events().Subscribe(r.Context())
	defer unsubscribe()

	ticker := time.NewTicker(logPing)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			if ev.Type != api.EventLog || !sourceMatch(ev.Data, sources) {
				continue
			}
			var entry api.LogEntry
			if err := json.Unmarshal(ev.Data, &entry); err != nil {
				continue
			}
			if err := writeLogFrame(w, ev.ID, entry); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// sourceMatch reports whether the log event data passes the source filter.
func sourceMatch(data json.RawMessage, sources []string) bool {
	if len(sources) == 0 {
		return true
	}
	var entry api.LogEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return false
	}
	for _, s := range sources {
		if s == entry.Source {
			return true
		}
	}
	return false
}

// writeLogFrame writes one SSE frame in the internal/api/events.go format.
func writeLogFrame(w io.Writer, id uint64, entry api.LogEntry) error {
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", id, api.EventLog, data)
	return err
}

// splitCSV splits a comma separated query value, dropping empty items.
func splitCSV(v string) []string {
	if v == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
