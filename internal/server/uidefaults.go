package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// UIFileName is the file in the data directory that holds the display settings the operator chose as the defaults for every
// browser: the layouts, column choices, colours and so on, which a browser otherwise keeps for itself (localStorage). A
// browser that has no settings of its own (a new one, or one whose site data were cleared) starts from them.
const UIFileName = "navtexd_ui.json"

// uiStore keeps the defaults, a map from the localStorage key of the browser to its value as text.
type uiStore struct {
	mu    sync.Mutex
	path  string
	prefs map[string]string
}

type uiFile struct {
	Version int               `json:"version"`
	Prefs   map[string]string `json:"prefs"`
}

// What a browser may keep as a default: the keys of the display settings. Not the choices that belong to one session or one
// person (the channel, the advanced switch, the Report list) nor the marker of this very mechanism.
var uiSkip = map[string]bool{"nx-chan": true, "nx-advanced": true, "nx-report-ids": true, "nx-defaults": true}

const (
	uiMaxKeys  = 200
	uiMaxValue = 64 << 10
	uiMaxTotal = 512 << 10
)

func uiKeyOK(k string) bool {
	if uiSkip[k] {
		return false
	}
	if strings.HasPrefix(k, "nx-log-") && k != "nx-log-pane" { // earlier versions kept the dates of the logs there
		return false
	}
	return strings.HasPrefix(k, "nx-") || strings.HasPrefix(k, "navtex.")
}

func openUI(dir string) *uiStore {
	u := &uiStore{path: filepath.Join(dir, UIFileName), prefs: map[string]string{}}
	if b, err := os.ReadFile(u.path); err == nil {
		var f uiFile
		if json.Unmarshal(b, &f) == nil {
			for k, v := range f.Prefs {
				if uiKeyOK(k) && len(v) <= uiMaxValue {
					u.prefs[k] = v
				}
			}
		}
	}
	return u
}

func (u *uiStore) get() map[string]string {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := make(map[string]string, len(u.prefs))
	for k, v := range u.prefs {
		out[k] = v
	}
	return out
}

// set replaces the defaults; keys that may not be defaults are left out. An empty set removes the file.
func (u *uiStore) set(prefs map[string]string) (int, error) {
	m := map[string]string{}
	total := 0
	for k, v := range prefs {
		if !uiKeyOK(k) {
			continue
		}
		if len(v) > uiMaxValue {
			return 0, errors.New("a setting is too large: " + k)
		}
		total += len(k) + len(v)
		m[k] = v
	}
	if len(m) > uiMaxKeys || total > uiMaxTotal {
		return 0, errors.New("too many settings")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(m) == 0 {
		if err := os.Remove(u.path); err != nil && !os.IsNotExist(err) {
			return 0, err
		}
		u.prefs = m
		return 0, nil
	}
	b, err := json.MarshalIndent(uiFile{Version: 1, Prefs: m}, "", " ")
	if err != nil {
		return 0, err
	}
	tmp := u.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return 0, err
	}
	if err := os.Rename(tmp, u.path); err != nil {
		os.Remove(tmp)
		return 0, err
	}
	u.prefs = m
	return len(m), nil
}

// uiDefaultsGet sends the defaults to any browser (a viewer's too: they hold nothing but display settings).
func (s *Server) uiDefaultsGet(w http.ResponseWriter, r *http.Request, id Identity) {
	writeJSON(w, 200, map[string]any{"prefs": s.ui.get()})
}

// uiDefaultsSet makes the settings of the administrator's browser the defaults; an empty set removes them.
func (s *Server) uiDefaultsSet(w http.ResponseWriter, r *http.Request, id Identity) {
	var body struct {
		Prefs map[string]string `json:"prefs"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, 400, err)
		return
	}
	n, err := s.ui.set(body.Prefs)
	if err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "n": n})
}
