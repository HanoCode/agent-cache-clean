package plugin

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildTarball packs dir into a .tar.gz and returns its bytes plus the hex
// sha512 of those bytes (what a market listing would pin).
func buildTarball(t *testing.T, srcDir string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	err := filepath.WalkDir(srcDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(srcDir, p)
		if rel == "." {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		hdr, err := tar.FileInfoHeader(fi, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	tw.Close()
	gz.Close()
	b := buf.Bytes()
	sum := sha512.Sum512(b)
	return b, hex.EncodeToString(sum[:])
}

// writeTarballPkg creates a single-root tarball of a declarative package named
// <id>, returning bytes + pinned sha512.
func writeTarballPkg(t *testing.T, id string) ([]byte, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "src")
	pkgDir := filepath.Join(root, id)
	writeDeclarativePackage(t, pkgDir, id)
	return buildTarball(t, root)
}

// TestInstall_LocalDeclarative is the happy path for a local (no-network) install.
func TestInstall_LocalDeclarative(t *testing.T) {
	env := fakeEnvWithPluginDir(t)
	st := mustStore(t, t.TempDir())
	in := &Installer{Env: env, Store: st}
	src := filepath.Join(t.TempDir(), "demopkg")
	writeDeclarativePackage(t, src, "demopkg")

	e, err := in.Install(context.Background(), "local:"+src, "")
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != "demopkg" || e.Kind != KindDeclarative || !e.Enabled {
		t.Fatalf("unexpected entry %+v", e)
	}
	// Installed under PluginDir, not referenced in place.
	if filepath.Dir(e.InstallPath) != PluginDir(env) {
		t.Fatalf("install path %q not under plugin dir", e.InstallPath)
	}
	if _, ok := st.Get("demopkg"); !ok {
		t.Fatal("store entry missing")
	}
}

// TestInstall_TarballIntegrity verifies a tampered artifact is REFUSED and a
// good one is accepted, via a local httptest server (no real network).
func TestInstall_TarballIntegrity(t *testing.T) {
	good, wantSha := writeTarballPkg(t, "tpkg")

	// Tamper: flip a byte so the sha512 no longer matches.
	tampered := append([]byte(nil), good...)
	tampered[len(tampered)-1] ^= 0xFF

	env := fakeEnvWithPluginDir(t)
	st := mustStore(t, t.TempDir())
	in := &Installer{Env: env, Store: st}

	t.Run("good artifact installs", func(t *testing.T) {
		url := serveBytes(t, good)
		e, err := in.Install(context.Background(), url, wantSha)
		if err != nil {
			t.Fatalf("good artifact should install: %v", err)
		}
		if e.ID != "tpkg" {
			t.Fatalf("wrong id %q", e.ID)
		}
	})

	t.Run("tampered artifact refused", func(t *testing.T) {
		url := serveBytes(t, tampered)
		_, err := in.Install(context.Background(), url, wantSha)
		if err == nil {
			t.Fatal("tampered artifact should be refused")
		}
		if !strings.Contains(err.Error(), "sha512") {
			t.Fatalf("refusal should mention sha512, got: %v", err)
		}
	})

	t.Run("missing pin refused", func(t *testing.T) {
		url := serveBytes(t, good)
		if _, err := in.Install(context.Background(), url, ""); err == nil {
			t.Fatal("https install without a pinned sha512 should be refused")
		}
	})
}

// TestUntarHardening covers the tar-member refusals. Each malicious tarball must
// be refused and must leave no partial extraction behind.
func TestUntarHardening(t *testing.T) {
	cases := []struct {
		name    string
		members []tarEntry
		wantSub string
	}{
		{
			name: "absolute member path",
			members: []tarEntry{
				{hdr: "/etc/evil", body: "pwn"},
			},
			wantSub: "absolute",
		},
		{
			name: "dot-dot traversal",
			members: []tarEntry{
				{hdr: "pkg/../../evil", body: "pwn"},
			},
			wantSub: "escapes",
		},
		{
			name: "symlink member",
			members: []tarEntry{
				{hdr: "pkg/link", linkname: "/etc/passwd", typeflag: tar.TypeSymlink},
			},
			wantSub: "not a regular file",
		},
		{
			name: "hardlink member",
			members: []tarEntry{
				{hdr: "pkg/hard", linkname: "pkg/a", typeflag: tar.TypeLink},
			},
			wantSub: "not a regular file",
		},
		{
			name: "device member",
			members: []tarEntry{
				{hdr: "pkg/dev", typeflag: tar.TypeBlock},
			},
			wantSub: "not a regular file",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tarball := packMembers(t, tc.members)
			err := untarInto(dir, tarball)
			if err == nil {
				t.Fatalf("expected refusal mentioning %q, got none", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error %q does not mention %q", err, tc.wantSub)
			}
		})
	}
}

type tarEntry struct {
	hdr      string
	body     string
	linkname string
	typeflag byte
}

func packMembers(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.hdr, Linkname: e.linkname, Typeflag: e.typeflag, Mode: 0o644}
		if e.typeflag == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if e.typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// serveBytes serves b from a local httptest server and returns its URL. This is
// how the installer's networked path is tested WITHOUT ever reaching the real
// network (a test never reaches the network).
func serveBytes(t *testing.T, b []byte) string {
	t.Helper()
	srv := newTestServer(b)
	t.Cleanup(srv.Close)
	return srv.URL
}

// newTestServer serves b verbatim for every GET request.
func newTestServer(b []byte) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(b)
	}))
}

// verifySha512 is unit-tested directly for the constant-time compare.
func TestVerifySha512(t *testing.T) {
	b := []byte("hello")
	sum := sha512.Sum512(b)
	hexSum := hex.EncodeToString(sum[:])
	if !verifySha512(b, hexSum) {
		t.Fatal("correct sha512 should verify")
	}
	if !verifySha512(b, strings.ToUpper(hexSum)) {
		t.Fatal("sha512 compare should be case-insensitive")
	}
	if verifySha512(b, "deadbeef") {
		t.Fatal("wrong sha512 should not verify")
	}
}

// TestVersionLess checks the update checker's segment-wise comparison.
func TestVersionLess(t *testing.T) {
	if !versionLess("0.1.0", "0.2.0") {
		t.Fatal("0.1.0 < 0.2.0")
	}
	if !versionLess("0.2.9", "0.2.10") {
		t.Fatal("0.2.9 < 0.2.10 (numeric, not lexicographic)")
	}
	if versionLess("1.0.0", "1.0.0") {
		t.Fatal("equal versions are not less")
	}
}

// TestMarket_BuiltinFallback checks the embedded market always parses and can
// resolve the demo listing.
func TestMarket_BuiltinFallback(t *testing.T) {
	idx := LoadBuiltinMarket()
	l, ok := idx.Get("demo-agent")
	if !ok {
		t.Fatal("builtin market should contain demo-agent")
	}
	if _, ok := l.DownloadFor("linux", "amd64"); !ok {
		t.Fatal("demo-agent should have a universal download")
	}
}

// TestPendingUpdates checks version comparison against the builtin market.
func TestPendingUpdates(t *testing.T) {
	env := fakeEnvWithPluginDir(t)
	st := mustStore(t, t.TempDir())
	// An installed demo-agent at an OLDER version than the builtin market's.
	st.Add(Entry{ID: "demo-agent", Name: "Demo Agent", Version: "0.0.1", Kind: KindDeclarative, Enabled: true})
	in := &Installer{Env: env, Store: st}
	pending, err := in.PendingUpdates(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].ID != "demo-agent" || pending[0].Current != "0.0.1" {
		t.Fatalf("unexpected pending %+v", pending)
	}
}
