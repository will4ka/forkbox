package core

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

type entry struct {
	name     string
	body     string
	typeflag byte
	linkname string
}

func tarGz(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, e := range entries {
		tf := e.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		hdr := &tar.Header{Name: e.name, Mode: 0o755, Typeflag: tf, Linkname: e.linkname}
		if tf == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if tf == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func zipFile(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		if e.typeflag == tar.TypeSymlink {
			hdr := &zip.FileHeader{Name: e.name}
			hdr.SetMode(os.ModeSymlink | 0o777)
			w, err := zw.CreateHeader(hdr)
			if err != nil {
				t.Fatal(err)
			}
			io.WriteString(w, e.linkname)
			continue
		}
		hdr := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		hdr.SetMode(0o755)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, e.body)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func script(version string) string {
	return "#!/bin/sh\necho \"sing-box version " + version + "\"\n"
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

type rewriteTransport struct{ target *url.URL }

func (rt rewriteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme = rt.target.Scheme
	r.URL.Host = rt.target.Host
	return http.DefaultTransport.RoundTrip(r)
}

type fixture struct {
	srv       *httptest.Server
	installer *Installer
	manifest  *Manifest
}

func newFixture(t *testing.T, version, asset string, artifact []byte) *fixture {
	t.Helper()
	key, err := PlatformKey()
	if err != nil {
		t.Skipf("unsupported arch: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/"+asset) {
			http.NotFound(w, r)
			return
		}
		w.Write(artifact)
	}))
	t.Cleanup(srv.Close)
	y := fmt.Sprintf(`version: 1
cores:
  - name: test-core
    title: Test
    repo: example/test
    version: v%s
    license: MIT
    binary: sing-box
    version_args: [version]
    platforms:
      %s:
        asset: %s
        sha256: %s
        size: %d
`, version, key, asset, sha(artifact), len(artifact))
	m, err := parseManifest([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(srv.URL)
	in := &Installer{
		CoresDir: t.TempDir(),
		Client:   &http.Client{Transport: rewriteTransport{target: u}},
		Manifest: m,
	}
	return &fixture{srv: srv, installer: in, manifest: m}
}

func TestInstallHappyPath(t *testing.T) {
	f := newFixture(t, "1.2.3", "test.tar.gz", tarGz(t,
		entry{name: "pkg/", typeflag: tar.TypeDir},
		entry{name: "pkg/sing-box", body: script("1.2.3")},
		entry{name: "pkg/LICENSE", body: "MIT"},
		entry{name: "pkg/README.md", body: "readme"},
	))
	got, err := f.installer.Install(context.Background(), "test-core", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != "1.2.3" || !got.Current {
		t.Fatalf("unexpected installed %+v", got)
	}
	if _, err := os.Stat(filepath.Join(f.installer.CoreDir("test-core"), "1.2.3", "sing-box")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.installer.CoreDir("test-core"), "1.2.3", "LICENSE")); !os.IsNotExist(err) {
		t.Fatalf("LICENSE should not be extracted: %v", err)
	}
	link, err := os.Readlink(filepath.Join(f.installer.CoreDir("test-core"), "current"))
	if err != nil {
		t.Fatal(err)
	}
	if link != filepath.Join("1.2.3", "sing-box") {
		t.Fatalf("current -> %q", link)
	}
	bin, ver, err := f.installer.Binary("test-core")
	if err != nil || ver != "1.2.3" {
		t.Fatalf("binary %q %q %v", bin, ver, err)
	}
	if _, err := os.Stat(filepath.Join(f.installer.CoresDir, ".tmp", "x")); !os.IsNotExist(err) {
		t.Fatalf("unexpected tmp: %v", err)
	}
}

func gzipFile(t *testing.T, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestInstallSingleGz covers cores that ship a bare gzipped binary (mihomo):
// the decompressed stream is the binary itself, not a tar archive.
func TestInstallSingleGz(t *testing.T) {
	f := newFixture(t, "1.2.3", "mihomo-linux-amd64-v3.gz", gzipFile(t, script("1.2.3")))
	got, err := f.installer.Install(context.Background(), "test-core", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != "1.2.3" || !got.Current {
		t.Fatalf("unexpected installed %+v", got)
	}
	body, err := os.ReadFile(got.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != script("1.2.3") {
		t.Fatalf("binary body = %q", body)
	}
}

func TestInstallSHA256Mismatch(t *testing.T) {
	f := newFixture(t, "1.2.3", "test.tar.gz", tarGz(t, entry{name: "sing-box", body: script("1.2.3")}))
	p := f.installer.Manifest.Cores[0].Platforms[mustKey(t)]
	p.SHA256 = strings.Repeat("0", 64)
	f.installer.Manifest.Cores[0].Platforms[mustKey(t)] = p
	if _, err := f.installer.Install(context.Background(), "test-core", ""); err == nil {
		t.Fatal("expected sha mismatch")
	}
	if _, err := os.Stat(filepath.Join(f.installer.CoreDir("test-core"), "1.2.3")); !os.IsNotExist(err) {
		t.Fatal("version dir must not exist")
	}
	tmp, _ := os.ReadDir(filepath.Join(f.installer.CoresDir, ".tmp"))
	if len(tmp) != 0 {
		t.Fatalf("tmp not cleaned: %v", tmp)
	}
}

func TestInstallRejectsTraversalZip(t *testing.T) {
	f := newFixture(t, "1.2.3", "x.zip", zipFile(t,
		entry{name: "../../etc/x", body: "x"},
		entry{name: "sing-box", body: script("1.2.3")},
	))
	if _, err := f.installer.Install(context.Background(), "test-core", ""); err == nil || !strings.Contains(err.Error(), "escapes") {
		t.Fatalf("expected traversal error, got %v", err)
	}
}

func TestInstallRejectsSymlinkBinary(t *testing.T) {
	f := newFixture(t, "1.2.3", "test.tar.gz", tarGz(t,
		entry{name: "sing-box", typeflag: tar.TypeSymlink, linkname: "/bin/sh"},
	))
	if _, err := f.installer.Install(context.Background(), "test-core", ""); err == nil || !strings.Contains(err.Error(), "links the binary") {
		t.Fatalf("expected symlink refusal, got %v", err)
	}
}

func TestInstallMissingBinary(t *testing.T) {
	f := newFixture(t, "1.2.3", "test.tar.gz", tarGz(t, entry{name: "LICENSE", body: "MIT"}))
	if _, err := f.installer.Install(context.Background(), "test-core", ""); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found, got %v", err)
	}
}

func mustKey(t *testing.T) string {
	t.Helper()
	k, err := PlatformKey()
	if err != nil {
		t.Skip(err)
	}
	return k
}

func installVersion(t *testing.T, f *fixture, version string, mod time.Time) {
	t.Helper()
	f.manifest.Cores[0].Version = "v" + version
	art := tarGz(t, entry{name: "sing-box", body: script(version)})
	f.manifest.Cores[0].Platforms[mustKey(t)] = Platform{Asset: "a.tar.gz", SHA256: sha(art), Size: int64(len(art))}
	f.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(art) })
	if _, err := f.installer.Install(context.Background(), "test-core", ""); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.installer.CoreDir("test-core"), version)
	if err := os.Chtimes(dir, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func TestInstallGCAndRemove(t *testing.T) {
	f := newFixture(t, "1.2.1", "a.tar.gz", tarGz(t, entry{name: "sing-box", body: script("1.2.1")}))
	now := time.Now()
	installVersion(t, f, "1.2.1", now.Add(-3*time.Hour))
	installVersion(t, f, "1.2.2", now.Add(-2*time.Hour))
	installVersion(t, f, "1.2.3", now)

	entries, _ := os.ReadDir(f.installer.CoreDir("test-core"))
	var versions []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			versions = append(versions, e.Name())
		}
	}
	sort.Strings(versions)
	if len(versions) != 2 || versions[0] != "1.2.2" || versions[1] != "1.2.3" {
		t.Fatalf("gc left %v", versions)
	}
	if _, _, err := f.installer.Binary("test-core"); err != nil {
		t.Fatal(err)
	}
	if err := f.installer.Remove("test-core", "1.2.3"); err != ErrCurrentVersion {
		t.Fatalf("removing current: %v", err)
	}
	if err := f.installer.Remove("test-core", "1.2.2"); err != nil {
		t.Fatal(err)
	}
}

func TestInstallFile(t *testing.T) {
	f := newFixture(t, "1.2.3", "a.tar.gz", tarGz(t, entry{name: "sing-box", body: script("1.2.3")}))
	archive := filepath.Join(t.TempDir(), "core.tar.gz")
	if err := os.WriteFile(archive, tarGz(t, entry{name: "sing-box", body: script("1.2.3")}), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := f.installer.InstallFile(context.Background(), "test-core", archive)
	if err != nil || got.Version != "1.2.3" {
		t.Fatalf("archive: %+v %v", got, err)
	}
	bare := filepath.Join(t.TempDir(), "sing-box")
	if err := os.WriteFile(bare, []byte("#!/bin/sh\necho 'sing-box version 2.0.0'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = f.installer.InstallFile(context.Background(), "test-core", bare)
	if err != nil || got.Version != "2.0.0" {
		t.Fatalf("bare: %+v %v", got, err)
	}
	junk := filepath.Join(t.TempDir(), "junk")
	if err := os.WriteFile(junk, []byte("#!/bin/sh\nexit 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = f.installer.InstallFile(context.Background(), "test-core", junk)
	if err != nil || !strings.HasPrefix(got.Version, "unknown-") || len(got.Version) != len("unknown-")+8 {
		t.Fatalf("junk: %+v %v", got, err)
	}
}

func TestList(t *testing.T) {
	f := newFixture(t, "1.2.3", "a.tar.gz", tarGz(t, entry{name: "sing-box", body: script("1.2.3")}))
	if _, err := f.installer.Install(context.Background(), "test-core", ""); err != nil {
		t.Fatal(err)
	}
	list, err := f.installer.List()
	if err != nil || len(list) == 0 {
		t.Fatalf("list: %v %v", list, err)
	}
	var st *CoreStatus
	for i := range list {
		if list[i].Core.Name == "test-core" {
			st = &list[i]
		}
	}
	if st == nil || st.Current != "1.2.3" || len(st.Installed) != 1 || !st.Installed[0].Current || st.UpdateAvailable {
		t.Fatalf("status %+v", st)
	}
}

func TestParseCoreVersion(t *testing.T) {
	cases := map[string]string{
		"sing-box version 1.14.7-lx.48\n\nEnvironment: go1.26.11": "1.14.7-lx.48",
		"Xray 26.11.9 (Xray, Penetrates Everything.) 676eaf6":     "26.11.9",
		"sing-box version 1.13.0.h5":                              "1.13.0.h5",
	}
	for in, want := range cases {
		got, err := ParseCoreVersion(in)
		if err != nil || got != want {
			t.Fatalf("%q: got %q %v", in, got, err)
		}
	}
	if _, err := ParseCoreVersion("no version here"); err == nil {
		t.Fatal("expected error")
	}
}

func TestManifestEmbedded(t *testing.T) {
	m, err := LoadManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sing-box-lx", "sing-box", "hiddify-sing-box", "xray"} {
		c, ok := m.Get(name)
		if !ok {
			t.Fatalf("missing core %s", name)
		}
		if len(c.VersionArgs) == 0 || c.Binary == "" || len(c.Features) == 0 {
			t.Fatalf("incomplete core %+v", c)
		}
		for _, p := range c.Platforms {
			if len(p.SHA256) != 64 || p.Size <= 0 || p.Asset == "" {
				t.Fatalf("bad platform %+v", p)
			}
		}
	}
}
