package server

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"navtex/internal/catalog"
	"navtex/internal/stations"
)

// stationRoutes are the Stations tab: the station table and its changes, the keyword glossary, and the display defaults.
func (s *Server) stationRoutes(mux *http.ServeMux, tunnel bool) {
	mux.HandleFunc("GET /api/stations", s.viewer(tunnel, s.stationList))
	mux.HandleFunc("GET /api/stations/export", s.viewer(tunnel, s.stationExport))
	mux.HandleFunc("PUT /api/stations/{id}/keywords", s.admin(tunnel, s.stationKeywords))
	mux.HandleFunc("PUT /api/glossary", s.admin(tunnel, s.glossarySet))
	mux.HandleFunc("GET /api/ui-defaults", s.viewer(tunnel, s.uiDefaultsGet))
	mux.HandleFunc("PUT /api/ui-defaults", s.admin(tunnel, s.uiDefaultsSet))
	mux.HandleFunc("PUT /api/stations/{id}", s.admin(tunnel, s.stationEdit))
	mux.HandleFunc("DELETE /api/stations/{id}", s.admin(tunnel, s.stationRemove))
	mux.HandleFunc("POST /api/stations", s.admin(tunnel, s.stationAdd))
	mux.HandleFunc("POST /api/stations/{id}/restore", s.admin(tunnel, s.stationRestore))
	mux.HandleFunc("GET /api/stations/{id}/restore", s.viewer(tunnel, s.stationRestorePlan))
	mux.HandleFunc("POST /api/stations/revert", s.admin(tunnel, s.stationRevertAll))
	mux.HandleFunc("POST /api/stations/import", s.admin(tunnel, s.stationImport))
}

type stationMsg struct {
	ID       int       `json:"id"`
	NavArea  int       `json:"area"`
	Freq     float64   `json:"freq"`
	B1       string    `json:"b1"`
	Callsign string    `json:"call"`
	Name     string    `json:"name"`
	CC       string    `json:"cc"`
	Country  string    `json:"country"`
	Lat      float64   `json:"lat"`
	Lon      float64   `json:"lon"`
	Times    [6]string `json:"times"`
	GID      []string  `json:"gid"`
	UID      []string  `json:"uid"`
	Km       float64   `json:"km,omitempty"`   // from the receiver; only for clients allowed to know it
	Brg      float64   `json:"brg,omitempty"`  // bearing from the receiver
	Heard    int       `json:"heard"`          // records of this station in the log
	Last     int64     `json:"last,omitempty"` // when the latest began (ms since 1970)
	// what is the operator's (the rest is shipped with the program): keywords added, shipped keywords removed, a station of one's own,
	// a changed row; Edits counts them
	OwnGID   []string `json:"own_gid,omitempty"`
	OwnUID   []string `json:"own_uid,omitempty"`
	DelGID   []string `json:"del_gid,omitempty"`
	DelUID   []string `json:"del_uid,omitempty"`
	Own      bool     `json:"own,omitempty"`       // a station of the operator's own
	Deleted  bool     `json:"deleted,omitempty"`   // a shipped station that the operator deleted (in the list, not used)
	Renamed  bool     `json:"renamed,omitempty"`   // a shipped station that the operator gave another name
	ShipName string   `json:"ship_name,omitempty"` // (then) the name it is shipped with
	Edits    int      `json:"edits"`
	Pri      bool     `json:"pri,omitempty"` // on the priority list of the Timeline tab
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func (s *Server) stationList(w http.ResponseWriter, r *http.Request, id Identity) {
	ver, list := s.cat.Stations()
	out := make([]stationMsg, len(list))
	op := s.run.Config().Operator
	var lat, lon *float64
	if s.withDist(id) {
		lat, lon = &op.LatDeg, &op.LonDeg
	}
	heard := s.st.HeardByStation()
	org := s.cat.Origins()
	for i, x := range list {
		out[i] = stationMsgFor(i+1, x, lat, lon)
		out[i].Pri = s.cat.IsPriority(i + 1)
		if len(org) == len(list) {
			o := org[i]
			out[i].OwnGID, out[i].OwnUID, out[i].DelGID, out[i].DelUID, out[i].Own, out[i].Deleted, out[i].Edits = o.OwnGID, o.OwnUID, o.DelGID, o.DelUID, o.Own, o.Deleted, o.Edits()
			out[i].Renamed, out[i].ShipName = o.Renamed, o.ShipName
		}
		if h, ok := heard[i+1]; ok {
			out[i].Heard = h.N
			if !h.Last.IsZero() {
				out[i].Last = h.Last.UnixMilli()
			}
		}
	}
	own, deleted, edited := s.cat.Changes()
	writeJSON(w, 200, map[string]any{"version": ver, "stations": out, "changes": map[string]int{"own": own, "deleted": deleted, "edited": edited}, "gloss": s.cat.Glossary()})
}

// stationBody is what the editor sends for a station: the fields that may change, and for a new station the ones that make its key.
type stationBody struct {
	NavArea int       `json:"area"`
	Freq    float64   `json:"freq"`
	B1      string    `json:"b1"`
	Call    string    `json:"call"`
	Name    string    `json:"name"`
	CC      string    `json:"cc"`
	Country string    `json:"country"`
	Lat     float64   `json:"lat"`
	Lon     float64   `json:"lon"`
	Times   [6]string `json:"times"`
	Revert  bool      `json:"revert"` // the fields as shipped
}

func (b stationBody) fields() catalog.StationFields {
	return catalog.StationFields{Name: b.Name, CountryCode: b.CC, Country: b.Country, Lat: b.Lat, Lon: b.Lon, Times: b.Times}
}

func (s *Server) stationChanged(w http.ResponseWriter, what string, n int) {
	s.run.Log("info", fmt.Sprintf("station table: %s", what))
	s.hub.Publish("stations", map[string]any{"changed": n}, false, false)
	writeJSON(w, 200, map[string]any{"ok": true, "id": n})
}

func (s *Server) stationEdit(w http.ResponseWriter, r *http.Request, id Identity) {
	n, _ := strconv.Atoi(r.PathValue("id"))
	var b stationBody
	if err := readBody(r, &b); err != nil {
		fail(w, 400, err)
		return
	}
	var err error
	if b.Revert {
		err = s.cat.RevertStation(n)
	} else {
		err = s.cat.SetStation(n, b.fields())
	}
	if err != nil {
		fail(w, 400, err)
		return
	}
	st, _ := s.cat.Station(n)
	s.stationChanged(w, fmt.Sprintf("%s %s changed", st.Callsign, st.Name), n)
}

func (s *Server) stationAdd(w http.ResponseWriter, r *http.Request, id Identity) {
	var b stationBody
	if err := readBody(r, &b); err != nil {
		fail(w, 400, err)
		return
	}
	n, err := s.cat.AddStation(stations.Station{NavArea: b.NavArea, FreqKHz: b.Freq, ID: b.B1, Callsign: b.Call, Name: b.Name, CountryCode: b.CC, Country: b.Country, Lat: b.Lat, Lon: b.Lon, Times: b.Times})
	if err != nil {
		fail(w, 400, err)
		return
	}
	s.stationChanged(w, fmt.Sprintf("station %s %s added", b.Call, b.Name), n)
}

func (s *Server) stationRemove(w http.ResponseWriter, r *http.Request, id Identity) {
	n, _ := strconv.Atoi(r.PathValue("id"))
	st, _ := s.cat.Station(n)
	if err := s.cat.RemoveStation(n); err != nil {
		fail(w, 400, err)
		return
	}
	s.stationChanged(w, fmt.Sprintf("station %s %s removed", st.Callsign, st.Name), 0)
}

// stationRestore puts a deleted shipped station back (GET with ?plan=1 names the own stations that this takes out of use);
// stationRevertAll puts the whole table back as shipped.
func (s *Server) stationRestore(w http.ResponseWriter, r *http.Request, id Identity) {
	n, _ := strconv.Atoi(r.PathValue("id"))
	if err := s.cat.RestoreStation(n); err != nil {
		fail(w, 400, err)
		return
	}
	st, _ := s.cat.Station(n)
	s.stationChanged(w, fmt.Sprintf("station %s %s restored", st.Callsign, st.Name), n)
}

func (s *Server) stationRestorePlan(w http.ResponseWriter, r *http.Request, id Identity) {
	n, _ := strconv.Atoi(r.PathValue("id"))
	writeJSON(w, 200, map[string]any{"own": nonNil(s.cat.RestorePlan(n))})
}

func (s *Server) stationRevertAll(w http.ResponseWriter, r *http.Request, id Identity) {
	own, deleted, edited := s.cat.Changes()
	backup, err := s.cat.RevertAll()
	if err != nil {
		fail(w, 400, err)
		return
	}
	s.run.Log("info", fmt.Sprintf("station table back as shipped: %d own stations removed, %d deleted ones restored, %d with other keywords reverted (the previous table is saved as backups/%s)", own, deleted, edited, backup))
	s.hub.Publish("stations", map[string]any{"changed": 0}, false, false)
	writeJSON(w, 200, map[string]any{"ok": true, "backup": backup})
}

func (s *Server) stationExport(w http.ResponseWriter, r *http.Request, id Identity) {
	w.Header().Set("Content-Type", "text/plain; charset=us-ascii")
	w.Header().Set("Content-Disposition", `attachment; filename="navtexd_stations.txt"`)
	w.Write(s.cat.Export())
}

func (s *Server) stationKeywords(w http.ResponseWriter, r *http.Request, id Identity) {
	n, _ := strconv.Atoi(r.PathValue("id"))
	var body struct {
		Type     string   `json:"type"`
		Keywords []string `json:"keywords"`
		Revert   bool     `json:"revert"` // the shipped list again
	}
	if err := readBody(r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	set := func() error { return s.cat.SetKeywords(n, body.Type, body.Keywords) }
	if body.Revert {
		set = func() error { return s.cat.RevertKeywords(n, body.Type) }
	}
	if err := set(); err != nil {
		fail(w, 400, err)
		return
	}
	if st, ok := s.cat.Station(n); ok {
		s.run.Log("info", fmt.Sprintf("%s keywords of %s %s changed", strings.ToUpper(body.Type), st.Callsign, st.Name))
	}
	s.hub.Publish("stations", map[string]any{"changed": n}, false, false)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// glossarySet sets (or, with an empty text, removes) the English meaning of one keyword.
func (s *Server) glossarySet(w http.ResponseWriter, r *http.Request, id Identity) {
	var body struct {
		Keyword string `json:"keyword"`
		Text    string `json:"text"`
	}
	if err := readBody(r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	if err := s.cat.SetGloss(body.Keyword, body.Text); err != nil {
		fail(w, 400, err)
		return
	}
	s.hub.Publish("stations", map[string]any{"changed": 0}, false, false)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) stationImport(w http.ResponseWriter, r *http.Request, id Identity) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		fail(w, 400, err)
		return
	}
	// mode: replace (the default; the file becomes the table) or merge (add the stations that are missing, and the file's keywords to
	// the ones that are there; nothing is deleted)
	switch mode := r.URL.Query().Get("mode"); mode {
	case "merge":
		res, err := s.cat.ImportMerge(data)
		if err != nil {
			fail(w, 400, err)
			return
		}
		if res.Added+res.Changed > 0 {
			s.run.Log("info", fmt.Sprintf("station table merged with an import: %d stations added, %d changed, %d keywords added (the previous table is saved as backups/%s)", res.Added, res.Changed, res.Keywords, res.Backup))
			s.hub.Publish("stations", map[string]any{"changed": 0}, false, false)
		}
		writeJSON(w, 200, map[string]any{"stations": res.Stations, "added": res.Added, "changed": res.Changed, "keywords": res.Keywords, "backup": res.Backup, "merged": true, "notes": nonNil(res.Notes)})
		return
	case "", "replace":
	default:
		fail(w, 400, fmt.Errorf("unknown import mode %q", mode))
		return
	}
	n, backup, notes, err := s.cat.Import(data)
	if err != nil {
		fail(w, 400, err)
		return
	}
	s.run.Log("info", fmt.Sprintf("station table replaced by an import: %d stations (the previous table is saved as backups/%s)", n, backup))
	out := map[string]any{"stations": n, "backup": backup, "notes": nonNil(notes)}
	s.hub.Publish("stations", map[string]any{"changed": 0}, false, false)
	writeJSON(w, 200, out)
}
