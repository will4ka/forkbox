package core

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Progress reports one installer stage.
type Progress struct {
	Core       string
	Stage      string // download | verify | extract | check | switch
	Downloaded int64
	Total      int64
}

// Installed is one installed version of a core.
type Installed struct {
	Name    string
	Version string
	Path    string // absolute path of the binary
	Current bool
	Size    int64
}

// CoreStatus is the manifest entry plus what is installed on disk.
type CoreStatus struct {
	Core            Core
	Installed       []Installed
	Current         string
	UpdateAvailable bool
}

// Installer downloads, verifies and installs core binaries.
type Installer struct {
	CoresDir   string
	Client     *http.Client
	Manifest   *Manifest
	OnProgress func(Progress)
	MaxBytes   int64
	RunCommand func(bin string, args ...string) (string, error)
}

// ErrCurrentVersion is returned when removing the version current points at.
var ErrCurrentVersion = errors.New("cannot remove the current version")

const defaultMaxBytes = 200 << 20

func (in *Installer) manifest() (*Manifest, error) {
	if in.Manifest != nil {
		return in.Manifest, nil
	}
	return LoadManifest()
}

func (in *Installer) client() *http.Client {
	if in.Client != nil {
		return in.Client
	}
	return http.DefaultClient
}

func (in *Installer) maxBytes() int64 {
	if in.MaxBytes > 0 {
		return in.MaxBytes
	}
	return defaultMaxBytes
}

func (in *Installer) progress(p Progress) {
	if in.OnProgress != nil {
		in.OnProgress(p)
	}
}

func (in *Installer) run(bin string, args ...string) (string, error) {
	if in.RunCommand != nil {
		return in.RunCommand(bin, args...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	return string(out), err
}

// Install downloads the manifest release, verifies the digest, extracts the
// binary, checks its version and switches current atomically.
func (in *Installer) Install(ctx context.Context, name, version string) (*Installed, error) {
	m, err := in.manifest()
	if err != nil {
		return nil, err
	}
	c, ok := m.Get(name)
	if !ok {
		return nil, fmt.Errorf("core %q is not in the manifest", name)
	}
	if version != "" && version != c.Version {
		return nil, fmt.Errorf("core %q has no release %q in the manifest", name, version)
	}
	key, err := PlatformKey()
	if err != nil {
		return nil, err
	}
	p, ok := c.Platforms[key]
	if !ok {
		return nil, fmt.Errorf("core %q has no artifact for %s", name, key)
	}
	ver := strings.TrimPrefix(c.Version, "v")

	tmpDir := filepath.Join(in.CoresDir, ".tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(tmpDir, "dl-*")
	if err != nil {
		return nil, err
	}
	tmpName := f.Name()
	defer os.Remove(tmpName)

	in.progress(Progress{Core: name, Stage: "download", Total: p.Size})
	got, err := in.download(ctx, f, c.DownloadURL(p), p.Size, name)
	f.Close()
	if err != nil {
		return nil, err
	}
	in.progress(Progress{Core: name, Stage: "verify", Total: p.Size})
	if !strings.EqualFold(got, p.SHA256) {
		return nil, fmt.Errorf("sha256 mismatch for %s: got %s, want %s", name, got, p.SHA256)
	}

	if err := os.MkdirAll(in.CoreDir(name), 0o700); err != nil {
		return nil, err
	}
	in.progress(Progress{Core: name, Stage: "extract"})
	stage, err := os.MkdirTemp(in.CoreDir(name), ".new-")
	if err != nil {
		return nil, err
	}
	if err := in.extract(tmpName, stage, c.Binary); err != nil {
		os.RemoveAll(stage)
		return nil, err
	}
	binPath := filepath.Join(stage, c.Binary)
	if err := os.Chmod(binPath, 0o755); err != nil {
		os.RemoveAll(stage)
		return nil, err
	}
	in.progress(Progress{Core: name, Stage: "check"})
	out, err := in.run(binPath, c.VersionArgs...)
	if err != nil {
		os.RemoveAll(stage)
		return nil, fmt.Errorf("core %s version check failed: %w (%s)", name, err, strings.TrimSpace(out))
	}
	v, err := ParseCoreVersion(out)
	if err != nil {
		os.RemoveAll(stage)
		return nil, fmt.Errorf("core %s version: %w", name, err)
	}
	if strings.TrimPrefix(v, "v") != ver {
		os.RemoveAll(stage)
		return nil, fmt.Errorf("core %s version mismatch: binary reports %q, want %q", name, v, ver)
	}
	in.progress(Progress{Core: name, Stage: "switch"})
	if err := in.switchTo(name, ver, c.Binary, stage); err != nil {
		os.RemoveAll(stage)
		return nil, err
	}
	return in.installed(name, ver, c.Binary)
}

// download streams src into f, returns the hex sha256 and enforces MaxBytes.
func (in *Installer) download(ctx context.Context, f *os.File, url string, total int64, coreName string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := in.client().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: %s", url, resp.Status)
	}
	if total == 0 {
		total = resp.ContentLength
	}
	limit := in.maxBytes()
	h := sha256.New()
	pw := &progressWriter{core: coreName, total: total, cb: in.OnProgress}
	n, err := io.Copy(io.MultiWriter(f, h, pw), io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", err
	}
	if n > limit {
		return "", fmt.Errorf("download exceeds the %d byte limit", limit)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type progressWriter struct {
	size  int64
	total int64
	cb    func(Progress)
	core  string
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.size += int64(len(p))
	if w.cb != nil {
		w.cb(Progress{Core: w.core, Stage: "download", Downloaded: w.size, Total: w.total})
	}
	return len(p), nil
}

// extract unpacks the archive into dir keeping only the regular file named
// binary. It refuses path traversal and links to the binary.
func (in *Installer) extract(file, dir, binary string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	var magic [4]byte
	n, _ := io.ReadFull(f, magic[:])
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	isZip := n == 4 && magic[0] == 'P' && magic[1] == 'K'
	isGz := n >= 2 && magic[0] == 0x1f && magic[1] == 0x8b
	if isZip {
		return extractZip(file, dir, binary)
	}
	if isGz || strings.HasSuffix(file, ".tar.gz") || strings.HasSuffix(file, ".tgz") {
		return extractGzOrTar(f, file, dir, binary)
	}
	return fmt.Errorf("unsupported archive format for %s", filepath.Base(file))
}

// extractGzOrTar handles both a .tar.gz and a single gzipped binary, which is
// how some cores ship: the decompressed stream becomes the binary when it is not
// a tar archive.
func extractGzOrTar(r io.Reader, file, dir, binary string) error {
	if strings.HasSuffix(file, ".tar.gz") || strings.HasSuffix(file, ".tgz") {
		return extractTarGz(r, dir, binary)
	}
	zr, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer zr.Close()
	br := bufio.NewReader(zr)
	hdr, _ := br.Peek(512)
	if len(hdr) == 512 && string(hdr[257:262]) == "ustar" {
		// Peek did not consume, so the tar reader starts at the header.
		return extractTar(br, dir, binary)
	}
	return writeEntry(filepath.Join(dir, binary), br)
}

func safeEntryName(name string) (string, error) {
	clean := path.Clean(strings.ReplaceAll(name, `\`, "/"))
	if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("archive entry %q escapes the target directory", name)
	}
	return clean, nil
}

func extractTarGz(r io.Reader, dir, binary string) error {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer zr.Close()
	return extractTar(zr, dir, binary)
}

// extractTar unpacks an uncompressed tar stream, keeping only the binary.
func extractTar(r io.Reader, dir, binary string) error {
	tr := tar.NewReader(r)
	found := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		clean, err := safeEntryName(hdr.Name)
		if err != nil {
			return err
		}
		base := path.Base(clean)
		switch hdr.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			if base == binary {
				return fmt.Errorf("archive entry %q links the binary", hdr.Name)
			}
			continue
		case tar.TypeReg:
		default:
			continue
		}
		if base != binary {
			continue
		}
		if err := writeEntry(filepath.Join(dir, binary), tr); err != nil {
			return err
		}
		found = true
	}
	if !found {
		return fmt.Errorf("binary %q not found in archive", binary)
	}
	return nil
}

func extractZip(file, dir, binary string) error {
	zr, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer zr.Close()
	found := false
	for _, f := range zr.File {
		clean, err := safeEntryName(f.Name)
		if err != nil {
			return err
		}
		base := path.Base(clean)
		mode := f.FileInfo().Mode()
		if mode&os.ModeSymlink != 0 {
			if base == binary {
				return fmt.Errorf("archive entry %q links the binary", f.Name)
			}
			continue
		}
		if !mode.IsRegular() || base != binary {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = writeEntry(filepath.Join(dir, binary), rc)
		rc.Close()
		if err != nil {
			return err
		}
		found = true
	}
	if !found {
		return fmt.Errorf("binary %q not found in archive", binary)
	}
	return nil
}

func writeEntry(dst string, r io.Reader) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// switchTo moves the staging directory into place and repoints current.
func (in *Installer) switchTo(name, ver, binary, stage string) error {
	coreDir := in.CoreDir(name)
	if err := os.MkdirAll(coreDir, 0o700); err != nil {
		return err
	}
	target := filepath.Join(coreDir, ver)
	if _, err := os.Stat(target); err == nil {
		old := filepath.Join(coreDir, ".old-"+randSuffix())
		if err := os.Rename(target, old); err != nil {
			return err
		}
		if err := os.Rename(stage, target); err != nil {
			os.Rename(old, target)
			return err
		}
		os.RemoveAll(old)
	} else if err := os.Rename(stage, target); err != nil {
		return err
	}
	linkTmp := filepath.Join(coreDir, "current.tmp-"+randSuffix())
	if err := os.Symlink(filepath.Join(ver, binary), linkTmp); err != nil {
		return err
	}
	if err := os.Rename(linkTmp, filepath.Join(coreDir, "current")); err != nil {
		os.Remove(linkTmp)
		return err
	}
	_ = os.WriteFile(filepath.Join(coreDir, ".version"), []byte(filepath.Join(ver, binary)+"\n"+ver+"\n"), 0o644)
	in.gc(name, ver)
	return nil
}

// gc keeps the current version and the newest other one, deleting the rest.
func (in *Installer) gc(name, current string) {
	coreDir := in.CoreDir(name)
	entries, err := os.ReadDir(coreDir)
	if err != nil {
		return
	}
	type vers struct {
		name string
		mod  time.Time
	}
	var list []vers
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || e.Name() == current {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		list = append(list, vers{e.Name(), info.ModTime()})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mod.After(list[j].mod) })
	for i, v := range list {
		if i == 0 {
			continue // newest previous version is kept
		}
		os.RemoveAll(filepath.Join(coreDir, v.name))
	}
}

func (in *Installer) installed(name, ver, binary string) (*Installed, error) {
	p := filepath.Join(in.CoreDir(name), ver, binary)
	info, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	return &Installed{Name: name, Version: ver, Path: p, Current: true, Size: info.Size()}, nil
}

// InstallFile installs a local tar.gz/zip archive or a bare binary. The digest
// is not verified; the version is read from the binary itself.
func (in *Installer) InstallFile(ctx context.Context, name, file string) (*Installed, error) {
	var c Core
	if m, err := in.manifest(); err == nil {
		c, _ = m.Get(name)
	}
	binary := c.Binary
	args := c.VersionArgs
	if binary == "" {
		binary = filepath.Base(file)
		args = []string{"version"}
	}
	coreDir := in.CoreDir(name)
	if err := os.MkdirAll(coreDir, 0o700); err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(coreDir, ".new-")
	if err != nil {
		return nil, err
	}
	src, err := os.Open(file)
	if err != nil {
		os.RemoveAll(stage)
		return nil, err
	}
	defer src.Close()
	var magic [4]byte
	n, _ := io.ReadFull(src, magic[:])
	src.Seek(0, io.SeekStart)
	if n >= 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		if err := extractGzOrTar(src, file, stage, binary); err != nil {
			os.RemoveAll(stage)
			return nil, err
		}
	} else if n == 4 && magic[0] == 'P' && magic[1] == 'K' {
		if err := extractZip(file, stage, binary); err != nil {
			os.RemoveAll(stage)
			return nil, err
		}
	} else {
		if err := writeEntry(filepath.Join(stage, binary), src); err != nil {
			os.RemoveAll(stage)
			return nil, err
		}
	}
	binPath := filepath.Join(stage, binary)
	if err := os.Chmod(binPath, 0o755); err != nil {
		os.RemoveAll(stage)
		return nil, err
	}
	ver := ""
	if out, err := in.run(binPath, args...); err == nil {
		ver, _ = ParseCoreVersion(out)
	}
	if ver == "" {
		sum, err := fileSHA256(file)
		if err != nil {
			os.RemoveAll(stage)
			return nil, err
		}
		ver = "unknown-" + sum[:8]
	}
	ver = strings.TrimPrefix(ver, "v")
	if err := in.switchTo(name, ver, binary, stage); err != nil {
		os.RemoveAll(stage)
		return nil, err
	}
	return in.installed(name, ver, binary)
}

func fileSHA256(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Remove deletes one installed version unless current points at it.
func (in *Installer) Remove(name, version string) error {
	cur, _ := in.currentTarget(name)
	if cur == version {
		return ErrCurrentVersion
	}
	dir := filepath.Join(in.CoreDir(name), version)
	if _, err := os.Stat(dir); err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// Binary returns the current binary path and version (cached on disk).
func (in *Installer) Binary(name string) (string, string, error) {
	target, err := in.currentTarget(name)
	if err != nil {
		return "", "", err
	}
	binary := filepath.Base(target)
	if m, err := in.manifest(); err == nil {
		if c, ok := m.Get(name); ok {
			binary = c.Binary
		}
	}
	p := filepath.Join(in.CoreDir(name), target, binary)
	if _, err := os.Stat(p); err != nil {
		return "", "", err
	}
	cache := filepath.Join(in.CoreDir(name), ".version")
	if data, err := os.ReadFile(cache); err == nil {
		parts := strings.Split(strings.TrimSpace(string(data)), "\n")
		if len(parts) >= 2 && parts[0] == filepath.Join(target, binary) {
			return p, parts[1], nil
		}
	}
	args := []string{"version"}
	if m, err := in.manifest(); err == nil {
		if c, ok := m.Get(name); ok {
			args = c.VersionArgs
		}
	}
	out, err := in.run(p, args...)
	if err != nil {
		return "", "", err
	}
	v, err := ParseCoreVersion(out)
	if err != nil {
		return "", "", err
	}
	_ = os.WriteFile(cache, []byte(filepath.Join(target, binary)+"\n"+v+"\n"), 0o644)
	return p, v, nil
}

func (in *Installer) currentTarget(name string) (string, error) {
	link, err := os.Readlink(filepath.Join(in.CoreDir(name), "current"))
	if err != nil {
		return "", err
	}
	return filepath.Dir(link), nil
}

// List reports installed versions per core directory and the manifest.
func (in *Installer) List() ([]CoreStatus, error) {
	m, err := in.manifest()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(in.CoresDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	dirs := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			dirs[e.Name()] = true
		}
	}
	for _, c := range m.Cores {
		dirs[c.Name] = true
	}
	names := make([]string, 0, len(dirs))
	for n := range dirs {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []CoreStatus
	for _, name := range names {
		c, ok := m.Get(name)
		if !ok {
			// Installed but no longer in the catalog: not offered, not listed.
			continue
		}
		st := CoreStatus{Core: c}
		if cur, err := in.currentTarget(name); err == nil {
			st.Current = cur
		}
		vers, _ := os.ReadDir(in.CoreDir(name))
		for _, e := range vers {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			binary := c.Binary
			if binary == "" {
				binary = "sing-box"
			}
			info, err := os.Stat(filepath.Join(in.CoreDir(name), e.Name(), binary))
			if err != nil {
				continue
			}
			st.Installed = append(st.Installed, Installed{
				Name: name, Version: e.Name(),
				Path:    filepath.Join(in.CoreDir(name), e.Name(), binary),
				Current: e.Name() == st.Current, Size: info.Size(),
			})
		}
		sort.Slice(st.Installed, func(i, j int) bool { return st.Installed[i].Version > st.Installed[j].Version })
		st.UpdateAvailable = c.Version != "" && st.Current != strings.TrimPrefix(c.Version, "v")
		out = append(out, st)
	}
	return out, nil
}

// CoreDir is the directory holding all versions of one core.
func (in *Installer) CoreDir(name string) string { return filepath.Join(in.CoresDir, name) }

func randSuffix() string {
	f, err := os.CreateTemp("", "sfx-*")
	if err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	name := filepath.Base(f.Name())
	f.Close()
	os.Remove(f.Name())
	return strings.TrimPrefix(name, "sfx-")
}
