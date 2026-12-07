// Package api defines the Control API contract of forkboxd: DTO types, the
// unix-socket HTTP/JSON server, a client, and the SSE event stream.
//
// The package is a self-contained DTO layer: it imports no other internal
// package, and the daemon converts its business types to these DTOs.
package api

import (
	"encoding/json"
	"time"
)

// Endpoint paths, see docs/architecture.md §6. Paths containing %s are
// templates: the consumer formats them with url.PathEscape values.
const (
	PathStatus          = "/v1/status"
	PathNodes           = "/v1/nodes"
	PathNode            = "/v1/nodes/%s"
	PathNodesTest       = "/v1/nodes/test"
	PathGroups          = "/v1/groups"
	PathGroupSelect     = "/v1/groups/%s/select"
	PathProfiles        = "/v1/profiles"
	PathProfileByName   = "/v1/profiles/%s"
	PathProfileActivate = "/v1/profiles/%s/activate"
	PathProfile         = "/v1/profile"
	PathProfileValidate = "/v1/profile/validate"
	PathGeoCatalog      = "/v1/geo/catalog"
	PathGeoDownload     = "/v1/geo/download"
	PathRuleSets        = "/v1/rule-sets"
	PathRuleSetsUpdate  = "/v1/rule-sets/update"
	PathRuleSet         = "/v1/rule-sets/%s"
	PathApply           = "/v1/apply"
	PathSubscriptions   = "/v1/subscriptions"
	PathSubscription    = "/v1/subscriptions/%s"
	PathSubUpdate       = "/v1/subscriptions/%s/update"
	PathRuntimeConfig   = "/v1/config/runtime"
	PathSnapshot        = "/v1/debug/snapshot"
	PathCores           = "/v1/cores"
	PathCoresCustom     = "/v1/cores/custom"
	PathCoreCustom      = "/v1/cores/custom/%s"
	PathCoreInstall     = "/v1/cores/%s/install"
	PathCoreUpdate      = "/v1/cores/%s/update"
	PathCoreDefault     = "/v1/cores/%s/default"
	PathCoreVersion     = "/v1/cores/%s/%s"
	PathConnections     = "/v1/connections"
	PathEvents          = "/v1/events"
	PathLogs            = "/v1/logs"
)

// Traffic counters in bytes.
type Traffic struct {
	Up            int64 `json:"up"`
	Down          int64 `json:"down"`
	UploadTotal   int64 `json:"upload_total"`
	DownloadTotal int64 `json:"download_total"`
}

// InboundStatus describes one listening inbound of the running core.
type InboundStatus struct {
	Type    string   `json:"type"`
	Listen  string   `json:"listen"`
	Port    int      `json:"port"`
	Address []string `json:"address,omitempty"`
}

// Status is the daemon state reported by GET /v1/status.
// State is one of: stopped, starting, running, degraded, stopping, error.
// Mode is one of: tun, proxy.
type Status struct {
	Core            string          `json:"core"`
	CoreVersion     string          `json:"core_version"`
	State           string          `json:"state"`
	ActiveProfile   string          `json:"active_profile"`
	Revision        string          `json:"revision"`
	AppliedRevision string          `json:"applied_revision"`
	Dirty           bool            `json:"dirty"`
	Mode            string          `json:"mode"`
	Warnings        []string        `json:"warnings,omitempty"`
	LastError       string          `json:"last_error,omitempty"`
	PID             int             `json:"pid,omitempty"`
	StartedAt       *time.Time      `json:"started_at,omitempty"`
	RestartCount    int             `json:"restart_count"`
	Inbounds        []InboundStatus `json:"inbounds,omitempty"`
	Traffic         *Traffic        `json:"traffic,omitempty"`
	UptimeSeconds   int64           `json:"uptime_seconds"`
}

// Node is one outbound node; Delay is in milliseconds, 0 means unknown.
type Node struct {
	Tag      string `json:"tag"`
	Name     string `json:"name"`
	Source   string `json:"source"`
	Protocol string `json:"protocol"`
	Group    string `json:"group"`
	Delay    int    `json:"delay"`
	Alive    bool   `json:"alive"`
	Selected bool   `json:"selected"`
	Error    string `json:"error,omitempty"`
}

// Group is an outbound group with its selection state.
type Group struct {
	Tag       string   `json:"tag"`
	Strategy  string   `json:"strategy"`
	Outbounds []string `json:"outbounds"`
	Selected  string   `json:"selected"`
	// Balancer is true when the group selector points at its balancing
	// outbound: the group strategy picks the node, Selected is the node it
	// currently uses.
	Balancer bool     `json:"balancer"`
	Pool     int      `json:"pool"`
	Warnings []string `json:"warnings,omitempty"`
	TestURL  string   `json:"test_url"`
}

// ProfileSummary is one entry of the profile list.
type ProfileSummary struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Core        string `json:"core"`
	Revision    string `json:"revision"`
	Active      bool   `json:"active"`
	Dirty       bool   `json:"dirty"`
}

// ProfilesList is the GET /v1/profiles response.
type ProfilesList struct {
	Active string           `json:"active"`
	Items  []ProfileSummary `json:"items"`
}

// ValidateResult is the POST /v1/profile/validate response.
type ValidateResult struct {
	OK       bool     `json:"ok"`
	Warnings []string `json:"warnings,omitempty"`
	Errors   []string `json:"errors,omitempty"`
}

// SubscriptionUserInfo is the traffic quota reported by a subscription.
type SubscriptionUserInfo struct {
	Upload   int64      `json:"upload"`
	Download int64      `json:"download"`
	Total    int64      `json:"total"`
	Expire   *time.Time `json:"expire,omitempty"`
}

// SubscriptionInfo describes a subscription; URL is redacted.
type SubscriptionInfo struct {
	ID            string     `json:"id"`
	URL           string     `json:"url"`
	Host          string     `json:"host"`
	Refresh       string     `json:"refresh,omitempty"`
	HWID          string     `json:"hwid,omitempty"`
	Fold          string     `json:"fold,omitempty"`
	FilterInclude []string   `json:"filter_include,omitempty"`
	FilterExclude []string   `json:"filter_exclude,omitempty"`
	NodeCount     int        `json:"node_count"`
	UpdatedAt     *time.Time `json:"updated_at,omitempty"`
	Stale         bool       `json:"stale"`
	// Disabled is true when the subscription is switched off: it stays in
	// the profile but contributes no nodes.
	Disabled bool                  `json:"disabled,omitempty"`
	UserInfo *SubscriptionUserInfo `json:"user_info,omitempty"`
	Error    string                `json:"error,omitempty"`
}

// CoreInfo describes an installable core, see architecture §4.1. Custom cores
// are defined by the user; they carry the renderer adapter, the source kind
// (path or url) and the configured path or download URL.
type CoreInfo struct {
	Name            string   `json:"name"`
	Title           string   `json:"title"`
	Repo            string   `json:"repo"`
	Version         string   `json:"version"`
	License         string   `json:"license"`
	Recommended     bool     `json:"recommended"`
	Experimental    bool     `json:"experimental"`
	Features        []string `json:"features,omitempty"`
	Installed       []string `json:"installed,omitempty"`
	Current         string   `json:"current"`
	UpdateAvailable bool     `json:"update_available"`
	Custom          bool     `json:"custom"`
	Renderer        string   `json:"renderer,omitempty"`
	Source          string   `json:"source,omitempty"`
	Path            string   `json:"path,omitempty"`
	URL             string   `json:"url,omitempty"`
}

// CustomCoreDef is the PUT /v1/cores/custom body and one entry of the
// custom-cores.yaml file in the daemon data dir. Source is "path" (Path points
// at an existing executable) or "url" (the daemon downloads URL, verifying the
// optional SHA256). VersionArgs defaults to ["-v"].
type CustomCoreDef struct {
	Name        string   `json:"name"`
	Title       string   `json:"title"`
	Renderer    string   `json:"renderer"`
	Source      string   `json:"source"`
	Path        string   `json:"path,omitempty"`
	URL         string   `json:"url,omitempty"`
	SHA256      string   `json:"sha256,omitempty"`
	VersionArgs []string `json:"version_args,omitempty"`
}

// CoresList is the GET /v1/cores response.
type CoresList struct {
	Items       []CoreInfo `json:"items"`
	Recommended string     `json:"recommended"`
}

// GeoItem is a geo country (Kind "ips") or category (Kind "domains").
type GeoItem struct {
	ID        string     `json:"id"`
	Code      string     `json:"code"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Source    string     `json:"source"`
	URL       string     `json:"url"`
	TLD       string     `json:"tld,omitempty"`
	Approx    bool       `json:"approx"`
	Installed bool       `json:"installed"`
	Size      int64      `json:"size"`
	ModTime   *time.Time `json:"mod_time,omitempty"`
	Stale     bool       `json:"stale"`
}

// GeoCatalog is the GET /v1/geo/catalog response.
type GeoCatalog struct {
	Countries  []GeoItem `json:"countries"`
	Categories []GeoItem `json:"categories"`
}

// GeoRef identifies one geo item to download.
type GeoRef struct {
	Code  string   `json:"code"`
	Kinds []string `json:"kinds"`
}

// GeoDownloadRequest is the POST /v1/geo/download body.
type GeoDownloadRequest struct {
	Items []GeoRef `json:"items"`
}

// RuleSetInfo describes an installed .srs rule set.
type RuleSetInfo struct {
	ID      string    `json:"id"`
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
	Stale   bool      `json:"stale"`
}

// ApplyResult is the POST /v1/apply response.
type ApplyResult struct {
	OK         bool     `json:"ok"`
	Revision   string   `json:"revision"`
	Warnings   []string `json:"warnings,omitempty"`
	RolledBack bool     `json:"rolled_back"`
	Error      string   `json:"error,omitempty"`
}

// Connection is one active connection tracked by the core.
type Connection struct {
	ID       string    `json:"id"`
	Node     string    `json:"node"`
	Host     string    `json:"host"`
	Network  string    `json:"network"`
	Src      string    `json:"src"`
	Dst      string    `json:"dst"`
	Upload   int64     `json:"upload"`
	Download int64     `json:"download"`
	Start    time.Time `json:"start"`
}

// LogEntry is one log line; Source is one of: daemon, core, api.
type LogEntry struct {
	Time   time.Time `json:"time"`
	Source string    `json:"source"`
	Line   string    `json:"line"`
}

// Event is one SSE event: id is the hub sequence number.
type Event struct {
	ID   uint64          `json:"id"`
	Type string          `json:"type"`
	Time time.Time       `json:"time"`
	Data json.RawMessage `json:"data,omitempty"`
}

// NodeTestRequest is the POST /v1/nodes/test body.
type NodeTestRequest struct {
	Tags []string `json:"tags"`
	URL  string   `json:"url,omitempty"`
}

// JobRef references an asynchronous job (node test, geo download).
type JobRef struct {
	JobID string `json:"job_id"`
}
