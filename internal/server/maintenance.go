package server

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"navtex/internal/gbcode"
	"navtex/internal/store"
	"navtex/internal/yand"
)

// maintenanceRoutes are the Database dialog: compacting, pruning, identifying and reading again, export and import.
func (s *Server) maintenanceRoutes(mux *http.ServeMux, tunnel bool) {
	mux.HandleFunc("POST /api/maintenance/compact", s.admin(tunnel, s.maintCompact))
	mux.HandleFunc("POST /api/maintenance/prune", s.admin(tunnel, s.maintPrune))
	mux.HandleFunc("POST /api/maintenance/reident", s.admin(tunnel, s.maintReident))
	mux.HandleFunc("POST /api/maintenance/reread-chinese", s.admin(tunnel, s.maintRereadChinese))
	mux.HandleFunc("GET /api/database", s.admin(tunnel, s.dbInfo))
	mux.HandleFunc("GET /api/database/export", s.admin(tunnel, s.dbExport))
	mux.HandleFunc("POST /api/database/import", s.admin(tunnel, s.dbImport))
}

// dbInfo describes the log database for the Database dialog.
func (s *Server) dbInfo(w http.ResponseWriter, r *http.Request, id Identity) {
	writeJSON(w, 200, map[string]any{"records": s.st.Count(), "bytes": s.st.Size(), "backups": s.st.Backups(), "undo": s.undoState()})
}

// maintCompact empties the old trash and shrinks the database file (after saving a copy; the last three copies are kept).
func (s *Server) maintCompact(w http.ResponseWriter, r *http.Request, id Identity) {
	before := s.st.Size()
	name, err := s.st.Backup("before-compact", 3)
	if err != nil {
		fail(w, 500, fmt.Errorf("could not save a backup first: %w", err))
		return
	}
	if err := s.st.Compact(); err != nil {
		fail(w, 500, err)
		return
	}
	s.run.Log("info", fmt.Sprintf("message database compacted (%d -> %d bytes), backup %s", before, s.st.Size(), name))
	writeJSON(w, 200, map[string]any{"ok": true, "before": before, "after": s.st.Size(), "backup": name})
}

// pruneFilter turns a request of the Database dialog's "Prune" section into a filter. The modes follow YaND's log maintenance:
// "date" (received before a UTC date), "distance" (closer than km), "both" (both at once) and "unid" (records without a station).
// The first three keep records without a station: their distance is not known. freq (kHz, 0 = all) limits any of them to a channel.
func pruneFilter(mode, before string, km, freq float64) (store.Filter, error) {
	var f store.Filter
	if freq < 0 || math.IsNaN(freq) || math.IsInf(freq, 0) {
		return f, errors.New("bad frequency")
	}
	if freq > 0 {
		f.Channel = int(math.Round(freq * 1000))
	}
	if mode == "date" || mode == "both" {
		if len(before) != 10 {
			return f, errors.New("give the date (yyyy-mm-dd)")
		}
		t, err := parseTime(before)
		if err != nil {
			return f, err
		}
		f.To = t // received before 00:00 UTC of that day
	}
	if mode == "distance" || mode == "both" {
		if !(km > 0) || km > 40100 || math.IsInf(km, 0) {
			return f, errors.New("give a distance in km, more than 0")
		}
		f.MaxDistance = km
	}
	switch mode {
	case "date":
		f.OmitUnid = true
	case "distance", "both":
	case "unid":
		f.Unidentified = true
	default:
		return f, errors.New("no such way to prune the log")
	}
	return f, nil
}

// maintPrune counts (dry) or deletes the records matching a pruning rule. The deletion is one action that Undo takes back (the
// records stay in the trash for 30 days, which compacting does not shorten, unless "erase" asks for a deletion for good); a copy of the database is saved first.
func (s *Server) maintPrune(w http.ResponseWriter, r *http.Request, id Identity) {
	var body struct {
		Mode    string  `json:"mode"`
		Before  string  `json:"before"`
		Km      float64 `json:"km"`
		Freq    float64 `json:"freq"`
		Dry     bool    `json:"dry"`
		Compact bool    `json:"compact"`
		Erase   bool    `json:"erase"` // delete for good: no trash, no Undo
	}
	if err := readBody(r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	f, err := pruneFilter(body.Mode, body.Before, body.Km, body.Freq)
	if err != nil {
		fail(w, 400, err)
		return
	}
	f.Limit = 1 // only the count is wanted
	_, n := s.st.Query(f)
	if body.Dry {
		writeJSON(w, 200, map[string]any{"matches": n, "records": s.st.Count()})
		return
	}
	if n == 0 {
		writeJSON(w, 200, map[string]any{"deleted": 0, "records": s.st.Count(), "undo": s.undoState()})
		return
	}
	backup, err := s.st.Backup("before-prune", 3)
	if err != nil {
		fail(w, 500, fmt.Errorf("could not save a backup first: %w", err))
		return
	}
	f.Limit = 0
	del, how := s.st.DeleteWhere, "Undo brings them back"
	if body.Erase {
		del, how = s.st.EraseWhere, "for good"
	}
	c, err := del(f)
	if err != nil {
		fail(w, 500, err)
		return
	}
	s.run.Log("info", fmt.Sprintf("log pruned (%s): %d records deleted (%s), backup %s", body.Mode, c, how, backup))
	out := map[string]any{"deleted": c, "backup": backup}
	if body.Compact {
		before := s.st.Size()
		if err := s.st.Compact(); err != nil {
			fail(w, 500, err)
			return
		}
		out["size_before"], out["size_after"] = before, s.st.Size()
	}
	s.hub.Publish("record", recordMsg{Action: "restore"}, false, false) // (makes the Log tab load its list again)
	out["records"], out["undo"] = s.st.Count(), s.undoState()
	writeJSON(w, 200, out)
}

// maintReident identifies the messages without a station again (after keywords were added). With "reload" the station file is
// read from disk first, for the case that it was replaced outside the program. With "dry" it only says what would happen. The
// changes are one action that Undo takes back, and a copy of the database is saved first.
func (s *Server) maintReident(w http.ResponseWriter, r *http.Request, id Identity) {
	var body struct {
		Freq   float64 `json:"freq"`
		Dry    bool    `json:"dry"`
		Reload bool    `json:"reload"`
	}
	if err := readBody(r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	out := map[string]any{}
	if body.Reload {
		rl, err := s.cat.ReloadFromDisk()
		if err != nil {
			fail(w, 400, err)
			return
		}
		out["reloaded"] = rl
		if rl.Changed {
			s.run.Log("info", fmt.Sprintf("station table read again from the station file: %d stations (%d added, %d removed)", rl.Stations, rl.Added, rl.Removed))
			s.hub.Publish("stations", map[string]any{"changed": 0}, false, false)
			if rl.Moved > 0 && !body.Dry {
				s.hub.Publish("record", recordMsg{Action: "restore"}, false, false)
			}
		}
	}
	if !body.Dry {
		backup, err := s.st.Backup("before-reident", 3)
		if err != nil {
			fail(w, 500, fmt.Errorf("could not save a backup first: %w", err))
			return
		}
		out["backup"] = backup
	}
	res, err := s.cat.ReidentifyUnid(s.st, body.Freq, body.Dry, "identified the unidentified messages again")
	if err != nil {
		fail(w, 500, err)
		return
	}
	out["result"] = res
	if !body.Dry {
		s.run.Log("info", fmt.Sprintf("unidentified messages identified again: %d of %d got a station", res.Found, res.Checked))
		if res.Found > 0 {
			s.hub.Publish("record", recordMsg{Action: "restore"}, false, false)
		}
		out["undo"] = s.undoState()
	}
	out["records"] = s.st.Count()
	writeJSON(w, 200, out)
}

// maintRereadChinese reads the stored messages of the 486 kHz channel again with the Chinese reader as it is now: the text
// (Corrected) is made again from the raw lines, and a header number that was stored as letters (EAIY for EA86, from builds that
// read the figures shift wrongly) gets its digits. The raw lines are never touched. With "dry" it only says what would change.
// The changes are one action that Undo takes back, and a copy of the database is saved first.
func (s *Server) maintRereadChinese(w http.ResponseWriter, r *http.Request, id Identity) {
	var body struct {
		Dry bool `json:"dry"`
	}
	if err := readBody(r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	recs, _ := s.st.Query(store.Filter{Channel: 486000})
	var res struct {
		Checked int `json:"checked"`
		Changed int `json:"changed"`
		Serials int `json:"serials"`
	}
	var changed []store.Record
	for _, r := range recs {
		res.Checked++
		n := r
		s.run.Correct(&n)
		if d, ok := gbcode.SerialDigits(n.Serial); ok && len(n.Lines) > 0 && strings.HasPrefix(n.Lines[0].Text, "ZCZC") {
			n.Serial = d
			res.Serials++
		}
		if n.Corrected == r.Corrected && n.Serial == r.Serial {
			continue
		}
		res.Changed++
		changed = append(changed, n)
	}
	out := map[string]any{"result": res}
	if !body.Dry && len(changed) > 0 {
		backup, err := s.st.Backup("before-reread", 3)
		if err != nil {
			fail(w, 500, fmt.Errorf("could not save a backup first: %w", err))
			return
		}
		out["backup"] = backup
		if _, err := s.st.UpdateManyUndoable(changed, "read the Chinese messages again"); err != nil {
			fail(w, 500, err)
			return
		}
		s.run.Log("info", fmt.Sprintf("Chinese messages read again: %d of %d changed", res.Changed, res.Checked))
		s.hub.Publish("record", recordMsg{Action: "restore"}, false, false)
		out["undo"] = s.undoState()
	}
	out["records"] = s.st.Count()
	writeJSON(w, 200, out)
}

// dbExport downloads the log (all records, or those matching the Log tab's filter parameters).
func (s *Server) dbExport(w http.ResponseWriter, r *http.Request, id Identity) {
	f, err := logFilterZ(r.URL.Query(), true, s.zone(), time.Now())
	if err != nil {
		fail(w, 400, err)
		return
	}
	name := "navtexd-log-" + time.Now().UTC().Format("20060102T150405Z") + ".jsonl"
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	n, err := s.st.Export(w, f)
	if err != nil {
		s.run.Log("warn", "log export: "+err.Error())
		return
	}
	s.run.Log("info", fmt.Sprintf("log exported: %d records", n))
}

// importReply is what an import says: the result, and for a file of YaND what it was.
type importReply struct {
	store.ImportResult
	Source string `json:"source,omitempty"`  // "YaND database" or "YaND report"
	NoText int    `json:"no_text,omitempty"` // records of a YaND database whose text is not in it (deleted or overwritten there)
}

// dbImport reads a log file from the request body; mode=replace or merge. The file is an export of this program, or the messages
// file of an earlier version, or a log of YaND (YAND_DB.ABS, or a reception report), recognized by its contents.
func (s *Server) dbImport(w http.ResponseWriter, r *http.Request, id Identity) {
	replace := r.URL.Query().Get("mode") == "replace"
	if r.URL.Query().Get("mode") != "replace" && r.URL.Query().Get("mode") != "merge" {
		fail(w, 400, errors.New("mode must be merge or replace"))
		return
	}
	body := bufio.NewReaderSize(http.MaxBytesReader(w, r.Body, 1<<30), 64<<10)
	head, _ := body.Peek(8192)
	rep := importReply{}
	var res store.ImportResult
	var err error
	switch yand.Kind(head) {
	case "abs":
		rep.Source = "YaND database"
		res, rep.NoText, err = s.importYaND(body, true, replace)
	case "report":
		rep.Source = "YaND report"
		res, _, err = s.importYaND(body, false, replace)
	default:
		var place func(*store.Record)
		if s.cat != nil {
			place = s.cat.Placer()
		}
		res, err = s.st.ImportWith(body, replace, place)
	}
	if err != nil {
		fail(w, 400, err)
		return
	}
	if s.cat != nil {
		s.cat.Resync() // (the records' places in the table follow their stations' keys)
	}
	rep.ImportResult = res
	from := "log"
	if rep.Source != "" {
		from = rep.Source
	}
	if replace {
		s.run.Log("info", fmt.Sprintf("log replaced by an import of a %s: %d records (the old log of %d records is saved as backups/%s)", from, res.Added, res.Replaced, res.Backup))
	} else {
		s.run.Log("info", fmt.Sprintf("%s import (merge): %d records added, %d already there", from, res.Added, res.Skipped))
	}
	s.hub.Publish("record", recordMsg{Action: "restore"}, false, false)
	writeJSON(w, 200, rep)
}

// importYaND converts a YaND database (abs) or reception report from r and puts its records in the log. It returns how many
// records of a database have no text.
func (s *Server) importYaND(r io.Reader, abs, replace bool) (store.ImportResult, int, error) {
	var recs []store.Record
	noText := 0
	if abs {
		tmp, err := os.CreateTemp("", "yand-*.abs") // the database is read page by page: it is not held in memory
		if err != nil {
			return store.ImportResult{}, 0, err
		}
		defer os.Remove(tmp.Name())
		defer tmp.Close()
		n, err := io.Copy(tmp, r)
		if err != nil {
			return store.ImportResult{}, 0, err
		}
		var st yand.Stats
		if recs, st, err = yand.ReadABS(tmp, n); err != nil {
			return store.ImportResult{}, 0, err
		}
		noText = st.NoText
	} else {
		var err error
		if recs, err = yand.ReadReport(r); err != nil {
			return store.ImportResult{}, 0, err
		}
	}
	place := func(*store.Record) {}
	if s.cat != nil {
		place = s.cat.Placer()
	}
	ptrs := make([]*store.Record, len(recs))
	for i := range recs {
		place(&recs[i])
		ptrs[i] = &recs[i]
	}
	res, err := s.st.ImportRecords(ptrs, replace)
	return res, noText, err
}
