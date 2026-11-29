package plugin

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/netfetch"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// The installer: it moves a plugin PACKAGE from a spec (a local directory, an
// https tarball, or a market listing) into PluginDir(env), records it in the
// store, and — on uninstall — removes it again.
//
// Two invariants shape every path here:
//
//  1. An artifact is only installed if its sha512 matches the value pinned by
//     the source (a local dir is trusted by being on the machine; a market or
//     https artifact carries the hash in its listing). integrity != trust: the
//     hash guards the transfer, the source's review guards the bytes.
//  2. Uninstall only ever deletes PluginDir(env)/<id> — plugin CODE, never a
//     scanned or user cache path. It is not a clean operation and never touches
//     a domain.Agent target. This keeps the "deletions go through policy→clean"
//     invariant honest rather than carving a silent exception.

// Errors the CLI maps to distinct messages.
var (
	ErrIntegrity = errors.New("downloaded artifact does not match its pinned sha512")
	// ErrNotInPluginDir re-exported for callers (see store.go).
)

// InstallSource prefixes recognized by spec.
const (
	SpecPrefixLocal  = "local:"
	SpecPrefixMarket = "market:"
)

// Installer moves packages in and out of PluginDir(env) and maintains the store.
type Installer struct {
	Env   paths.Env
	Store *Store
	HTTP  *netfetch.Client
	// Now is injectable for tests (installedAt timestamps).
	Now func() time.Time
}

func (in *Installer) now() time.Time {
	if in.Now != nil {
		return in.Now()
	}
	return time.Now()
}

// ensurePluginDir creates PluginDir(env) if missing. Every install path needs it
// (temp extraction dirs and the final <id>/ live under it).
func (in *Installer) ensurePluginDir() error {
	if err := os.MkdirAll(PluginDir(in.Env), 0o755); err != nil {
		return fmt.Errorf("create plugin dir: %w", err)
	}
	return nil
}

// Install adds a plugin from spec and records it. spec forms:
//
//	local:<abs-or-rel-path>      install an existing package directory (no network)
//	market:<id> (or bare id)     resolve a market listing and fetch its pinned artifact
//	https://…/x.tar.gz           fetch a tarball whose sha512 must be pinned by --sha512
func (in *Installer) Install(ctx context.Context, spec, sha512Hex string) (Entry, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return Entry{}, fmt.Errorf("no plugin given")
	}
	switch {
	case strings.HasPrefix(spec, SpecPrefixLocal):
		return in.installLocal(strings.TrimPrefix(spec, SpecPrefixLocal))
	case strings.HasPrefix(spec, SpecPrefixMarket):
		return in.installMarket(ctx, strings.TrimPrefix(spec, SpecPrefixMarket))
	case strings.HasPrefix(spec, "https://"), strings.HasPrefix(spec, "http://"):
		// http:// is accepted only so the local test harness (httptest) and a
		// dev market work; it is still a networked fetch and still REQUIRES a
		// pinned sha512. Plain http to an untrusted host is no less verifiable
		// than https here, because the sha512 is what establishes integrity.
		if sha512Hex == "" {
			return Entry{}, fmt.Errorf("installing %q requires a pinned sha512 (pass --sha512)", spec)
		}
		return in.installTarball(ctx, spec, sha512Hex, spec)
	default:
		// A bare word is treated as a market id.
		if !idRe.MatchString(spec) {
			return Entry{}, fmt.Errorf("%q is not a plugin spec (want local:<path>, market:<id>, or an http(s):// tarball)", spec)
		}
		return in.installMarket(ctx, spec)
	}
}

// installLocal installs (or reinstalls) a package from a directory on disk. No
// network. This is the path the FAKE_ROOT e2e and the in-repo demos use.
func (in *Installer) installLocal(src string) (Entry, error) {
	if err := in.ensurePluginDir(); err != nil {
		return Entry{}, err
	}
	abs, err := filepath.Abs(src)
	if err != nil {
		return Entry{}, fmt.Errorf("resolve %q: %w", src, err)
	}
	fi, err := os.Lstat(abs)
	if err != nil {
		return Entry{}, fmt.Errorf("stat %q: %w", src, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return Entry{}, fmt.Errorf("%q is not a directory", src)
	}
	pkg, err := LoadPackage(abs)
	if err != nil {
		return Entry{}, err
	}
	// Re-root a copy into PluginDir so installed plugins all live in one place
	// (and so a local dev plugin is not referenced in place, which a user could
	// later edit or delete out from under a scan).
	dst := filepath.Join(PluginDir(in.Env), pkg.Manifest.ID)
	if err := in.replaceDir(dst, abs); err != nil {
		return Entry{}, err
	}
	sha, err := hashTree(dst)
	if err != nil {
		return Entry{}, err
	}
	return in.record(pkg, "local:"+abs, dst, sha)
}

// installMarket resolves a market listing and fetches its pinned artifact.
func (in *Installer) installMarket(ctx context.Context, id string) (Entry, error) {
	idx := LoadBuiltinMarket()
	listing, ok := idx.Get(id)
	if !ok {
		return Entry{}, fmt.Errorf("no market plugin %q", id)
	}
	dl, ok := listing.DownloadFor(envOS(in.Env), envArch(in.Env))
	if !ok {
		return Entry{}, fmt.Errorf("market plugin %q has no download for this platform", id)
	}
	if dl.Sha512 == "" {
		return Entry{}, fmt.Errorf("market plugin %q has no pinned sha512; refusing to install", id)
	}
	return in.installTarball(ctx, dl.URL, dl.Sha512, "market:"+id)
}

// installTarball fetches a .tar.gz, verifies its sha512 against wantHex, and
// unpacks it into PluginDir/<id>.
func (in *Installer) installTarball(ctx context.Context, url, wantHex, spec string) (Entry, error) {
	if in.HTTP == nil {
		in.HTTP = netfetch.New()
	}
	if err := in.ensurePluginDir(); err != nil {
		return Entry{}, err
	}
	b, err := in.HTTP.Get(ctx, url)
	if err != nil {
		return Entry{}, err
	}
	if !verifySha512(b, wantHex) {
		return Entry{}, fmt.Errorf("%w (%s)", ErrIntegrity, url)
	}
	// Peek at the package id by unpacking into a temp dir first.
	tmp, err := os.MkdirTemp(PluginDir(in.Env), ".fetch-")
	if err != nil {
		return Entry{}, fmt.Errorf("temp dir: %w", err)
	}
	os.RemoveAll(tmp) // we want the path name, extraction creates it
	if err := untarInto(tmp, b); err != nil {
		os.RemoveAll(tmp)
		return Entry{}, err
	}
	root, err := packageRoot(tmp)
	if err != nil {
		os.RemoveAll(tmp)
		return Entry{}, err
	}
	pkg, err := LoadPackage(root)
	if err != nil {
		os.RemoveAll(tmp)
		return Entry{}, err
	}
	dst := filepath.Join(PluginDir(in.Env), pkg.Manifest.ID)
	// Rename the validated temp tree into place, replacing any prior install.
	if err := os.RemoveAll(dst); err != nil {
		os.RemoveAll(tmp)
		return Entry{}, err
	}
	if err := os.Rename(root, dst); err != nil {
		os.RemoveAll(tmp)
		return Entry{}, err
	}
	os.RemoveAll(tmp)
	sum := sumSha512(b)
	return in.record(pkg, spec, dst, hex.EncodeToString(sum[:]))
}

// record validates the installed tree once more and writes the store entry.
func (in *Installer) record(pkg *Package, spec, dir, sha string) (Entry, error) {
	// Re-validate the copy that will actually run, not just the source bytes.
	if _, err := LoadPackage(dir); err != nil {
		os.RemoveAll(dir)
		return Entry{}, fmt.Errorf("installed package failed validation: %w", err)
	}
	e := Entry{
		ID:           pkg.Manifest.ID,
		Name:         pkg.Manifest.Name,
		Version:      pkg.Manifest.Version,
		Kind:         pkg.Manifest.Kind,
		Spec:         spec,
		Enabled:      true,
		InstallPath:  dir,
		Sha512:       sha,
		Capabilities: pkg.Manifest.Capabilities,
		InstalledAt:  in.now(),
	}
	if pkg.Manifest.Kind == KindNative {
		rel, _, err := pkg.NativeEntry(envOS(in.Env), envArch(in.Env))
		if err != nil {
			os.RemoveAll(dir)
			return Entry{}, err
		}
		e.Entry = rel
		if err := os.Chmod(filepath.Join(dir, rel), 0o755); err != nil && !os.IsNotExist(err) {
			// chmod is best-effort on hosts that ignore it (Windows).
			_ = err
		}
	}
	if err := in.Store.Add(e); err != nil {
		return Entry{}, err
	}
	return e, nil
}

// Uninstall removes a plugin's package directory and its store entry. It deletes
// ONLY PluginDir(env)/<id>: if the store's recorded path has drifted outside the
// plugin directory (a corrupted or hand-edited record), it refuses rather than
// delete, so the uninstaller can never be aimed at real user data.
func (in *Installer) Uninstall(id string) error {
	e, ok := in.Store.Get(id)
	if !ok {
		return fmt.Errorf("no installed plugin %q", id)
	}
	base := filepath.Clean(PluginDir(in.Env))
	target := filepath.Clean(e.InstallPath)
	if target != filepath.Join(base, id) {
		return fmt.Errorf("refusing to uninstall %q: install path %q is not under %s", id, e.InstallPath, base)
	}
	if _, _, err := in.Store.Remove(id); err != nil {
		return err
	}
	if err := os.RemoveAll(target); err != nil {
		return fmt.Errorf("remove %s: %w", target, err)
	}
	return nil
}

// UpdateInfo describes one plugin with a newer market version available.
type UpdateInfo struct {
	ID        string `json:"id"`
	Current   string `json:"current"`
	Available string `json:"available"`
}

// PendingUpdates compares installed plugins' versions against the market. It
// fetches the market over the network (this is the explicit `update --check`
// path), falling back to the built-in/cached copy. A plugin with no market
// listing is not reported — it was likely installed from a local dir or an
// https URL and updates out-of-band.
func (in *Installer) PendingUpdates(ctx context.Context, id string) ([]UpdateInfo, error) {
	if in.HTTP == nil {
		in.HTTP = netfetch.New()
	}
	idx, _ := FetchMarket(ctx, in.Env, in.HTTP)
	var out []UpdateInfo
	for _, e := range in.Store.List() {
		if id != "" && e.ID != id {
			continue
		}
		l, ok := idx.Get(e.ID)
		if !ok {
			continue
		}
		if versionLess(e.Version, l.Version) {
			out = append(out, UpdateInfo{ID: e.ID, Current: e.Version, Available: l.Version})
		}
	}
	return out, nil
}

// UpdateAll updates one plugin (id != "") or every installed plugin that has a
// pending market update (id == ""). It returns the ids that were updated. Only
// plugins whose market listing carries a pinned sha512 are updatable here.
func (in *Installer) UpdateAll(ctx context.Context, id string) ([]string, error) {
	pending, err := in.PendingUpdates(ctx, id)
	if err != nil {
		return nil, err
	}
	var updated []string
	for _, u := range pending {
		if _, err := in.installMarket(ctx, u.ID); err != nil {
			return updated, fmt.Errorf("update %s: %w", u.ID, err)
		}
		updated = append(updated, u.ID)
	}
	return updated, nil
}

// versionLess compares two dotted version strings numerically segment by
// segment ("0.2.10" > "0.2.9"). It is deliberately simple — no prerelease or
// metadata handling — because a plugin version is a short dotted number.
func versionLess(a, b string) bool {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var an, bn int
		if i < len(as) {
			fmt.Sscanf(as[i], "%d", &an)
		}
		if i < len(bs) {
			fmt.Sscanf(bs[i], "%d", &bn)
		}
		if an != bn {
			return an < bn
		}
	}
	return false
}

// replaceDir copies src to dst, replacing any prior dst. It goes through a temp
// dir + rename so a failed copy never leaves a half-installed plugin.
func (in *Installer) replaceDir(dst, src string) error {
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(PluginDir(in.Env), ".install-")
	if err != nil {
		return err
	}
	tmpDst := filepath.Join(tmp, filepath.Base(dst))
	if err := copyTree(tmpDst, src); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	if err := os.Rename(tmpDst, dst); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	os.RemoveAll(tmp)
	return nil
}

// --- helpers ---

func envOS(env paths.Env) string { return env.OS }
func envArch(_ paths.Env) string { return archValue() }

// archValue returns the build-time GOARCH. Kept behind a function so tests can
// reason about a single indirection point.
func archValue() string { return runtime.GOARCH }

// packageRoot returns the single top-level directory inside an unpacked
// tarball's temp dir, so we can rename it into place. A tarball that unpacks to
// more than one root dir is refused.
func packageRoot(tmp string) (string, error) {
	entries, err := os.ReadDir(tmp)
	if err != nil {
		return "", err
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, filepath.Join(tmp, e.Name()))
		}
	}
	if len(dirs) != 1 {
		return "", fmt.Errorf("package tarball must contain a single top-level directory (found %d)", len(dirs))
	}
	return dirs[0], nil
}

// verifySha512 reports whether b's sha512 matches wantHex (hex, case-insensitive),
// in constant time.
func verifySha512(b []byte, wantHex string) bool {
	sum := sumSha512(b)
	got := hex.EncodeToString(sum[:])
	want := strings.ToLower(strings.TrimSpace(wantHex))
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func sumSha512(b []byte) [sha512.Size]byte { return sha512.Sum512(b) }

// hashTree returns a hex sha512 over the file names and contents of a directory
// tree, walked in sorted order, for a stable identity of an installed package.
func hashTree(dir string) (string, error) {
	h := sha512.New()
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		io.WriteString(h, rel)
		io.WriteString(h, "\x00")
		if d.IsDir() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%d\x00", fi.Size())
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(h, f)
		return err
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// untarInto unpacks a .tar.gz into dir with hardening: refuse absolute member
// names, any ".." element, symlinks/hardlinks/devices, and any member whose
// resolved path escapes dir. Per-file and total size are capped.
func untarInto(dir string, b []byte) error {
	gz, err := gzip.NewReader(strings.NewReader(string(b)))
	if err != nil {
		return fmt.Errorf("open tarball: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	const maxFile int64 = 64 << 20
	var total int64
	const maxTotal int64 = 256 << 20
	cleanDir := filepath.Clean(dir)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tarball: %w", err)
		}
		name := hdr.Name
		if filepath.IsAbs(name) || strings.HasPrefix(filepath.ToSlash(name), "/") {
			return fmt.Errorf("tarball member %q has an absolute path", name)
		}
		if strings.Contains(filepath.ToSlash(name), "..") {
			return fmt.Errorf("tarball member %q escapes the package", name)
		}
		switch hdr.Typeflag {
		case tar.TypeReg, tar.TypeDir:
		default:
			// Symlinks (TypeSymlink), hardlinks (TypeLink), devices, etc. are
			// refused: they can redirect reads/writes outside the package.
			return fmt.Errorf("tarball member %q is not a regular file or directory (type %d)", name, hdr.Typeflag)
		}
		target := filepath.Clean(filepath.Join(cleanDir, name))
		if target != cleanDir && !strings.HasPrefix(target, cleanDir+string(filepath.Separator)) {
			return fmt.Errorf("tarball member %q escapes the package", name)
		}
		total += hdr.Size
		if total > maxTotal {
			return fmt.Errorf("tarball exceeds %d bytes", maxTotal)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if hdr.Size > maxFile {
				return fmt.Errorf("tarball member %q exceeds %d bytes", name, maxFile)
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			n, err := io.Copy(f, tr)
			cerr := f.Close()
			if err == nil {
				err = cerr
			}
			if err != nil {
				return fmt.Errorf("write %q: %w", name, err)
			}
			if n != hdr.Size {
				return fmt.Errorf("tarball member %q: short write", name)
			}
		}
	}
	return nil
}

// copyTree recursively copies src to dst without following symlinks (refusing
// them, matching LoadPackage).
func copyTree(dst, src string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink %q in a package is not allowed", p)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("irregular file %q in a package is not allowed", p)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		cerr := out.Close()
		if err == nil {
			err = cerr
		}
		return err
	})
}
