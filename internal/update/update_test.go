package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func zipOf(name string, data []byte) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, _ := w.Create(name)
	f.Write(data)
	w.Close()
	return b.Bytes()
}

func tgzOf(name string, data []byte) []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	t := tar.NewWriter(gz)
	t.WriteHeader(&tar.Header{Name: "README.md", Mode: 0o644, Size: 2})
	t.Write([]byte("hi"))
	t.WriteHeader(&tar.Header{Name: "navtexd-v0.13/" + name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg})
	t.Write(data)
	t.Close()
	gz.Close()
	return b.Bytes()
}

// fakeGitHub serves a release v0.13 with packages for Windows and Linux amd64, a sums file and (if sign) its signature.
type fakeGitHub struct {
	files map[string][]byte
	srv   *httptest.Server
}

func newFake(t *testing.T, key ed25519.PrivateKey, sign bool, tamper string) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{files: map[string][]byte{
		"navtexd-v0.13-windows.zip":        zipOf("navtexd-v0.13/navtexd.exe", []byte("NEW WINDOWS PROGRAM")),
		"navtexd-v0.13-linux-amd64.tar.gz": tgzOf("navtexd", []byte("NEW LINUX PROGRAM")),
	}}
	var sums strings.Builder
	for _, n := range []string{"navtexd-v0.13-linux-amd64.tar.gz", "navtexd-v0.13-windows.zip"} {
		h := sha256.Sum256(f.files[n])
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(h[:]), n)
	}
	f.files["SHA256SUMS-v0.13.txt"] = []byte(sums.String())
	if sign {
		f.files["SHA256SUMS-v0.13.txt.sig"] = []byte(Sign(key, f.files["SHA256SUMS-v0.13.txt"]))
	}
	if tamper != "" {
		f.files[tamper] = append(f.files[tamper], 'x')
	}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/"+Repo+"/releases/latest" {
			var assets []map[string]string
			for n := range f.files {
				assets = append(assets, map[string]string{"name": n, "browser_download_url": f.srv.URL + "/dl/" + n})
			}
			json.NewEncoder(w).Encode(map[string]any{"tag_name": "v0.13", "html_url": "https://example.org/r", "body": "What's new", "assets": assets})
			return
		}
		if b, ok := f.files[strings.TrimPrefix(r.URL.Path, "/dl/")]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(f.srv.Close)
	old := APIBase
	APIBase = f.srv.URL
	t.Cleanup(func() { APIBase = old })
	return f
}

func keys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.13", "0.12", true}, {"0.12", "0.12", false}, {"0.12", "0.13", false}, {"v1.0", "0.99", true}, {"0.12.1", "0.12", true}, {"0.10", "0.9", true}} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

func TestPackageNames(t *testing.T) {
	for _, c := range []struct {
		s    System
		want string
	}{{System{"windows", "amd64", ""}, "navtexd-v0.13-windows.zip"}, {System{"linux", "amd64", ""}, "navtexd-v0.13-linux-amd64.tar.gz"},
		{System{"linux", "arm64", ""}, "navtexd-v0.13-linux-arm64.tar.gz"}, {System{"linux", "arm", "7"}, "navtexd-v0.13-linux-armv7.tar.gz"}} {
		if got, ok := PackageName("0.13", c.s); !ok || got != c.want {
			t.Errorf("%+v: %q", c.s, got)
		}
	}
	if _, ok := PackageName("0.13", System{"darwin", "arm64", ""}); ok {
		t.Error("a package for macOS")
	}
}

func TestFetchChecksSignatureAndChecksum(t *testing.T) {
	pub, priv := keys(t)
	ctx := context.Background()
	newFake(t, priv, true, "")
	rel, err := Latest(ctx, http.DefaultClient)
	if err != nil || rel.Version != "0.13" || rel.Notes != "What's new" {
		t.Fatalf("latest: %+v %v", rel, err)
	}
	for _, s := range []System{{"windows", "amd64", ""}, {"linux", "amd64", ""}} {
		prog, err := Fetch(ctx, http.DefaultClient, rel, pub, s)
		if err != nil || !strings.HasPrefix(string(prog), "NEW ") {
			t.Errorf("%s: %q %v", s.OS, prog, err)
		}
	}
	// signed with another key
	other, _ := keys(t)
	if _, err := Fetch(ctx, http.DefaultClient, rel, other, System{"windows", "amd64", ""}); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Errorf("another key: %v", err)
	}
	// a package changed after signing
	newFake(t, priv, true, "navtexd-v0.13-windows.zip")
	rel, _ = Latest(ctx, http.DefaultClient)
	if _, err := Fetch(ctx, http.DefaultClient, rel, pub, System{"windows", "amd64", ""}); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Errorf("a changed package: %v", err)
	}
	// the sums file changed after signing
	newFake(t, priv, true, "SHA256SUMS-v0.13.txt")
	rel, _ = Latest(ctx, http.DefaultClient)
	if _, err := Fetch(ctx, http.DefaultClient, rel, pub, System{"linux", "amd64", ""}); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Errorf("a changed sums file: %v", err)
	}
	// not signed at all
	newFake(t, priv, false, "")
	rel, _ = Latest(ctx, http.DefaultClient)
	if _, err := Fetch(ctx, http.DefaultClient, rel, pub, System{"linux", "amd64", ""}); err == nil || !strings.Contains(err.Error(), "not signed") {
		t.Errorf("unsigned: %v", err)
	}
}

func TestInstallAndRollback(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "navtexd.exe")
	os.WriteFile(exe, []byte("v0.12"), 0o755)
	if err := Writable(exe); err != nil {
		t.Fatal(err)
	}
	if err := Install(exe, []byte("v0.13"), "0.12"); err != nil {
		t.Fatal(err)
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return strings.TrimSpace(string(b)) }
	if read(exe) != "v0.13" || read(Previous(exe)) != "v0.12" || read(PreviousVersion(exe)) != "0.12" {
		t.Fatalf("after install: %q, kept %q (%q)", read(exe), read(Previous(exe)), read(PreviousVersion(exe)))
	}
	back, err := Rollback(exe, "0.13")
	if err != nil || back != "0.12" {
		t.Fatalf("rollback: %q %v", back, err)
	}
	if read(exe) != "v0.12" || read(Previous(exe)) != "v0.13" || read(PreviousVersion(exe)) != "0.13" {
		t.Fatalf("after rollback: %q, kept %q (%q)", read(exe), read(Previous(exe)), read(PreviousVersion(exe)))
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.new")); len(left) != 0 {
		t.Errorf("left over: %v", left)
	}
	os.Remove(Previous(exe))
	if _, err := Rollback(exe, "0.12"); err == nil {
		t.Error("rollback with nothing kept")
	}
}

func TestSettingsBackupAndRestore(t *testing.T) {
	dir, exe := t.TempDir(), filepath.Join(t.TempDir(), "navtexd")
	write := func(p, s string) { os.WriteFile(p, []byte(s), 0o644) }
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	write(filepath.Join(dir, "settings.json"), "old settings")
	write(filepath.Join(dir, "navtexd_stations.txt"), "old stations")
	write(filepath.Join(dir, "syslog.jsonl"), "log")
	write(exe, "program 0.12")
	name, err := BackupSettings(dir, "0.12")
	if err != nil || !strings.HasPrefix(name, "before-upgrade-from-v0.12-") {
		t.Fatal(name, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "backups", name, "syslog.jsonl")); err == nil {
		t.Error("the system log was copied")
	}
	if err := Install(exe, []byte("program 0.13"), "0.12"); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(dir, "settings.json"), "new settings with new options")
	back, err := RollbackAll(exe, dir, "0.13")
	if err != nil || back != "0.12" {
		t.Fatal(back, err)
	}
	if read(exe) != "program 0.12" || read(filepath.Join(dir, "settings.json")) != "old settings" || read(filepath.Join(dir, "navtexd_stations.txt")) != "old stations" {
		t.Errorf("after going back: %q %q", read(exe), read(filepath.Join(dir, "settings.json")))
	}
	if _, err := RestoreSettings(dir, "0.9"); err == nil {
		t.Error("restored settings that were never saved")
	}
}

// The kept program may still be running (Windows: the placeholder that waits for the program it started), so it cannot
// be deleted: Install moves it aside, and Leftovers removes it later. A non-empty folder stands in for the locked file.
func TestInstallWhileKeptProgramIsBusy(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "navtexd.exe")
	os.WriteFile(exe, []byte("v0.13"), 0o755)
	os.MkdirAll(filepath.Join(Previous(exe), "busy"), 0o755)
	if err := Install(exe, []byte("v0.14"), "0.13"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "v0.14" {
		t.Fatalf("program: %q", b)
	}
	if b, _ := os.ReadFile(Previous(exe)); string(b) != "v0.13" {
		t.Fatalf("kept: %q", b)
	}
	aside, _ := filepath.Glob(exe + ".old-*")
	if len(aside) != 1 {
		t.Fatalf("moved aside: %v", aside)
	}
	os.RemoveAll(filepath.Join(aside[0], "busy")) // (no longer running)
	os.WriteFile(exe+".new", []byte("half"), 0o644)
	Leftovers(exe)
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 3 { // navtexd.exe, .old, .old.version
		t.Errorf("left: %v", left)
	}
}
