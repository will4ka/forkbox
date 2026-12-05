package geo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DefaultMaxBytes caps a single rule-set download at 64 MiB.
const DefaultMaxBytes int64 = 64 << 20

// staleAfter is the age after which an installed rule-set is reported stale.
const staleAfter = 30 * 24 * time.Hour

// progressStep is how often OnProgress is called while reading a body.
const progressStep = 64 << 10

// srsMagic is the first bytes of a sing-box rule-set file.
const srsMagic = "SRS"

// Progress reports the download state of one rule-set.
type Progress struct {
	ID         string
	Downloaded int64
	Total      int64
	Done       bool
	Err        string
}

// DownloadResult is the outcome of downloading one rule-set.
type DownloadResult struct {
	ID      string
	Path    string
	Size    int64
	Err     error
	Updated bool
}

// Installed describes a rule-set already present in the download directory.
type Installed struct {
	ID      string
	Path    string
	Size    int64
	ModTime time.Time
	Stale   bool
}

// Downloader fetches SRS rule-sets into Dir.
type Downloader struct {
	// Base is the HTTP client; nil means http.DefaultClient.
	Base *http.Client
	// Dir is the directory rule-sets are stored in.
	Dir string
	// MaxBytes caps one download; zero means DefaultMaxBytes.
	MaxBytes int64
	// Catalog resolves ids to URLs; may be nil.
	Catalog *Catalog
	// CustomURL resolves ids the catalog does not know; may be nil.
	CustomURL func(id string) (string, bool)
	// OnProgress is called periodically and once per finished download; may be nil.
	OnProgress func(Progress)
}

func validID(id string) bool {
	if id == "" || id == "." || strings.Contains(id, "..") {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z',
			r >= '0' && r <= '9', r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

// Path returns the file path of a rule-set id.
func (d *Downloader) path(id string) string {
	return filepath.Join(d.Dir, id+".srs")
}

func (d *Downloader) maxBytes() int64 {
	if d.MaxBytes > 0 {
		return d.MaxBytes
	}
	return DefaultMaxBytes
}

func (d *Downloader) client() *http.Client {
	if d.Base != nil {
		return d.Base
	}
	return http.DefaultClient
}

func (d *Downloader) progress(p Progress) {
	if d.OnProgress != nil {
		d.OnProgress(p)
	}
}

func (d *Downloader) resolve(id string) (string, error) {
	if d.Catalog != nil {
		if u, ok := d.Catalog.URL(id); ok {
			return u, nil
		}
	}
	if d.CustomURL != nil {
		if u, ok := d.CustomURL(id); ok && u != "" {
			return u, nil
		}
	}
	return "", fmt.Errorf("geo: no URL for rule-set %q", id)
}

// Download fetches every id independently: one failing id does not stop the
// others. The returned error is non-nil when at least one id failed and joins
// the per-id errors; results always carry the per-id outcome.
func (d *Downloader) Download(ctx context.Context, ids []string) ([]DownloadResult, error) {
	if d.Dir == "" {
		return nil, fmt.Errorf("geo: downloader has no directory")
	}
	if err := os.MkdirAll(d.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("geo: create dir: %w", err)
	}
	results := make([]DownloadResult, 0, len(ids))
	var errs []error
	for _, id := range ids {
		res := d.download(ctx, id)
		if res.Err != nil {
			errs = append(errs, res.Err)
		}
		results = append(results, res)
	}
	return results, errors.Join(errs...)
}

func (d *Downloader) download(ctx context.Context, id string) DownloadResult {
	res := DownloadResult{ID: id, Path: d.path(id)}
	if !validID(id) {
		res.Err = fmt.Errorf("geo: invalid rule-set id %q", id)
		d.progress(Progress{ID: id, Done: true, Err: res.Err.Error()})
		return res
	}
	url, err := d.resolve(id)
	if err != nil {
		res.Err = err
		d.progress(Progress{ID: id, Done: true, Err: err.Error()})
		return res
	}
	if err := d.fetch(ctx, url, id, &res); err != nil {
		res.Err = fmt.Errorf("geo: download %s: %w", id, err)
		d.progress(Progress{ID: id, Done: true, Err: res.Err.Error()})
		return res
	}
	return res
}

func (d *Downloader) fetch(ctx context.Context, url, id string, res *DownloadResult) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := d.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", resp.Status)
	}
	limit := d.maxBytes()
	if resp.ContentLength > limit {
		return fmt.Errorf("content length %d exceeds limit %d", resp.ContentLength, limit)
	}
	tmp, err := os.CreateTemp(d.Dir, "."+id+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpName)
	}
	var written int64
	var magic [3]byte
	buf := make([]byte, 32<<10)
	lastReport := int64(0)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if written+int64(n) > limit {
				cleanup()
				return fmt.Errorf("body exceeds limit %d", limit)
			}
			if written < 3 {
				cnt := n
				if int64(cnt) > 3-written {
					cnt = int(3 - written)
				}
				copy(magic[written:], buf[:cnt])
			}
			if _, werr := tmp.Write(buf[:n]); werr != nil {
				cleanup()
				return werr
			}
			written += int64(n)
			if written-lastReport >= progressStep || lastReport == 0 {
				lastReport = written
				d.progress(Progress{ID: id, Downloaded: written, Total: resp.ContentLength})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			cleanup()
			return rerr
		}
	}
	if written < 3 || string(magic[:]) != srsMagic {
		cleanup()
		return fmt.Errorf("bad rule-set magic %q", magic[:])
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, res.Path); err != nil {
		os.Remove(tmpName)
		return err
	}
	res.Size = written
	res.Updated = true
	d.progress(Progress{ID: id, Downloaded: written, Total: written, Done: true})
	return nil
}

// List returns the installed rule-sets, newest names first.
func (d *Downloader) List() ([]Installed, error) {
	entries, err := os.ReadDir(d.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("geo: list %s: %w", d.Dir, err)
	}
	var out []Installed
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".srs") || strings.HasPrefix(name, ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Installed{
			ID:      strings.TrimSuffix(name, ".srs"),
			Path:    filepath.Join(d.Dir, name),
			Size:    info.Size(),
			ModTime: info.ModTime(),
			Stale:   time.Since(info.ModTime()) > staleAfter,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// Delete removes an installed rule-set. A missing file is not an error.
func (d *Downloader) Delete(id string) error {
	if !validID(id) {
		return fmt.Errorf("geo: invalid rule-set id %q", id)
	}
	err := os.Remove(d.path(id))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("geo: delete %s: %w", id, err)
	}
	return nil
}

// Exists reports whether a non-empty rule-set file is installed.
func (d *Downloader) Exists(id string) (bool, error) {
	if !validID(id) {
		return false, fmt.Errorf("geo: invalid rule-set id %q", id)
	}
	info, err := os.Stat(d.path(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return info.Mode().IsRegular() && info.Size() > 0, nil
}

// Verify checks that every id is installed and non-empty.
func (d *Downloader) Verify(ids []string) error {
	var missing []string
	for _, id := range ids {
		ok, err := d.Exists(id)
		if err != nil || !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("geo: missing rule-sets: %s", strings.Join(missing, ", "))
	}
	return nil
}
