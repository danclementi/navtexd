package server

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"navtex/internal/config"
	"navtex/internal/update"
)

// fakeRelease serves a signed release v99.0 with a package for this system, like GitHub.
func fakeRelease(t *testing.T, priv ed25519.PrivateKey) {
	t.Helper()
	sys := update.This()
	pkg, ok := update.PackageName("99.0", sys)
	if !ok {
		t.Skip("no package is made for this system")
	}
	prog := []byte("navtexd v99.0")
	var b bytes.Buffer
	if strings.HasSuffix(pkg, ".zip") {
		w := zip.NewWriter(&b)
		f, _ := w.Create(update.ProgramName(sys))
		f.Write(prog)
		w.Close()
	} else {
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		tw.WriteHeader(&tar.Header{Name: update.ProgramName(sys), Mode: 0o755, Size: int64(len(prog)), Typeflag: tar.TypeReg})
		tw.Write(prog)
		tw.Close()
		gz.Close()
	}
	h := sha256.Sum256(b.Bytes())
	sums := []byte(fmt.Sprintf("%s  %s\n", hex.EncodeToString(h[:]), pkg))
	files := map[string][]byte{pkg: b.Bytes(), update.SumsName("99.0"): sums, update.SumsName("99.0") + ".sig": []byte(update.Sign(priv, sums))}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/releases/latest") {
			var as []map[string]string
			for n := range files {
				as = append(as, map[string]string{"name": n, "browser_download_url": srv.URL + "/dl/" + n})
			}
			json.NewEncoder(w).Encode(map[string]any{"tag_name": "v99.0", "html_url": "https://example.org/v99", "body": "notes", "assets": as})
			return
		}
		if f, ok := files[strings.TrimPrefix(r.URL.Path, "/dl/")]; ok {
			w.Write(f)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	old := update.APIBase
	update.APIBase = srv.URL
	t.Cleanup(func() { update.APIBase = old })
}

func TestUpdateCheckInstallAndRollback(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	fakeRelease(t, priv)
	s, _, _, dir := setup(t, config.Default())
	exe := filepath.Join(t.TempDir(), update.ProgramName(update.This()))
	os.WriteFile(exe, []byte("navtexd v"+Version), 0o755)
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"old":1}`), 0o644)
	var restarts atomic.Int32
	s.UpdateKey, s.Executable, s.Restart = base64.StdEncoding.EncodeToString(pub), exe, func() { restarts.Add(1) }
	s.initUpdater()
	ts := httptest.NewServer(s.handler(false))
	defer ts.Close()

	if code, b := do(t, ts, "POST", "/api/update/install", nil, nil); code != 409 {
		t.Fatalf("install before a check: %d %v", code, b)
	}
	code, b := do(t, ts, "POST", "/api/update/check", nil, nil)
	if code != 200 || b["latest"] != "99.0" || b["newer"] != true || b["can_install"] != true {
		t.Fatalf("check: %d %v", code, b)
	}
	if code, b := do(t, ts, "POST", "/api/update/install", nil, nil); code != 202 {
		t.Fatalf("install: %d %v", code, b)
	}
	for i := 0; i < 100 && restarts.Load() == 0; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if restarts.Load() != 1 {
		t.Fatalf("no restart; state %+v", s.updateState())
	}
	if got, _ := os.ReadFile(exe); string(got) != "navtexd v99.0" {
		t.Fatalf("program after install: %q", got)
	}
	st := s.updateState()
	if st.Installed != "99.0" || st.Previous != Version {
		t.Fatalf("state after install: %+v", st)
	}
	if bk, _ := filepath.Glob(filepath.Join(dir, "backups", "before-upgrade-from-v"+Version+"-*", "settings.json")); len(bk) != 1 {
		t.Errorf("settings not saved: %v", bk)
	}
	if db, _ := filepath.Glob(filepath.Join(dir, "backups", "messages-before-upgrade-from-v"+Version+"-*.db")); len(db) != 1 {
		t.Errorf("message log not saved: %v", db)
	}
	if code, _ := do(t, ts, "POST", "/api/update/install", nil, nil); code != 409 {
		t.Errorf("a second install while waiting for the restart: %d", code)
	}

	// going back (as the new version would do it): the old program and settings return
	s.upd.mu.Lock()
	s.upd.installed = ""
	s.upd.mu.Unlock()
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"new":1}`), 0o644)
	if code, b := do(t, ts, "POST", "/api/update/rollback", nil, nil); code != 200 {
		t.Fatalf("rollback: %d %v", code, b)
	}
	if got, _ := os.ReadFile(exe); string(got) != "navtexd v"+Version {
		t.Errorf("program after rollback: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "settings.json")); string(got) != `{"old":1}` {
		t.Errorf("settings after rollback: %s", got)
	}
}

func TestUpdateNeedsAdminAndKey(t *testing.T) {
	tunnel, s := remoteSetup(t, false)
	if code, _ := do(t, tunnel, "GET", "/api/update", nil, nil); code != 403 {
		t.Errorf("a viewer read the update state: %d", code)
	}
	if code, _ := do(t, tunnel, "POST", "/api/update/install", nil, nil); code != 403 {
		t.Errorf("a viewer started an install: %d", code)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	fakeRelease(t, priv)
	s.UpdateKey = "" // a build without the key
	s.initUpdater()
	ts := httptest.NewServer(s.handler(false))
	defer ts.Close()
	_, b := do(t, ts, "POST", "/api/update/check", nil, nil)
	if b["newer"] != true || b["can_install"] != false || !strings.Contains(fmt.Sprint(b["why_not"]), "release key") {
		t.Errorf("without a key: %v", b)
	}
}
