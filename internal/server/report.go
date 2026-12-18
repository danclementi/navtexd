package server

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"navtex/internal/config"
	"navtex/internal/store"
)

// The report: records a user has collected for a reception report. The list of record IDs lives in the user's own
// browser (every user, administrator or viewer, has their own); the server only turns a list of IDs into rows or text,
// applying the same privacy rules as everywhere else (a viewer gets no distances and no personal information).

type reportReq struct {
	IDs      []int64 `json:"ids"`
	Info     string  `json:"info"`
	Comments *bool   `json:"comments"` // false: the comments of the records are left out (absent: included)
}

// reportOrder is the order of the frequency groups in a report: the NAVTEX channels as listed here, then any other
// frequency (ascending).
var reportOrder = []int{518000, 490000, 486000, 424000, 4209500}

func reportRank(hz int) int {
	for i, f := range reportOrder {
		if f == hz {
			return i
		}
	}
	return len(reportOrder)
}

// The columns of the summary table (a monospaced font lines them up). The station and country have 33 characters (the longest
// in the station table), the distance is right-aligned in 9. The KHz and CALL columns are as wide as the longest value in the
// report, at least 3: a report of 518, 490, 486 or 424 kHz stations with three-letter callsigns is exactly 69 characters wide,
// and one with 4209.5 kHz or a callsign like DDH49 or CTV-251 is wider, the same in every frequency group.
const (
	reportStationW = 33
	reportDistW    = 9
	reportMaxCall  = 12
)

// reportRow is one line of the summary table, before it is laid out.
type reportRow struct {
	when                         time.Time
	khz, id, call, station, dist string
	comment                      string
}

func (r reportRow) widths() (int, int) { return len(r.khz), len([]rune(r.call)) }

// reportWidths gives the widths of the KHz and CALL columns for a report.
func reportWidths(rows []reportRow) (khz, call int) {
	khz, call = 3, 3
	for _, r := range rows {
		k, c := r.widths()
		if k > khz {
			khz = k
		}
		if c > call {
			call = c
		}
	}
	if call > reportMaxCall {
		call = reportMaxCall
	}
	return khz, call
}

// reportHeader is the column heading for those widths.
func reportHeader(khz, call int) string {
	return fmt.Sprintf("YYYYMMDD HHMM %-*s ID  %-*s %-*s%*s", khz, "KHz", call+1, "CALL", reportStationW, "STATION,COUNTRY", reportDistW, "DIST (Km)")
}

// text lays the row out: the columns of the heading, then the comment (if any) after them.
func (r reportRow) text(khz, call int) string {
	c := []rune(r.call)
	if len(c) > call {
		c = c[:call]
	}
	line := fmt.Sprintf("%s %-*s %s %-*s %-*s%*s", r.when.UTC().Format("20060102 1504"), khz, r.khz, r.id, call, string(c), reportStationW, fitStation(r.station, reportStationW), reportDistW, r.dist)
	if r.comment != "" {
		return line + " [" + r.comment + "]"
	}
	return strings.TrimRight(line, " ")
}

// fitStation shortens "Name,CCC" to w characters (a station added by the user may have a longer name): the name is cut,
// the country stays.
func fitStation(name string, w int) string {
	r := []rune(name)
	if len(r) <= w {
		return name
	}
	cc := ""
	if i := strings.LastIndex(name, ","); i >= 0 {
		cc = name[i:]
	}
	keep := w - len([]rune(cc))
	if keep < 1 {
		return string(r[:w])
	}
	return strings.TrimRight(string([]rune(name[:len(name)-len(cc)])[:keep]), " ") + cc
}

// sortKey is the value of one sort level for one record: records compare by n, then by s.
type sortKey struct {
	n int64
	s string
}

func (a sortKey) less(b sortKey) bool { return a.n < b.n || a.n == b.n && a.s < b.s }

// reportSorted is a report's records in report order, with the levels of report.sort and each record's values for them.
type reportSorted struct {
	recs   []store.Record
	levels []config.ReportLevel
	keys   [][]sortKey
}

// reportKey is the value of key for rec: frequency (518, 490, 486, 424, 4209.5 kHz, then others ascending), NAVAREA and
// B1 (not known last), time, decoding channel, station (by name and country, unidentified last), comment (case ignored,
// none last).
func (s *Server) reportKey(key string, rec store.Record) sortKey {
	switch key {
	case "frequency":
		r := reportRank(rec.Channel)
		if r == len(reportOrder) {
			return sortKey{n: int64(r)<<32 | int64(rec.Channel)}
		}
		return sortKey{n: int64(r) << 32}
	case "navarea":
		if rec.NavArea <= 0 {
			return sortKey{n: 1 << 30}
		}
		return sortKey{n: int64(rec.NavArea)}
	case "b1":
		if rec.B1 == "" || rec.B1 == "?" {
			return sortKey{n: 1}
		}
		return sortKey{s: rec.B1}
	case "time":
		return sortKey{n: rec.Received.UnixNano()}
	case "channel":
		return sortKey{n: int64(rec.Rcv)}
	case "comment":
		c := strings.ToUpper(strings.TrimSpace(rec.Comment))
		if c == "" {
			return sortKey{n: 1}
		}
		return sortKey{s: c}
	case "station":
		if st, ok := s.cat.Station(rec.StationID); ok {
			return sortKey{s: strings.ToUpper(st.Name + "," + st.CountryCode)}
		}
		return sortKey{n: 1}
	}
	return sortKey{}
}

// reportRecords returns the stored records for ids, once each (IDs that no longer exist are dropped), in the order of
// report.sort; records that are level on every chosen key are in time order.
func (s *Server) reportRecords(ids []int64) reportSorted {
	return s.reportRecordsBy(ids, s.run.Config().Report.Sort)
}

// reportRecordsBy is reportRecords in the order sortSpec (a report.sort value; an invalid one gives time order).
func (s *Server) reportRecordsBy(ids []int64, sortSpec string) reportSorted {
	seen := map[int64]bool{}
	var out reportSorted
	for _, n := range ids {
		if seen[n] {
			continue
		}
		seen[n] = true
		if rec, ok := s.st.Get(n); ok {
			out.recs = append(out.recs, rec)
		}
	}
	levels, _ := config.ParseReportSort(sortSpec) // (checked when it was set)
	return sortReport(out.recs, levels, s.reportKey)
}

// sortReport puts recs in the order of levels, with key giving a record's value for a key.
func sortReport(recs []store.Record, levels []config.ReportLevel, key func(string, store.Record) sortKey) reportSorted {
	keys := make([][]sortKey, len(recs))
	for i, rec := range recs {
		keys[i] = make([]sortKey, len(levels))
		for k, l := range levels {
			keys[i][k] = key(l.Key, rec)
		}
	}
	idx := make([]int, len(recs))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(x, y int) bool {
		a, b := idx[x], idx[y]
		for k := range levels {
			if ka, kb := keys[a][k], keys[b][k]; ka != kb {
				return ka.less(kb)
			}
		}
		ra, rb := recs[a], recs[b]
		if !ra.Received.Equal(rb.Received) {
			return ra.Received.Before(rb.Received)
		}
		return ra.ID < rb.ID
	})
	out := reportSorted{recs: make([]store.Record, len(idx)), levels: levels, keys: make([][]sortKey, len(idx))}
	for i, j := range idx {
		out.recs[i], out.keys[i] = recs[j], keys[j]
	}
	return out
}

// currentSort is report.sort normalised ("" is the default).
func (s *Server) currentSort() string {
	cur := strings.ToLower(strings.TrimSpace(s.run.Config().Report.Sort))
	if cur == "" {
		cur = config.DefaultReportSort
	}
	return cur
}

// sep is what goes between record i-1 and record i: the first level whose value changes starts a new group there, and so
// does every level after it, so the strongest separator of those levels is used ("heading", "blank" or "none").
func (r reportSorted) sep(i int) string {
	for k := range r.levels {
		if r.keys[i][k] == r.keys[i-1][k] {
			continue
		}
		best := "none"
		for _, l := range r.levels[k:] {
			if l.Sep == "heading" {
				return "heading"
			}
			if l.Sep == "blank" {
				best = "blank"
			}
		}
		return best
	}
	return "none"
}

// describe names the order for the Report tab: "Frequency › Channel › Date/Time".
func (r reportSorted) describe() string {
	names := map[string]string{"frequency": "Frequency", "navarea": "NAVAREA", "b1": "B1", "time": "Date/Time", "channel": "Channel", "station": "Station", "comment": "Comment"}
	var p []string
	for _, l := range r.levels {
		p = append(p, names[l.Key])
	}
	if len(p) == 0 {
		return "Date/Time"
	}
	return strings.Join(p, " › ")
}

func readReportReq(w http.ResponseWriter, r *http.Request) (reportReq, bool) {
	var q reportReq
	if err := readBody(r, &q); err != nil {
		fail(w, 400, err)
		return q, false
	}
	if len(q.IDs) > 5000 {
		fail(w, 400, errors.New("too many records in the report"))
		return q, false
	}
	return q, true
}

// reportList answers POST /api/report/list {ids}: the rows of the table in the Report tab.
func (s *Server) reportList(w http.ResponseWriter, r *http.Request, id Identity) {
	q, ok := readReportReq(w, r)
	if !ok {
		return
	}
	dist := s.withDist(id)
	out := []recordMsg{}
	sorted := s.reportRecords(q.IDs)
	for _, rec := range sorted.recs {
		out = append(out, brief(rec, dist))
	}
	writeJSON(w, 200, map[string]any{"records": out, "order": sorted.describe(), "sort": s.currentSort()})
}

// reportText answers POST /api/report/text {ids, info}: the report as plain text, in the order of report.sort (by default
// grouped by frequency, a blank line between the decoding channels of one frequency, in time order). info (the operator's
// personal information, administrators only) goes before or after the messages, or is left out.
func (s *Server) reportText(w http.ResponseWriter, r *http.Request, id Identity) {
	q, ok := readReportReq(w, r)
	if !ok {
		return
	}
	info := ""
	if id.Role != Admin {
		info = "none"
	} else {
		info = q.Info
	}
	text := s.reportTextFor(q.IDs, s.run.Config().Report.Sort, info, q.Comments == nil || *q.Comments, s.withDist(id))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(text))
}

// reportTextFor builds the report of the records ids in the order sortSpec. info "header" or "footer" puts the operator's
// personal information there (only for administrators and assistants with a token); comments leaves the records' comments
// in; dist shows distances.
func (s *Server) reportTextFor(ids []int64, sortSpec, mode string, comments, dist bool) string {
	sorted := s.reportRecordsBy(ids, sortSpec)
	recs := sorted.recs
	info := ""
	if mode == "header" || mode == "footer" {
		info = strings.TrimSpace(s.run.Config().Operator.Info)
	}
	// NavtexDX layout: a summary table, then "RAW LOG" with every message in full. CR LF line ends, as in the sample.
	var b strings.Builder
	put := func(f string, a ...any) { fmt.Fprintf(&b, f+"\r\n", a...) }
	if info != "" && mode == "header" {
		for _, l := range strings.Split(strings.ReplaceAll(info, "\r", ""), "\n") {
			put("%s", l)
		}
		put("")
	}
	rows := make([]reportRow, len(recs))
	for i, rec := range recs {
		call, name := "???", "Unknown,??"
		if st, ok := s.cat.Station(rec.StationID); ok {
			call = st.Callsign
			name = st.Name + "," + st.CountryCode
		}
		b1 := rec.B1
		if b1 == "" {
			b1 = "?"
		}
		km := ""
		if dist && rec.DistanceKm > 0 {
			km = fmt.Sprintf("%.0f", rec.DistanceKm)
		}
		comment := rec.Comment
		if !comments {
			comment = ""
		}
		rows[i] = reportRow{when: rec.Received, khz: store.FormatKHz(rec.Channel), id: fmt.Sprintf("$%02d%s", rec.NavArea, b1), call: call, station: name, dist: km, comment: comment}
	}
	khzW, callW := reportWidths(rows)
	head := reportHeader(khzW, callW)
	// the summary table: the column heading at the top, and between the groups of report.sort what their levels ask for
	for i := range recs {
		sep := "heading"
		if i > 0 {
			sep = sorted.sep(i)
		}
		switch sep {
		case "heading":
			if i > 0 {
				put("")
			}
			put("%s", head)
			put("%s", strings.Repeat("-", len(head)))
		case "blank":
			put("")
		}
		put("%s", rows[i].text(khzW, callW))
	}
	if len(recs) > 0 {
		put("")
		put("RAW LOG")
	}
	for n, rec := range recs {
		put("---")
		put("%s", rows[n].text(khzW, callW))
		text := rec.EffectiveLines()
		if cor := strings.Split(rec.Corrected, "\n"); rec.Corrected != "" && len(cor) == len(text) {
			text = cor // with the autocorrections, shown as [WORD] or [A|B]
		}
		for i, l := range rec.Lines {
			put("%s %02.0f> %s", l.Time.UTC().Format("2006-01-02 15:04:05"), float64(l.Quality), strings.TrimRight(text[i], "\r"))
		}
		put("")
	}
	if info != "" && mode == "footer" {
		put("---")
		for _, l := range strings.Split(strings.ReplaceAll(info, "\r", ""), "\n") {
			put("%s", l)
		}
		put("")
	}
	put("  ")
	return b.String()
}
