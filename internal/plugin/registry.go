package plugin

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Index is the marketplace's registry: a static JSON file listing every
// published plugin's latest release, served from a Git repository so that
// publishing is a reviewed pull request. See docs/plugins.md.
type Index struct {
	Version int       `json:"version"`
	Plugins []Listing `json:"plugins"`
}

// Listing is a plugin's entry in the index.
type Listing struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Version     string       `json:"version"`
	Description string       `json:"description,omitempty"`
	Author      string       `json:"author,omitempty"`
	Homepage    string       `json:"homepage,omitempty"`
	Icon        string       `json:"icon,omitempty"`
	Tags        []string     `json:"tags,omitempty"`
	Permissions []Permission `json:"permissions,omitempty"`
	// Download is the URL of the release's zip, holding the manifest at
	// its root, and SHA256 the hex digest of that zip.
	Download string `json:"download"`
	SHA256   string `json:"sha256"`
}

// MaxPackageSize bounds a plugin's zip, and what it unpacks to.
const MaxPackageSize = 64 << 20

// FetchIndex downloads and decodes the index at url.
func FetchIndex(ctx context.Context, client *http.Client, url string) (*Index, error) {
	b, err := get(ctx, client, url, 8<<20)
	if err != nil {
		return nil, err
	}
	var idx Index
	if err := json.Unmarshal(b, &idx); err != nil {
		return nil, fmt.Errorf("plugin: index: %w", err)
	}
	return &idx, nil
}

// InspectArchive validates a plugin zip archive's paths, size limits, and
// root manifest without installing it, returning the parsed manifest and the
// archive's hex SHA-256 digest for permission confirmation.
func InspectArchive(b []byte) (*Manifest, string, error) {
	if int64(len(b)) > MaxPackageSize {
		return nil, "", fmt.Errorf("plugin: archive exceeds %d bytes", MaxPackageSize)
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, "", fmt.Errorf("plugin: %w", err)
	}
	var total int64
	var manifestBytes []byte
	for _, f := range zr.File {
		name := path.Clean(f.Name)
		if strings.Contains(f.Name, `\`) || path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") || (name == "." && !f.FileInfo().IsDir()) {
			return nil, "", fmt.Errorf("plugin: unsafe path %q in the package", f.Name)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, "", fmt.Errorf("plugin: symbolic link %q in the package", f.Name)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if f.UncompressedSize64 > uint64(MaxPackageSize) {
			return nil, "", fmt.Errorf("plugin: the package unpacks to more than %d bytes", MaxPackageSize)
		}
		total += int64(f.UncompressedSize64)
		if total > MaxPackageSize {
			return nil, "", fmt.Errorf("plugin: the package unpacks to more than %d bytes", MaxPackageSize)
		}
		if name == ManifestFile {
			r, err := f.Open()
			if err != nil {
				return nil, "", err
			}
			manifestBytes, err = io.ReadAll(io.LimitReader(r, 1<<20+1))
			_ = r.Close()
			if err != nil {
				return nil, "", err
			}
			if len(manifestBytes) > 1<<20 {
				return nil, "", fmt.Errorf("plugin: %s is too large", ManifestFile)
			}
		}
	}
	if len(manifestBytes) == 0 {
		return nil, "", fmt.Errorf("plugin: the package has no %s at its root", ManifestFile)
	}
	man, err := ParseManifest(manifestBytes)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(b)
	return man, hex.EncodeToString(sum[:]), nil
}

// CompareVersions compares two semantic versions (with optional leading "v").
// It returns -1 if a < b, 0 if a == b, or 1 if a > b.
func CompareVersions(a, b string) (int, error) {
	pa, err := parseSemver(a)
	if err != nil {
		return 0, err
	}
	pb, err := parseSemver(b)
	if err != nil {
		return 0, err
	}
	for i := range 3 {
		if c := compareVersionNumber(pa.core[i], pb.core[i]); c != 0 {
			return c, nil
		}
	}
	if len(pa.pre) == 0 && len(pb.pre) == 0 {
		return 0, nil
	}
	if len(pa.pre) == 0 {
		return 1, nil
	}
	if len(pb.pre) == 0 {
		return -1, nil
	}
	n := min(len(pa.pre), len(pb.pre))
	for i := range n {
		if c := comparePreIdentifier(pa.pre[i], pb.pre[i]); c != 0 {
			return c, nil
		}
	}
	return cmp.Compare(len(pa.pre), len(pb.pre)), nil
}

// IsNewerVersion reports whether candidate is a valid semantic version strictly
// greater than current.
func IsNewerVersion(candidate, current string) bool {
	cmp, err := CompareVersions(candidate, current)
	return err == nil && cmp > 0
}

// AddedPermissions returns permissions present in next that are not in current,
// preserving order and removing duplicates.
func AddedPermissions(current, next []Permission) []Permission {
	have := make(map[Permission]bool, len(current))
	for _, p := range current {
		have[p] = true
	}
	seen := make(map[Permission]bool, len(next))
	var added []Permission
	for _, p := range next {
		if have[p] || seen[p] {
			continue
		}
		seen[p] = true
		added = append(added, p)
	}
	return added
}

type parsedSemver struct {
	core [3]string
	pre  []string
}

func parseSemver(raw string) (parsedSemver, error) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if !versionPattern.MatchString(s) {
		return parsedSemver{}, fmt.Errorf("plugin: invalid semantic version %q", raw)
	}
	s, _, _ = strings.Cut(s, "+")
	coreStr, preStr, hasPre := strings.Cut(s, "-")
	out := parsedSemver{core: [3]string(strings.Split(coreStr, "."))}
	if hasPre {
		out.pre = strings.Split(preStr, ".")
	}
	return out, nil
}

func comparePreIdentifier(a, b string) int {
	numericA := a != "" && strings.Trim(a, "0123456789") == ""
	numericB := b != "" && strings.Trim(b, "0123456789") == ""
	switch {
	case numericA && numericB:
		return compareVersionNumber(a, b)
	case numericA:
		return -1
	case numericB:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

func compareVersionNumber(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if c := cmp.Compare(len(a), len(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// FetchArchive downloads l's zip archive over HTTPS, verifies its SHA-256 digest
// and zip safety limits, and confirms the embedded manifest matches l.ID and l.Version.
func FetchArchive(ctx context.Context, client *http.Client, l Listing) ([]byte, *Manifest, error) {
	b, err := downloadPackage(ctx, client, l)
	if err != nil {
		return nil, nil, err
	}
	if !strings.EqualFold(hexSum(b), l.SHA256) {
		return nil, nil, fmt.Errorf("plugin: %s: the download's SHA-256 does not match the index", l.ID)
	}
	man, _, err := InspectArchive(b)
	if err != nil {
		return nil, nil, err
	}
	if man.ID != l.ID || man.Version != l.Version {
		return nil, nil, fmt.Errorf("plugin: the package is %s %s, the index says %s %s", man.ID, man.Version, l.ID, l.Version)
	}
	return b, man, nil
}

func hexSum(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Install downloads the listing's zip, checks its digest and manifest, and
// unpacks it into the plugins folder, replacing an older version.
func (m *Manager) Install(ctx context.Context, client *http.Client, l Listing) (*Installed, error) {
	_, staged, err := m.PrepareDownload(ctx, client, l)
	if err != nil {
		return nil, err
	}
	defer staged.Discard()
	return staged.Commit()
}

func downloadPackage(ctx context.Context, client *http.Client, l Listing) ([]byte, error) {
	if !idPattern.MatchString(l.ID) {
		return nil, fmt.Errorf("plugin: invalid id %q", l.ID)
	}
	return get(ctx, client, l.Download, MaxPackageSize)
}

// PrepareDownload verifies a remote package and returns its bytes alongside
// the staged installation so a later confirmation can reuse the same archive.
func (m *Manager) PrepareDownload(ctx context.Context, client *http.Client, l Listing) ([]byte, *StagedInstall, error) {
	b, err := downloadPackage(ctx, client, l)
	if err != nil {
		return nil, nil, err
	}
	staged, err := m.PrepareArchive(b, l)
	return b, staged, err
}

// InstallArchive verifies b's SHA-256 digest against l.SHA256, validates the
// archive entries and manifest against l.ID/l.Version, and installs it atomically.
func (m *Manager) InstallArchive(b []byte, l Listing) (*Installed, error) {
	staged, err := m.PrepareArchive(b, l)
	if err != nil {
		return nil, err
	}
	defer staged.Discard()
	return staged.Commit()
}

// StagedInstall holds a verified, unpacked package until its caller has
// checked the current installation and obtained any necessary permission.
type StagedInstall struct {
	Manifest *Manifest
	manager  *Manager
	id       string
	mu       sync.Mutex
	dir      string
}

// PrepareArchive verifies and unpacks a package without replacing the installed
// version. The caller must Discard the staging directory on all return paths.
func (m *Manager) PrepareArchive(b []byte, l Listing) (*StagedInstall, error) {
	if !idPattern.MatchString(l.ID) {
		return nil, fmt.Errorf("plugin: invalid id %q", l.ID)
	}
	if int64(len(b)) > MaxPackageSize {
		return nil, fmt.Errorf("plugin: %s: the package exceeds %d bytes", l.ID, MaxPackageSize)
	}
	sum := sha256.Sum256(b)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), l.SHA256) {
		return nil, fmt.Errorf("plugin: %s: the download's SHA-256 does not match the index", l.ID)
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, fmt.Errorf("plugin: %s: %w", l.ID, err)
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return nil, err
	}
	staging, err := os.MkdirTemp(m.dir, ".install-*")
	if err != nil {
		return nil, err
	}
	payload := filepath.Join(staging, "package")
	if err := os.Mkdir(payload, 0o755); err != nil {
		os.Remove(staging)
		return nil, err
	}
	man, err := unpackArchive(zr, payload, l)
	if err != nil {
		os.RemoveAll(staging)
		return nil, err
	}
	return &StagedInstall{Manifest: man, manager: m, id: l.ID, dir: staging}, nil
}

func unpackArchive(zr *zip.Reader, staging string, l Listing) (*Manifest, error) {
	var total int64
	remaining := int64(MaxPackageSize)
	for _, f := range zr.File {
		name := path.Clean(f.Name)
		if strings.Contains(f.Name, `\`) || path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") || (name == "." && !f.FileInfo().IsDir()) {
			return nil, fmt.Errorf("plugin: %s: unsafe path %q in the package", l.ID, f.Name)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("plugin: %s: symbolic link %q in the package", l.ID, f.Name)
		}
		dst := filepath.Join(staging, filepath.FromSlash(name))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return nil, err
			}
			continue
		}
		if f.UncompressedSize64 > uint64(MaxPackageSize) {
			return nil, fmt.Errorf("plugin: %s: the package unpacks to more than %d bytes", l.ID, MaxPackageSize)
		}
		if name == ManifestFile && f.UncompressedSize64 > 1<<20 {
			return nil, fmt.Errorf("plugin: %s is too large", ManifestFile)
		}
		total += int64(f.UncompressedSize64)
		if total > MaxPackageSize {
			return nil, fmt.Errorf("plugin: %s: the package unpacks to more than %d bytes", l.ID, MaxPackageSize)
		}
		if err := unpack(f, dst, &remaining); err != nil {
			return nil, fmt.Errorf("plugin: %s: %w", l.ID, err)
		}
	}
	mb, err := os.ReadFile(filepath.Join(staging, ManifestFile))
	if err != nil {
		return nil, fmt.Errorf("plugin: %s: the package has no %s at its root", l.ID, ManifestFile)
	}
	man, err := ParseManifest(mb)
	if err != nil {
		return nil, err
	}
	if man.ID != l.ID || man.Version != l.Version {
		return nil, fmt.Errorf("plugin: the package is %s %s, the index says %s %s", man.ID, man.Version, l.ID, l.Version)
	}
	return man, nil
}

// Discard releases the temporary files, including after a successful Commit.
func (s *StagedInstall) Discard() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir != "" {
		os.RemoveAll(s.dir)
		s.dir = ""
	}
}

// Commit publishes the already unpacked plugin and preserves its enabled state.
func (s *StagedInstall) Commit() (*Installed, error) {
	return s.commit(nil)
}

// CommitUpdate replaces the installation whose version and permissions the
// caller reviewed. Another process may have updated or removed it meanwhile.
func (s *StagedInstall) CommitUpdate(previous *Manifest) (*Installed, error) {
	if previous == nil {
		return nil, errors.New("plugin: an update requires the previous manifest")
	}
	return s.commit(previous)
}

func (s *StagedInstall) commit(previous *Manifest) (*Installed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return nil, errors.New("plugin: staged package is already closed")
	}
	dir := filepath.Join(s.manager.dir, s.id)
	old := filepath.Join(s.dir, "previous")
	moveErr := os.Rename(dir, old)
	if moveErr != nil && !errors.Is(moveErr, os.ErrNotExist) {
		return nil, moveErr
	}
	var err error
	if previous != nil {
		err = checkPreviousInstall(old, previous)
	}
	if err == nil {
		err = os.Rename(filepath.Join(s.dir, "package"), dir)
	}
	if err != nil {
		if moveErr == nil {
			if restoreErr := os.Rename(old, dir); restoreErr != nil {
				// Keep the backup available if another writer took the destination.
				s.dir = ""
				return nil, errors.Join(err, fmt.Errorf("plugin: previous installation kept at %s: %w", old, restoreErr))
			}
		}
		return nil, err
	}
	os.RemoveAll(s.dir)
	s.dir = ""
	enabled := true
	for _, d := range s.manager.readSettings().Disabled {
		enabled = enabled && d != s.id
	}
	return &Installed{Manifest: s.Manifest, Dir: dir, Enabled: enabled}, nil
}

func checkPreviousInstall(dir string, expected *Manifest) error {
	data, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return err
	}
	m, err := ParseManifest(data)
	if err != nil {
		return err
	}
	if m.ID != expected.ID || m.Version != expected.Version || m.Runtime != expected.Runtime || !slices.Equal(m.Permissions, expected.Permissions) {
		return fmt.Errorf("plugin: %s changed during the update", expected.ID)
	}
	return nil
}

func unpack(f *zip.File, dst string, remaining *int64) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	mode := os.FileMode(0o644)
	if f.Mode()&0o111 != 0 {
		mode = 0o755 // a process plugin's executable
	}
	w, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	written, err := io.Copy(w, io.LimitReader(r, *remaining+1))
	if written > *remaining {
		_ = w.Close()
		_ = os.Remove(dst)
		return fmt.Errorf("the package unpacks to more than %d bytes", MaxPackageSize)
	}
	if err != nil {
		_ = w.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := w.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	*remaining -= written
	return nil
}

func secureURL(u *url.URL) error {
	if u.Scheme != "https" || u.Hostname() == "" {
		return fmt.Errorf("plugin: %q is not an https URL", u.Redacted())
	}
	return nil
}

func get(ctx context.Context, client *http.Client, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if err := secureURL(req.URL); err != nil {
		return nil, err
	}
	// Keep the caller's transport, timeouts and redirect policy without
	// mutating a shared client. Every hop must retain authenticated TLS.
	if client == nil {
		client = http.DefaultClient
	}
	guarded := *client
	guarded.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := secureURL(req.URL); err != nil {
			return err
		}
		if client.CheckRedirect != nil {
			if err := client.CheckRedirect(req, via); err != nil {
				return err
			}
		} else if len(via) >= 10 {
			return errors.New("plugin: stopped after 10 redirects")
		}
		return secureURL(req.URL)
	}
	resp, err := guarded.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("plugin: GET %s: %s", address, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, errors.New("plugin: " + address + " is too large")
	}
	return b, nil
}
