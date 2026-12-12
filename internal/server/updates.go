package server

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"navtex/internal/update"
)

// The update notice and the one-click upgrade (SERVER_DESIGN §61). Once a day (update.check) the server asks GitHub for
// the latest release and tells administrators when it is newer. Installing downloads this system's package, checks it
// against the release's signed SHA256SUMS file, saves the settings and the message log, puts the new program in place of
// this one (keeping this one) and restarts through Restart.

// updater is the state of the update check.
type updater struct {
	mu        sync.Mutex
	latest    *update.Release
	checked   time.Time
	err       string
	busy      string // what is being done ("" = nothing)
	installed string // a version put in place, waiting for the restart
	client    *http.Client
	pub       ed25519.PublicKey // nil = this build cannot check releases (no key built in)
	exe       string            // the program file
}

type updateMsg struct {
	Current    string `json:"current"`
	Latest     string `json:"latest,omitempty"`
	Newer      bool   `json:"newer"`
	URL        string `json:"url,omitempty"`
	Notes      string `json:"notes,omitempty"`
	Published  int64  `json:"published,omitempty"` // unix ms
	Checked    int64  `json:"checked,omitempty"`   // unix ms
	Error      string `json:"error,omitempty"`
	Busy       string `json:"busy,omitempty"`
	Installed  string `json:"installed,omitempty"`
	CanInstall bool   `json:"can_install"`
	WhyNot     string `json:"why_not,omitempty"`  // why a newer version cannot be installed from here
	Previous   string `json:"previous,omitempty"` // the version kept for going back
	Check      bool   `json:"check"`              // update.check
}

func (s *Server) initUpdater() {
	u := &s.upd
	u.client = &http.Client{Timeout: 2 * time.Minute}
	if s.UpdateKey != "" {
		if k, err := update.ParsePublicKey(s.UpdateKey); err == nil {
			u.pub = k
		}
	}
	if s.Executable != "" {
		u.exe = s.Executable
	} else if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		u.exe = exe
	}
}

func (s *Server) updateState() updateMsg {
	u := &s.upd
	u.mu.Lock()
	defer u.mu.Unlock()
	m := updateMsg{Current: Version, Error: u.err, Busy: u.busy, Installed: u.installed, Check: s.run.Config().Update.Check}
	if !u.checked.IsZero() {
		m.Checked = u.checked.UnixMilli()
	}
	if r := u.latest; r != nil {
		m.Latest, m.URL, m.Notes, m.Newer = r.Version, r.URL, r.Notes, update.Newer(r.Version, Version)
		if !r.Published.IsZero() {
			m.Published = r.Published.UnixMilli()
		}
		if m.Newer {
			m.WhyNot = s.whyNotInstall(r)
			m.CanInstall = m.WhyNot == ""
		}
	}
	if u.exe != "" {
		if b, err := os.ReadFile(update.PreviousVersion(u.exe)); err == nil {
			if _, err := os.Stat(update.Previous(u.exe)); err == nil {
				m.Previous = strings.TrimSpace(string(b))
			}
		}
	}
	return m
}

// whyNotInstall says why release r cannot be installed by this server ("" = it can). Called with u.mu held.
func (s *Server) whyNotInstall(r *update.Release) string {
	u := &s.upd
	if u.pub == nil {
		return "this copy of navtexd was built without the release key, so it cannot check a download; install the new version by hand"
	}
	if u.exe == "" || strings.Contains(u.exe, "go-build") {
		return "the program file is not known (started with go run?)"
	}
	pkg, ok := update.PackageName(r.Version, update.This())
	if !ok {
		return "no package is made for this system; build the new version from source"
	}
	if _, ok := r.Assets[pkg]; !ok {
		return "the release has no " + pkg
	}
	if err := update.Writable(u.exe); err != nil {
		return err.Error()
	}
	return ""
}

func (s *Server) publishUpdate() { s.hub.Publish("update", s.updateState(), false, true) }

// checkUpdate asks GitHub for the latest release.
func (s *Server) checkUpdate(ctx context.Context) {
	u := &s.upd
	r, err := update.Latest(ctx, u.client)
	u.mu.Lock()
	was := ""
	if u.latest != nil {
		was = u.latest.Version
	}
	u.checked = time.Now()
	if err != nil {
		u.err = "could not check for a newer version: " + err.Error()
	} else {
		u.err, u.latest = "", &r
	}
	u.mu.Unlock()
	if err == nil && r.Version != was && update.Newer(r.Version, Version) {
		s.run.Log("info", fmt.Sprintf("navtexd v%s is available (this is v%s): %s", r.Version, Version, r.URL))
	}
	s.publishUpdate()
}

// updateLoop checks a few minutes after starting and then once a day, while update.check is on.
func (s *Server) updateLoop(ctx context.Context) {
	t := time.NewTimer(3 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.upd.mu.Lock()
		due := time.Since(s.upd.checked) >= 23*time.Hour
		s.upd.mu.Unlock()
		if due && s.run.Config().Update.Check {
			s.checkUpdate(ctx)
		}
		t.Reset(time.Hour)
	}
}

func (s *Server) updateRoutes(mux *http.ServeMux, tunnel bool) {
	mux.HandleFunc("GET /api/update", s.admin(tunnel, func(w http.ResponseWriter, r *http.Request, id Identity) { writeJSON(w, 200, s.updateState()) }))
	mux.HandleFunc("POST /api/update/check", s.admin(tunnel, func(w http.ResponseWriter, r *http.Request, id Identity) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		s.checkUpdate(ctx)
		writeJSON(w, 200, s.updateState())
	}))
	mux.HandleFunc("POST /api/update/install", s.admin(tunnel, s.updateInstall))
	mux.HandleFunc("POST /api/update/rollback", s.admin(tunnel, s.updateRollback))
}

// begin marks the updater busy; false if it already is or a new version waits for its restart.
func (s *Server) beginUpdate(what string) error {
	u := &s.upd
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.busy != "" {
		return errors.New("busy: " + u.busy)
	}
	if u.installed != "" {
		return fmt.Errorf("v%s is already in place and waits for navtexd to restart", u.installed)
	}
	u.busy = what
	return nil
}

func (s *Server) setBusy(what string) {
	s.upd.mu.Lock()
	s.upd.busy = what
	s.upd.mu.Unlock()
	s.publishUpdate()
}

func (s *Server) updateInstall(w http.ResponseWriter, r *http.Request, id Identity) {
	u := &s.upd
	u.mu.Lock()
	rel := u.latest
	why := "no newer version is known; check first"
	if rel != nil && update.Newer(rel.Version, Version) {
		why = s.whyNotInstall(rel)
	}
	u.mu.Unlock()
	if why != "" {
		writeJSON(w, 409, map[string]any{"error": why})
		return
	}
	if err := s.beginUpdate("downloading v" + rel.Version); err != nil {
		writeJSON(w, 409, map[string]any{"error": err.Error()})
		return
	}
	s.publishUpdate()
	writeJSON(w, 202, s.updateState())
	go s.install(*rel)
}

func (s *Server) install(rel update.Release) {
	u := &s.upd
	fail := func(err error) {
		u.mu.Lock()
		u.busy, u.err = "", "the upgrade to v"+rel.Version+" failed: "+err.Error()
		u.mu.Unlock()
		s.run.Log("warn", "upgrade to v"+rel.Version+" failed: "+err.Error()+" (nothing was changed)")
		s.publishUpdate()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	prog, err := update.Fetch(ctx, u.client, rel, u.pub, update.This())
	if err != nil {
		fail(err)
		return
	}
	s.setBusy("saving the settings and the message log")
	dir, err := update.BackupSettings(s.run.DataDir(), Version)
	if err != nil {
		fail(fmt.Errorf("saving the settings: %v", err))
		return
	}
	db, err := s.st.Backup("before-upgrade-from-v"+Version, 2)
	if err != nil {
		fail(fmt.Errorf("saving the message log: %v", err))
		return
	}
	s.setBusy("installing v" + rel.Version)
	if err := update.Install(u.exe, prog, Version); err != nil {
		fail(err)
		return
	}
	u.mu.Lock()
	u.busy, u.err, u.installed = "", "", rel.Version
	u.mu.Unlock()
	s.run.Log("info", fmt.Sprintf("navtexd v%s installed in place of v%s (kept as %s; settings saved in backups/%s, message log in backups/%s)",
		rel.Version, Version, filepath.Base(update.Previous(u.exe)), dir, db))
	s.publishUpdate()
	s.restartFor("navtexd is restarting as v" + rel.Version + ".")
}

func (s *Server) updateRollback(w http.ResponseWriter, r *http.Request, id Identity) {
	if err := s.beginUpdate("going back to the previous version"); err != nil {
		writeJSON(w, 409, map[string]any{"error": err.Error()})
		return
	}
	back, err := update.RollbackAll(s.upd.exe, s.run.DataDir(), Version)
	s.upd.mu.Lock()
	s.upd.busy = ""
	if err == nil {
		s.upd.installed = back
	}
	s.upd.mu.Unlock()
	if err != nil {
		s.publishUpdate()
		writeJSON(w, 409, map[string]any{"error": err.Error()})
		return
	}
	s.run.Log("info", fmt.Sprintf("navtexd v%s put back in place of v%s, with the settings saved when it was upgraded", back, Version))
	s.publishUpdate()
	writeJSON(w, 200, s.updateState())
	go s.restartFor("navtexd is restarting as v" + back + ".")
}

// restartFor restarts the program (Restart) after a moment, so the answer and the last events reach the browsers. Without
// Restart the administrator is asked to restart it.
func (s *Server) restartFor(why string) {
	if s.Restart == nil {
		s.run.Log("warn", "restart navtexd to start using the new version")
		return
	}
	time.Sleep(time.Second)
	s.byeNote.Store(why + " This page reconnects by itself.")
	s.Restart()
}
