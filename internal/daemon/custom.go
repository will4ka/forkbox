package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"forkbox/internal/api"
	"forkbox/internal/core"
)

// Custom core definitions live in one YAML file in the daemon data dir. They
// are pure configuration: the renderer adapter does the rendering, the binary
// is either an existing executable (source path) or a file the daemon
// downloads (source url).
const (
	customCoresFileName = "custom-cores.yaml"
	customSourcePath    = "path"
	customSourceURL     = "url"
	// maxCustomCoreBytes bounds a custom core download (200 MiB).
	maxCustomCoreBytes = 200 << 20
)

var (
	customNameRE   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	customSHA256RE = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// customCoresDoc is the on-disk shape of custom-cores.yaml.
type customCoresDoc struct {
	Version int                 `yaml:"version"`
	Cores   []api.CustomCoreDef `yaml:"cores"`
}

// customCoresPath is the definition file in the daemon data dir.
func (d *Daemon) customCoresPath() string {
	return filepath.Join(d.paths.DataDir, customCoresFileName)
}

// loadCustomCoresLocked reads the definitions. The caller holds customMu (or
// is the only writer during startup).
func (d *Daemon) loadCustomCoresLocked() ([]api.CustomCoreDef, error) {
	data, err := os.ReadFile(d.customCoresPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var doc customCoresDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", customCoresFileName, err)
	}
	return doc.Cores, nil
}

// saveCustomCoresLocked writes the definitions atomically with mode 0600.
func (d *Daemon) saveCustomCoresLocked(defs []api.CustomCoreDef) error {
	sort.Slice(defs, func(i, j int) bool { return defs[i].Name < defs[j].Name })
	data, err := yaml.Marshal(customCoresDoc{Version: 1, Cores: defs})
	if err != nil {
		return err
	}
	dir := d.paths.DataDir
	tmp, err := os.CreateTemp(dir, ".custom-cores-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, d.customCoresPath()); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// customCore returns the definition of the named custom core.
func (d *Daemon) customCore(name string) (api.CustomCoreDef, bool) {
	d.customMu.Lock()
	defer d.customMu.Unlock()
	defs, err := d.loadCustomCoresLocked()
	if err != nil {
		return api.CustomCoreDef{}, false
	}
	for _, def := range defs {
		if def.Name == name {
			return def, true
		}
	}
	return api.CustomCoreDef{}, false
}

// customCoreDefs returns every definition sorted by name.
func (d *Daemon) customCoreDefs() ([]api.CustomCoreDef, error) {
	d.customMu.Lock()
	defer d.customMu.Unlock()
	defs, err := d.loadCustomCoresLocked()
	if err != nil {
		return nil, err
	}
	sort.Slice(defs, func(i, j int) bool { return defs[i].Name < defs[j].Name })
	return defs, nil
}

// adapterFor resolves the renderer adapter of a manifest or custom core.
func (d *Daemon) adapterFor(name string) (core.Adapter, bool) {
	if ad, ok := d.adapters[name]; ok {
		return ad, true
	}
	def, ok := d.customCore(name)
	if !ok {
		return nil, false
	}
	ad, ok := d.adapters[def.Renderer]
	return ad, ok
}

// customBinaryPath is where a url core binary is downloaded.
func (d *Daemon) customBinaryPath(name string) string {
	return filepath.Join(d.paths.CoresDir(), "custom", name, name)
}

// coreBinary resolves the executable and version of a manifest or custom core.
func (d *Daemon) coreBinary(name string) (string, string, error) {
	if def, ok := d.customCore(name); ok {
		bin := def.Path
		if def.Source == customSourceURL {
			bin = d.customBinaryPath(name)
		}
		if _, err := os.Stat(bin); err != nil {
			return "", "", fmt.Errorf("core %s binary: %w", name, err)
		}
		return bin, runCoreVersion(bin, def.VersionArgs), nil
	}
	return d.inst.Binary(name)
}

// redactCustomURL replaces the full download URL in a message with its host,
// so a token in the query string never reaches logs or job results.
func redactCustomURL(msg, raw string) string {
	if raw == "" {
		return msg
	}
	host := "<url>"
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		host = u.Host
	}
	return strings.ReplaceAll(msg, raw, host)
}

// runCoreVersion executes the binary with version_args and parses the version.
func runCoreVersion(bin string, args []string) string {
	if len(args) == 0 {
		args = []string{"-v"}
	}
	if v := execCoreVersion(bin, args...); v != "" {
		return v
	}
	// mihomo and xray answer -v; sing-box only knows the "version" subcommand.
	if len(args) == 1 && args[0] == "-v" {
		return execCoreVersion(bin, "version")
	}
	return ""
}

func execCoreVersion(bin string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	if err != nil {
		return ""
	}
	v, err := core.ParseCoreVersion(string(out))
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(v, "v")
}

// validateCustomCore checks one definition at the API boundary. It fills the
// defaults (title, version_args) and returns api.ServiceError values.
func (d *Daemon) validateCustomCore(def *api.CustomCoreDef) error {
	if !customNameRE.MatchString(def.Name) {
		return api.Fail(api.CodeInvalid, nil, "core name %q must match lowercase letters, digits and hyphens", def.Name)
	}
	if _, ok := d.manifest.Get(def.Name); ok {
		return api.Fail(api.CodeConflict, nil, "core %q is already provided by the manifest", def.Name)
	}
	if _, ok := d.adapters[def.Renderer]; !ok {
		return api.Fail(api.CodeInvalid, nil, "unknown renderer %q", def.Renderer)
	}
	if def.Title == "" {
		def.Title = def.Name
	}
	switch def.Source {
	case customSourcePath:
		if !filepath.IsAbs(def.Path) {
			return api.Fail(api.CodeInvalid, nil, "core %q path must be absolute", def.Name)
		}
		info, err := os.Stat(def.Path)
		if err != nil {
			return api.Fail(api.CodeInvalid, err, "core %q path is not accessible", def.Name)
		}
		if !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
			return api.Fail(api.CodeInvalid, nil, "core %q path is not an executable file", def.Name)
		}
		if def.URL != "" || def.SHA256 != "" {
			return api.Fail(api.CodeInvalid, nil, "core %q: url and sha256 belong to source url", def.Name)
		}
	case customSourceURL:
		u, err := url.Parse(def.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return api.Fail(api.CodeInvalid, nil, "core %q url must be http or https", def.Name)
		}
		if u.User != nil {
			return api.Fail(api.CodeInvalid, nil, "core %q url must not carry credentials", def.Name)
		}
		if def.Path != "" {
			return api.Fail(api.CodeInvalid, nil, "core %q: path belongs to source path", def.Name)
		}
		if def.SHA256 != "" && !customSHA256RE.MatchString(def.SHA256) {
			return api.Fail(api.CodeInvalid, nil, "core %q sha256 must be 64 lowercase hex characters", def.Name)
		}
	default:
		return api.Fail(api.CodeInvalid, nil, "core %q source must be path or url", def.Name)
	}
	if len(def.VersionArgs) == 0 {
		def.VersionArgs = []string{"-v"}
	}
	for _, arg := range def.VersionArgs {
		if strings.TrimSpace(arg) == "" {
			return api.Fail(api.CodeInvalid, nil, "core %q version_args must not contain empty arguments", def.Name)
		}
	}
	return nil
}

// PutCustomCore validates and saves a custom core definition.
func (d *Daemon) PutCustomCore(ctx context.Context, def api.CustomCoreDef) (api.CoreInfo, error) {
	if err := d.validateCustomCore(&def); err != nil {
		return api.CoreInfo{}, err
	}
	d.customMu.Lock()
	defs, err := d.loadCustomCoresLocked()
	if err != nil {
		d.customMu.Unlock()
		return api.CoreInfo{}, api.Fail(api.CodeInternal, err, "load custom cores")
	}
	replaced := false
	for i := range defs {
		if defs[i].Name == def.Name {
			defs[i] = def
			replaced = true
			break
		}
	}
	if !replaced {
		defs = append(defs, def)
	}
	if err := d.saveCustomCoresLocked(defs); err != nil {
		d.customMu.Unlock()
		return api.CoreInfo{}, api.Fail(api.CodeInternal, err, "save custom cores")
	}
	d.customMu.Unlock()
	d.mu.Lock()
	delete(d.versions, def.Name)
	d.mu.Unlock()
	return d.customCoreInfo(def), nil
}

// DeleteCustomCore removes the definition and the downloaded binary.
func (d *Daemon) DeleteCustomCore(ctx context.Context, name string) error {
	if !customNameRE.MatchString(name) {
		return api.Fail(api.CodeInvalid, nil, "core name %q must match lowercase letters, digits and hyphens", name)
	}
	d.customMu.Lock()
	defs, err := d.loadCustomCoresLocked()
	if err != nil {
		d.customMu.Unlock()
		return api.Fail(api.CodeInternal, err, "load custom cores")
	}
	kept := defs[:0]
	found := false
	for _, def := range defs {
		if def.Name == name {
			found = true
			continue
		}
		kept = append(kept, def)
	}
	if !found {
		d.customMu.Unlock()
		return api.Fail(api.CodeNotFound, nil, "custom core %q not found", name)
	}
	if err := d.saveCustomCoresLocked(kept); err != nil {
		d.customMu.Unlock()
		return api.Fail(api.CodeInternal, err, "save custom cores")
	}
	d.customMu.Unlock()
	if err := os.RemoveAll(filepath.Dir(d.customBinaryPath(name))); err != nil {
		return api.Fail(api.CodeInternal, err, "remove custom core binary")
	}
	d.mu.Lock()
	delete(d.versions, name)
	if d.st.DefaultCore == name {
		d.st.DefaultCore = ""
		d.saveStateLocked()
	}
	d.mu.Unlock()
	d.publishState()
	return nil
}

// customCoreInfo converts a definition and its binary into the core item.
func (d *Daemon) customCoreInfo(def api.CustomCoreDef) api.CoreInfo {
	info := api.CoreInfo{
		Name:      def.Name,
		Title:     def.Title,
		Custom:    true,
		Renderer:  def.Renderer,
		Source:    def.Source,
		Path:      def.Path,
		URL:       def.URL,
		Installed: []string{},
	}
	bin := def.Path
	if def.Source == customSourceURL {
		bin = d.customBinaryPath(def.Name)
	}
	if _, err := os.Stat(bin); err == nil {
		if v := runCoreVersion(bin, def.VersionArgs); v != "" {
			info.Version = v
			info.Installed = []string{v}
		}
	}
	return info
}

// customInstallJob starts an install or update job for a url core. Path cores
// need no install and answer a conflict.
func (d *Daemon) customInstallJob(ctx context.Context, kind string, def api.CustomCoreDef) (api.JobRef, error) {
	if def.Source != customSourceURL {
		return api.JobRef{}, api.Fail(api.CodeConflict, nil,
			"core %s uses a local path: install and update are not applicable", def.Name)
	}
	j := d.newJob(kind)
	go func() {
		version, err := d.downloadCustomCore(context.Background(), j, def)
		if err != nil {
			d.fail(j, err)
			return
		}
		d.mu.Lock()
		d.versions[def.Name] = version
		d.mu.Unlock()
		d.publishState()
		d.done(j, d.customCoreInfo(def))
	}()
	return api.JobRef{JobID: j.ID}, nil
}

// downloadCustomCore fetches the binary, verifies the optional sha256 and
// switches it into place. The URL is never logged: it may carry a token.
func (d *Daemon) downloadCustomCore(ctx context.Context, j *job, def api.CustomCoreDef) (string, error) {
	target := d.customBinaryPath(def.Name)
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, def.URL, nil)
	if err != nil {
		return "", fmt.Errorf("core %s: build request", def.Name)
	}
	client := d.customHTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		// net/http errors embed the request URL, which may carry a token:
		// replace it with the host before the message reaches logs or jobs.
		return "", fmt.Errorf("core %s: download failed: %s", def.Name, redactCustomURL(err.Error(), def.URL))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("core %s: download failed: HTTP %d", def.Name, resp.StatusCode)
	}
	suffix, _ := randomHex(4)
	tmp := filepath.Join(dir, ".download-"+suffix)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	remove := true
	defer func() {
		if remove {
			os.Remove(tmp)
		}
	}()
	h := sha256.New()
	written, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxCustomCoreBytes+1))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", fmt.Errorf("core %s: download failed: %w", def.Name, err)
	}
	if written > maxCustomCoreBytes {
		return "", fmt.Errorf("core %s: download exceeds %d bytes", def.Name, int64(maxCustomCoreBytes))
	}
	d.progress(j, api.Progress{ID: def.Name, Stage: "download", Downloaded: written, Total: resp.ContentLength})
	sum := hex.EncodeToString(h.Sum(nil))
	if def.SHA256 != "" && sum != def.SHA256 {
		return "", fmt.Errorf("core %s: sha256 mismatch: got %s", def.Name, sum)
	}
	d.progress(j, api.Progress{ID: def.Name, Stage: "verify", Downloaded: written, Total: written, Done: true})
	if err := os.Chmod(tmp, 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, target); err != nil {
		return "", err
	}
	remove = false
	d.progress(j, api.Progress{ID: def.Name, Stage: "switch", Done: true})
	return runCoreVersion(target, def.VersionArgs), nil
}
