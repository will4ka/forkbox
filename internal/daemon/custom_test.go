package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"forkbox/internal/api"
)

// writeCoreScript writes an executable that prints "<name> version <version>".
func writeCoreScript(t *testing.T, name, version string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	script := "#!/bin/sh\necho \"" + name + " version " + version + "\"\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCustomPathCore(t *testing.T) {
	d := newEnv(t)
	ctx := context.Background()
	bin := writeCoreScript(t, "mybox", "2.3.4")

	def := api.CustomCoreDef{
		Name: "mybox", Title: "My Box", Renderer: "sing-box",
		Source: "path", Path: bin,
	}
	info, err := d.PutCustomCore(ctx, def)
	if err != nil {
		t.Fatalf("put custom core: %v", err)
	}
	if !info.Custom || info.Renderer != "sing-box" || info.Source != "path" || info.Path != bin {
		t.Fatalf("core item = %+v", info)
	}
	if info.Version != "2.3.4" {
		t.Fatalf("version = %q", info.Version)
	}

	// The definition lands in custom-cores.yaml with mode 0600.
	st, err := os.Stat(d.customCoresPath())
	if err != nil {
		t.Fatalf("custom-cores.yaml: %v", err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("custom-cores.yaml mode = %v", st.Mode().Perm())
	}

	list, err := d.Cores(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range list.Items {
		if c.Name == "mybox" {
			found = true
			if !c.Custom || c.Renderer != "sing-box" || c.Source != "path" || c.Version != "2.3.4" {
				t.Fatalf("listed custom core = %+v", c)
			}
		}
	}
	if !found {
		t.Fatalf("custom core not listed: %+v", list.Items)
	}

	ad, ok := d.adapterFor("mybox")
	if !ok || ad.Name() != "sing-box" {
		t.Fatalf("adapterFor = %v, %v", ad, ok)
	}
	gotBin, gotVer, err := d.coreBinary("mybox")
	if err != nil || gotBin != bin || gotVer != "2.3.4" {
		t.Fatalf("coreBinary = %q, %q, %v", gotBin, gotVer, err)
	}
	if v := d.coreVersion("mybox"); v != "2.3.4" {
		t.Fatalf("coreVersion = %q", v)
	}
	if err := d.SetDefaultCore(ctx, "mybox"); err != nil {
		t.Fatalf("default custom core: %v", err)
	}

	// Path cores have no install or update step.
	if _, err := d.InstallCore(ctx, "mybox", api.InstallCoreRequest{}); api.CodeOf(err) != api.CodeConflict {
		t.Fatalf("install path core = %v", err)
	}
	if _, err := d.UpdateCore(ctx, "mybox"); api.CodeOf(err) != api.CodeConflict {
		t.Fatalf("update path core = %v", err)
	}

	if err := d.DeleteCustomCore(ctx, "mybox"); err != nil {
		t.Fatalf("delete custom core: %v", err)
	}
	if err := d.DeleteCustomCore(ctx, "mybox"); api.CodeOf(err) != api.CodeNotFound {
		t.Fatalf("delete unknown = %v", err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("path core binary must be left alone: %v", err)
	}
	list, err = d.Cores(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list.Items {
		if c.Name == "mybox" {
			t.Fatalf("custom core still listed: %+v", c)
		}
	}
}

func TestCustomCoreValidation(t *testing.T) {
	d := newEnv(t)
	ctx := context.Background()
	bin := writeCoreScript(t, "okbox", "1.0.0")

	cases := []struct {
		name string
		def  api.CustomCoreDef
		want string
	}{
		{"bad name", api.CustomCoreDef{Name: "MyBox", Renderer: "sing-box", Source: "path", Path: bin}, api.CodeInvalid},
		{"empty name", api.CustomCoreDef{Renderer: "sing-box", Source: "path", Path: bin}, api.CodeInvalid},
		{"unknown renderer", api.CustomCoreDef{Name: "x-box", Renderer: "nope", Source: "path", Path: bin}, api.CodeInvalid},
		{"relative path", api.CustomCoreDef{Name: "x-box", Renderer: "sing-box", Source: "path", Path: "bin/x"}, api.CodeInvalid},
		{"missing file", api.CustomCoreDef{Name: "x-box", Renderer: "sing-box", Source: "path", Path: "/nonexistent/core"}, api.CodeInvalid},
		{"not executable", api.CustomCoreDef{Name: "x-box", Renderer: "sing-box", Source: "path", Path: writePlainFile(t)}, api.CodeInvalid},
		{"non-http url", api.CustomCoreDef{Name: "x-box", Renderer: "sing-box", Source: "url", URL: "ftp://example.com/core"}, api.CodeInvalid},
		{"bad sha256", api.CustomCoreDef{Name: "x-box", Renderer: "sing-box", Source: "url", URL: "https://example.com/core", SHA256: "zz"}, api.CodeInvalid},
		{"missing source", api.CustomCoreDef{Name: "x-box", Renderer: "sing-box"}, api.CodeInvalid},
		{"manifest collision", api.CustomCoreDef{Name: "sing-box", Renderer: "sing-box", Source: "path", Path: bin}, api.CodeConflict},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := d.PutCustomCore(ctx, c.def); api.CodeOf(err) != c.want {
				t.Fatalf("code = %q, want %q (err %v)", api.CodeOf(err), c.want, err)
			}
		})
	}
}

func writePlainFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plain")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCustomURLInstall(t *testing.T) {
	d := newEnv(t)
	ctx := context.Background()

	payload := []byte("#!/bin/sh\necho \"urlbox version 5.0.1\"\n")
	var body atomic.Value
	body.Store(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body.Load().([]byte))
	}))
	defer srv.Close()
	d.customHTTP = srv.Client()

	sum := sha256.Sum256(payload)
	def := api.CustomCoreDef{
		Name: "urlbox", Title: "URL Box", Renderer: "sing-box",
		Source: "url", URL: srv.URL + "/urlbox", SHA256: hex.EncodeToString(sum[:]),
	}
	if _, err := d.PutCustomCore(ctx, def); err != nil {
		t.Fatalf("put url core: %v", err)
	}
	ref, err := d.InstallCore(ctx, "urlbox", api.InstallCoreRequest{})
	if err != nil {
		t.Fatalf("install url core: %v", err)
	}
	j := waitJob(t, d, ref.JobID)
	if j.State != api.JobDone {
		t.Fatalf("install job = %+v", j)
	}
	target := d.customBinaryPath("urlbox")
	st, err := os.Stat(target)
	if err != nil {
		t.Fatalf("downloaded binary: %v", err)
	}
	if st.Mode().Perm() != 0o755 {
		t.Fatalf("binary mode = %v", st.Mode().Perm())
	}
	if v := d.coreVersion("urlbox"); v != "5.0.1" {
		t.Fatalf("version = %q", v)
	}
	list, err := d.Cores(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list.Items {
		if c.Name == "urlbox" && (c.Version != "5.0.1" || !c.Custom || c.Source != "url") {
			t.Fatalf("listed url core = %+v", c)
		}
	}

	// Update re-downloads the current content.
	newPayload := []byte("#!/bin/sh\necho \"urlbox version 5.0.2\"\n")
	newSum := sha256.Sum256(newPayload)
	body.Store(newPayload)
	def.SHA256 = hex.EncodeToString(newSum[:])
	if _, err := d.PutCustomCore(ctx, def); err != nil {
		t.Fatalf("put updated url core: %v", err)
	}
	ref, err = d.UpdateCore(ctx, "urlbox")
	if err != nil {
		t.Fatalf("update url core: %v", err)
	}
	if j := waitJob(t, d, ref.JobID); j.State != api.JobDone {
		t.Fatalf("update job = %+v", j)
	}
	if v := d.coreVersion("urlbox"); v != "5.0.2" {
		t.Fatalf("version after update = %q", v)
	}

	// A wrong digest fails the job and leaves no binary.
	wrong := def
	wrong.Name = "badbox"
	wrong.URL = srv.URL + "/badbox"
	wrong.SHA256 = strings.Repeat("0", 64)
	if _, err := d.PutCustomCore(ctx, wrong); err != nil {
		t.Fatalf("put badbox: %v", err)
	}
	ref, err = d.InstallCore(ctx, "badbox", api.InstallCoreRequest{})
	if err != nil {
		t.Fatalf("install badbox: %v", err)
	}
	j = waitJob(t, d, ref.JobID)
	if j.State != api.JobError || !strings.Contains(j.Error, "sha256 mismatch") {
		t.Fatalf("bad digest job = %+v", j)
	}
	if _, err := os.Stat(d.customBinaryPath("badbox")); !os.IsNotExist(err) {
		t.Fatalf("bad digest left a binary: %v", err)
	}

	// Deleting a url core removes the downloaded binary.
	if err := d.DeleteCustomCore(ctx, "urlbox"); err != nil {
		t.Fatalf("delete url core: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("binary not removed: %v", err)
	}
	if _, err := os.Stat(d.customCoresPath()); err != nil {
		t.Fatalf("definition file: %v", err)
	}
}

func TestRedactCustomURL(t *testing.T) {
	raw := "https://cdn.example.com/core?token=secret"
	msg := `Get "` + raw + `": connection refused`
	got := redactCustomURL(msg, raw)
	if strings.Contains(got, "secret") || !strings.Contains(got, "cdn.example.com") {
		t.Fatalf("redacted message = %q", got)
	}
}

func TestRunCoreVersionFallsBackToSubcommand(t *testing.T) {
	// A binary that rejects -v (like sing-box) must still report its version.
	path := filepath.Join(t.TempDir(), "sb")
	script := "#!/bin/sh\n[ \"$1\" = version ] && echo \"sb version 9.9.9\" || exit 2\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"-v"}, {"version"}} {
		if got := runCoreVersion(path, args); got != "9.9.9" {
			t.Fatalf("runCoreVersion(%q) = %q", args, got)
		}
	}
	if got := runCoreVersion(path, []string{"--bogus"}); got != "" {
		t.Fatalf("explicit args must not fall back, got %q", got)
	}
}
