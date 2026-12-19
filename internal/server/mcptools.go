package server

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"navtex/internal/config"
	"navtex/internal/presets"
	"navtex/internal/stations"
	"navtex/internal/store"
)

// The read tools of the MCP server (docs/MCP_DESIGN.md section 6). Every one needs the read scope, which every token has.

func (s *Server) mcpReadTools(srv *mcp.Server) {
	mcpTool(s, srv, &mcp.Tool{Name: "filter_presets", Annotations: readOnly("Saved Log filters"),
		Description: "The operator's saved Log filters (presets), by number and name, with what each selects. Relative times such as today-1@sunset-1h are worked out when the preset is used: give the preset's number or name to log_search or log_stats."},
		"read", s.toolPresets)
	mcpTool(s, srv, &mcp.Tool{Name: "log_search", Annotations: readOnly("Search the log"),
		Description: "Find messages in the log. Start from a saved preset (by number or name) and/or give filter fields; fields given override the preset's. Returns one row per message (no text: use log_get) and the filter that was applied, with its times worked out."},
		"read", s.toolSearch)
	mcpTool(s, srv, &mcp.Tool{Name: "log_get", Annotations: readOnly("Read a message"),
		Description: "One message in full: its fields, its text line by line (with the operator's corrections), how its station was identified, and stretches that look as if they were decoded in the wrong shift (letters and figures swapped)."},
		"read", s.toolGet)
	mcpTool(s, srv, &mcp.Tool{Name: "log_stats", Annotations: readOnly("Count messages"),
		Description: "Counts of the messages a filter selects (same filter as log_search), grouped by one or more of: station, navarea, b1, b2, freq, kind, rcv, day (UTC), hour (UTC). Each group gives the count and the first and last time received."},
		"read", s.toolStats)
	mcpTool(s, srv, &mcp.Tool{Name: "stations_find", Annotations: readOnly("Find stations"),
		Description: "Stations of the station table: by id, by text in the name, call sign or country, by NAVAREA, B1 letter or frequency. Gives each station's transmission times (UTC), distance and bearing from the receiver, how many messages of it are in the log and when the latest was received; with keywords, its identification keywords too."},
		"read", s.toolStations)
	mcpTool(s, srv, &mcp.Tool{Name: "schedule_at", Annotations: readOnly("Stations on the air"),
		Description: "Which stations are scheduled to be transmitting at a time (a NAVTEX transmission slot lasts 10 minutes), or, with hours, every transmission that starts in the hours after that time. Times as in resolve_time; default now."},
		"read", s.toolSchedule)
	mcpTool(s, srv, &mcp.Tool{Name: "status", Annotations: readOnly("Receiver status"),
		Description: "What the receiver is doing now: each decoding channel's state and input, signal quality and level, carrier offset, the newest message, how many messages the log holds and how many browsers are connected."},
		"read", s.toolStatus)
	mcpTool(s, srv, &mcp.Tool{Name: "receiver_info", Annotations: readOnly("About this receiver"),
		Description: "About this navtexd installation: version, receiving position and time zone, the operator's information for reports, the configured report order, and the span of the log."},
		"read", s.toolInfo)
	mcpTool(s, srv, &mcp.Tool{Name: "resolve_time", Annotations: readOnly("Work out a time"),
		Description: "What a date or time expression means now, in UTC and in the receiver's zone. UTC: yyyy-mm-dd or yyyy-mm-ddThh:mm. Receiver's zone: local:DATE or local:DATE@TIME, where DATE is yyyy-mm-dd, today or today-N (N up to 7) and TIME is hh:mm, sunrise or sunset with an offset such as sunset-1h or sunrise+90m. A date alone is the start of the day, or with end, its end."},
		"read", s.toolResolve)
	mcpTool(s, srv, &mcp.Tool{Name: "report_orders", Annotations: readOnly("Report orders"),
		Description: "The named orders a report can be sorted in (the operator's, and Standard), and which one the Report tab uses now."},
		"read", s.toolOrders)
	mcpTool(s, srv, &mcp.Tool{Name: "report_build", Annotations: readOnly("Build a report"),
		Description: "The reception report of the given messages, exactly as the Report tab makes it (NavtexDX layout: a summary table, then the messages in full). Give the message ids and, if wanted, a named order (report_orders). The text is plain, with CR LF line ends."},
		"read", s.toolReport)
}

// ---- filters ----

// filterIn is the filter of log_search and log_stats.
type filterIn struct {
	Preset    string `json:"preset,omitempty" jsonschema:"a saved filter, by number (1-10) or name (see filter_presets); the fields below override its settings"`
	From      string `json:"from,omitempty" jsonschema:"start: yyyy-mm-dd or yyyy-mm-ddThh:mm (UTC), or local:DATE[@TIME] in the receiver's zone, e.g. local:today-1@sunset-1h (see resolve_time)"`
	To        string `json:"to,omitempty" jsonschema:"end, in the same forms; a date alone includes the whole day"`
	Freq      string `json:"freq,omitempty" jsonschema:"frequencies in kHz, comma-separated: 518,490,4209.5"`
	Rcv       string `json:"rcv,omitempty" jsonschema:"decoding channels, comma-separated: 1,2"`
	NavArea   string `json:"navarea,omitempty" jsonschema:"NAVAREAs, comma-separated: 1,4"`
	B1        string `json:"b1,omitempty" jsonschema:"station letters, comma-separated: A,E"`
	B2        string `json:"b2,omitempty" jsonschema:"subject letters, comma-separated: A,B,L"`
	Serial    string `json:"serial,omitempty" jsonschema:"message number, two digits"`
	Kind      string `json:"kind,omitempty" jsonschema:"message, incomplete or fragment, comma-separated"`
	Text      string `json:"text,omitempty" jsonschema:"words that must be in the text (any letter case)"`
	Stations  []int  `json:"stations,omitempty" jsonschema:"only messages identified as these stations (ids from stations_find)"`
	MinKm     string `json:"min_km,omitempty" jsonschema:"only stations at least this far away (km)"`
	MaxKm     string `json:"max_km,omitempty" jsonschema:"only stations closer than this (km)"`
	Unid      *bool  `json:"unidentified,omitempty" jsonschema:"true: only messages whose station is not known"`
	OmitUnid  *bool  `json:"omit_unidentified,omitempty" jsonschema:"true: leave out messages whose station is not known"`
	Inverted  bool   `json:"inverted,omitempty" jsonschema:"true: only messages with lines decoded in inverted polarity (mark and space the other way round)"`
	NoPresetT bool   `json:"ignore_preset_times,omitempty" jsonschema:"true: use the preset's other settings but not its From and To"`
}

// presetValues is what the Log tab's filter sends for a preset (log.js params and stamp).
func presetValues(p *presets.Filter) url.Values {
	q := url.Values{}
	local := p.Zone == "local"
	stamp := func(e presets.End) string {
		if local {
			d := e.D
			if d == "" {
				d = e.Date
			}
			if d == "" {
				return ""
			}
			t := e.S
			if t == "" {
				t = e.Time
			}
			if t != "" {
				return localPrefix + d + "@" + t
			}
			return localPrefix + d
		}
		if e.Date == "" {
			return ""
		}
		if e.Time != "" {
			return e.Date + "T" + e.Time
		}
		return e.Date
	}
	set := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" {
			q.Set(k, v)
		}
	}
	set("from", stamp(p.From))
	set("to", stamp(p.To))
	set("freq", p.Freq)
	set("rcv", p.Rcv)
	set("navarea", p.Area)
	set("b1", p.B1)
	set("kind", p.Kind)
	set("text", p.Text)
	set("minkm", p.KMin)
	set("maxkm", p.KMax)
	if p.Unid {
		q.Set("unid", "1")
	}
	if p.Omit {
		q.Set("omitunid", "1")
	}
	if p.Inv {
		q.Set("inv", "1")
	}
	return q
}

func presetName(i int, p *presets.Filter) string {
	if p.Name != "" {
		return p.Name
	}
	return fmt.Sprintf("Preset %d", i+1)
}

// findPreset finds a preset by number (1-based) or name (any letter case).
func (s *Server) findPreset(v string) (int, *presets.Filter, error) {
	v = strings.TrimSpace(v)
	all := s.pre.All()
	if n, err := strconv.Atoi(strings.TrimPrefix(strings.ToLower(v), "preset ")); err == nil {
		if n < 1 || n > len(all) || all[n-1] == nil {
			return 0, nil, fmt.Errorf("preset %d is empty (see filter_presets)", n)
		}
		return n - 1, all[n-1], nil
	}
	for i, p := range all {
		if p != nil && strings.EqualFold(presetName(i, p), v) {
			return i, p, nil
		}
	}
	return 0, nil, fmt.Errorf("no preset is called %q (see filter_presets)", v)
}

// applied describes the filter that was used.
type applied struct {
	Preset    string            `json:"preset,omitempty"`
	Params    map[string]string `json:"params"`               // as the Log tab writes them
	FromUTC   string            `json:"from_utc,omitempty"`   // the start, worked out
	ToUTC     string            `json:"to_utc,omitempty"`     // the end (not included)
	FromLocal string            `json:"from_local,omitempty"` // the same in the receiver's zone
	ToLocal   string            `json:"to_local,omitempty"`
}

// mcpFilter turns a tool's filter into the store's.
func (s *Server) mcpFilter(in filterIn, now time.Time) (store.Filter, applied, error) {
	q := url.Values{}
	var ap applied
	if in.Preset != "" {
		i, p, err := s.findPreset(in.Preset)
		if err != nil {
			return store.Filter{}, ap, err
		}
		q = presetValues(p)
		ap.Preset = fmt.Sprintf("%d: %s", i+1, presetName(i, p))
		if in.NoPresetT {
			q.Del("from")
			q.Del("to")
		}
	}
	set := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" {
			q.Set(k, v)
		}
	}
	set("from", in.From)
	set("to", in.To)
	set("freq", in.Freq)
	set("rcv", in.Rcv)
	set("navarea", in.NavArea)
	set("b1", in.B1)
	set("kind", in.Kind)
	set("text", in.Text)
	set("minkm", in.MinKm)
	set("maxkm", in.MaxKm)
	if in.Unid != nil {
		q.Del("unid")
		if *in.Unid {
			q.Set("unid", "1")
		}
	}
	if in.OmitUnid != nil {
		q.Del("omitunid")
		if *in.OmitUnid {
			q.Set("omitunid", "1")
		}
	}
	if in.Inverted {
		q.Set("inv", "1")
	}
	f, err := logFilterZ(q, true, s.zone(), now)
	if err != nil {
		return f, ap, err
	}
	if v := strings.TrimSpace(in.B2); v != "" {
		f.B2s = map[string]bool{}
		for _, t := range strings.Split(v, ",") {
			if t = strings.ToUpper(strings.TrimSpace(t)); t != "" {
				f.B2s[t] = true
			}
		}
		q.Set("b2", v)
	}
	if v := strings.TrimSpace(in.Serial); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n < 100 {
			v = fmt.Sprintf("%02d", n)
		}
		f.Serial = v
		q.Set("serial", v)
	}
	if len(in.Stations) > 0 {
		f.StationIDs = map[int]bool{}
		var ids []string
		for _, n := range in.Stations {
			f.StationIDs[n] = true
			ids = append(ids, strconv.Itoa(n))
		}
		q.Set("stations", strings.Join(ids, ","))
	}
	ap.Params = map[string]string{}
	for k := range q {
		ap.Params[k] = q.Get(k)
	}
	ap.FromUTC, ap.ToUTC = utcText(f.From), utcText(f.To)
	ap.FromLocal, ap.ToLocal = s.localText(f.From), s.localText(f.To)
	return f, ap, nil
}

// ---- filter_presets ----

type presetOut struct {
	Number int               `json:"number"`
	Name   string            `json:"name"`
	Zone   string            `json:"zone"`               // utc or local: the zone of its times
	Params map[string]string `json:"params"`             // what it selects, as the Log tab writes it
	From   string            `json:"from_now,omitempty"` // its times, worked out now (UTC)
	To     string            `json:"to_now,omitempty"`
}

type presetsOut struct {
	Presets []presetOut `json:"presets"`
}

func (s *Server) toolPresets(ctx context.Context, tok mcpToken, in struct{}) (presetsOut, error) {
	var out presetsOut
	now := time.Now()
	for i, p := range s.pre.All() {
		if p == nil {
			continue
		}
		q := presetValues(p)
		o := presetOut{Number: i + 1, Name: presetName(i, p), Zone: p.Zone, Params: map[string]string{}}
		if o.Zone == "" {
			o.Zone = "utc"
		}
		for k := range q {
			o.Params[k] = q.Get(k)
		}
		if f, t, err := parseRange(q.Get("from"), q.Get("to"), s.zone(), now); err == nil {
			o.From, o.To = utcText(f), utcText(t)
		}
		out.Presets = append(out.Presets, o)
	}
	return out, nil
}

// ---- log_search ----

type searchIn struct {
	filterIn
	Order  string `json:"order,omitempty" jsonschema:"newest (default) or oldest first"`
	Limit  int    `json:"limit,omitempty" jsonschema:"rows to return, 1-100 (default 20)"`
	Offset int    `json:"offset,omitempty" jsonschema:"rows to skip (for the next page)"`
}

// rowOut is one message in a list.
type rowOut struct {
	ID        int64   `json:"id"`
	Received  string  `json:"received_utc"`
	FreqKHz   float64 `json:"freq_khz"`
	Rcv       int     `json:"rcv"` // decoding channel, 1 = the first
	B1        string  `json:"b1"`
	B2        string  `json:"b2"`
	Serial    string  `json:"serial"`
	NavArea   int     `json:"navarea"`
	Station   string  `json:"station"`
	StationID int     `json:"station_id"` // 0: not identified
	Km        float64 `json:"km,omitempty"`
	Kind      string  `json:"kind"`
	Quality   float64 `json:"quality"`
	Comment   string  `json:"comment,omitempty"`
	Lines     int     `json:"lines"`
	Inverted  int     `json:"inverted_lines,omitempty"` // lines decoded in inverted polarity
}

func row(r store.Record) rowOut {
	return rowOut{ID: r.ID, Received: utcText(r.Received), FreqKHz: store.KHz(r.Channel), Rcv: r.Rcv + 1, B1: r.B1, B2: r.B2, Serial: r.Serial,
		NavArea: r.NavArea, Station: r.Station, StationID: r.StationID, Km: math.Round(r.DistanceKm), Kind: r.Kind,
		Quality: math.Round(float64(r.Quality)), Comment: r.Comment, Lines: len(r.Lines), Inverted: r.InvertedLines()}
}

type searchOut struct {
	Total    int      `json:"total"` // messages the filter selects
	Offset   int      `json:"offset"`
	Returned int      `json:"returned"`
	Filter   applied  `json:"filter"`
	Records  []rowOut `json:"records"`
}

func (s *Server) toolSearch(ctx context.Context, tok mcpToken, in searchIn) (searchOut, error) {
	f, ap, err := s.mcpFilter(in.filterIn, time.Now())
	if err != nil {
		return searchOut{}, err
	}
	f.Newest = in.Order != "oldest"
	f.Limit = in.Limit
	if f.Limit <= 0 {
		f.Limit = 20
	}
	f.Limit = min(f.Limit, 100)
	f.Offset = max(in.Offset, 0)
	recs, total := s.st.Query(f)
	out := searchOut{Total: total, Offset: f.Offset, Returned: len(recs), Filter: ap, Records: make([]rowOut, len(recs))}
	for i, r := range recs {
		out.Records[i] = row(r)
	}
	return out, nil
}

// ---- log_get ----

type getIn struct {
	ID int64 `json:"id" jsonschema:"the message id (from log_search)"`
}

type reversalOut struct {
	Line  int    `json:"line"`  // 0-based
	Start int    `json:"start"` // byte offsets in the raw line
	End   int    `json:"end"`
	Raw   string `json:"raw"`  // as received
	Fixed string `json:"text"` // in the other shift
}

type candOut struct {
	StationID int     `json:"station_id"`
	Label     string  `json:"label"`
	Score     float64 `json:"score"`
	Chosen    bool    `json:"chosen,omitempty"`
}

type identOut struct {
	Method    string    `json:"method"`
	Reason    string    `json:"reason,omitempty"`
	Ambiguous bool      `json:"ambiguous,omitempty"`
	Keywords  []string  `json:"keywords_found,omitempty"`
	Cands     []candOut `json:"candidates,omitempty"`
	Differs   string    `json:"would_now_be,omitempty"` // the station that working it out again gives, when that is not the record's
}

type getOut struct {
	rowOut
	Version    int           `json:"version"` // changes with every edit
	EndUTC     string        `json:"end_utc"`
	ReceivedLc string        `json:"received_local"`
	Bearing    float64       `json:"bearing_deg,omitempty"`
	Manual     bool          `json:"set_by_operator"`         // B1 / NAVAREA set by the operator
	Text       string        `json:"text"`                    // the lines as shown, with the operator's revisions (each revised stretch in <angle brackets>)
	Raw        string        `json:"raw_text,omitempty"`      // the lines as received, when the operator revised some
	Corrected  string        `json:"autocorrected,omitempty"` // the body after word autocorrection
	Revisions  int           `json:"revisions"`
	InvLines   []int         `json:"inverted_line_numbers,omitempty"` // 0-based: lines decoded in inverted polarity
	Reversals  []reversalOut `json:"possible_shift_reversals,omitempty"`
	Ident      *identOut     `json:"identification,omitempty"`
}

func (s *Server) toolGet(ctx context.Context, tok mcpToken, in getIn) (getOut, error) {
	rec, ok := s.st.Get(in.ID)
	if !ok {
		return getOut{}, fmt.Errorf("there is no message %d in the log", in.ID)
	}
	out := getOut{rowOut: row(rec), Version: rec.Version, EndUTC: utcText(rec.End), ReceivedLc: s.localText(rec.Received), Bearing: math.Round(rec.BearingDeg),
		Manual: rec.Manual, Corrected: trimLines(rec.Corrected), Revisions: len(rec.Revs)}
	raw := make([]string, len(rec.Lines))
	for i, l := range rec.Lines {
		raw[i] = l.Text
		if l.Inv {
			out.InvLines = append(out.InvLines, i)
		}
	}
	if len(rec.Revs) > 0 {
		out.Text = strings.Join(rec.EffectiveLines(), "\n")
		out.Raw = strings.Join(raw, "\n")
	} else {
		out.Text = strings.Join(raw, "\n")
	}
	c, cfg := s.run.Corrector()
	for i, l := range rec.Lines {
		for _, v := range c.Reversals(l.Text, cfg) {
			out.Reversals = append(out.Reversals, reversalOut{Line: i, Start: v.Start, End: v.End, Raw: l.Text[v.Start:v.End], Fixed: v.Text})
		}
	}
	if w := s.cat.Explain(rec, true); w != nil {
		id := &identOut{Method: w.Method, Reason: w.Reason, Ambiguous: w.Ambiguous, Keywords: w.Keywords, Differs: w.Differs}
		for i, c := range w.Cands {
			if i == 5 {
				break
			}
			id.Cands = append(id.Cands, candOut{StationID: c.ID, Label: c.Label, Score: math.Round(c.Score*10) / 10, Chosen: c.Chosen})
		}
		out.Ident = id
	}
	return out, nil
}

// ---- log_stats ----

type statsIn struct {
	filterIn
	GroupBy []string `json:"group_by,omitempty" jsonschema:"any of: station, navarea, b1, b2, freq, kind, rcv, day, hour (default: station)"`
	Limit   int      `json:"limit,omitempty" jsonschema:"groups to return, the largest first (default 50, at most 500)"`
}

type groupOut struct {
	Key   map[string]string `json:"key"`
	Count int               `json:"count"`
	First string            `json:"first_utc"`
	Last  string            `json:"last_utc"`
}

type statsOut struct {
	Total  int        `json:"total"`
	Groups int        `json:"groups"` // how many groups there are (all of them; the list may be shorter)
	Filter applied    `json:"filter"`
	List   []groupOut `json:"list"`
}

var statKeys = map[string]func(r store.Record) string{
	"station": func(r store.Record) string {
		if r.StationID == 0 {
			return "UNID"
		}
		return fmt.Sprintf("%d %s", r.StationID, r.Station)
	},
	"navarea": func(r store.Record) string { return strconv.Itoa(r.NavArea) },
	"b1":      func(r store.Record) string { return r.B1 },
	"b2":      func(r store.Record) string { return r.B2 },
	"freq":    func(r store.Record) string { return strconv.FormatFloat(store.KHz(r.Channel), 'f', -1, 64) },
	"kind":    func(r store.Record) string { return r.Kind },
	"rcv":     func(r store.Record) string { return strconv.Itoa(r.Rcv + 1) },
	"day":     func(r store.Record) string { return r.Received.UTC().Format("2006-01-02") },
	"hour":    func(r store.Record) string { return r.Received.UTC().Format("15") },
}

func (s *Server) toolStats(ctx context.Context, tok mcpToken, in statsIn) (statsOut, error) {
	keys := in.GroupBy
	if len(keys) == 0 {
		keys = []string{"station"}
	}
	for i, k := range keys {
		keys[i] = strings.ToLower(strings.TrimSpace(k))
		if statKeys[keys[i]] == nil {
			return statsOut{}, fmt.Errorf("cannot group by %q (station, navarea, b1, b2, freq, kind, rcv, day, hour)", k)
		}
	}
	f, ap, err := s.mcpFilter(in.filterIn, time.Now())
	if err != nil {
		return statsOut{}, err
	}
	f.Limit, f.Offset = 0, 0
	recs, total := s.st.Query(f)
	type acc struct {
		key         []string
		n           int
		first, last time.Time
	}
	m := map[string]*acc{}
	for _, r := range recs {
		ks := make([]string, len(keys))
		for i, k := range keys {
			ks[i] = statKeys[k](r)
		}
		j := strings.Join(ks, "\x00")
		a := m[j]
		if a == nil {
			a = &acc{key: ks, first: r.Received, last: r.Received}
			m[j] = a
		}
		a.n++
		if r.Received.Before(a.first) {
			a.first = r.Received
		}
		if r.Received.After(a.last) {
			a.last = r.Received
		}
	}
	list := make([]*acc, 0, len(m))
	for _, a := range m {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return strings.Join(list[i].key, " ") < strings.Join(list[j].key, " ")
	})
	lim := in.Limit
	if lim <= 0 {
		lim = 50
	}
	lim = min(lim, 500, len(list))
	out := statsOut{Total: total, Groups: len(list), Filter: ap, List: make([]groupOut, lim)}
	for i, a := range list[:lim] {
		k := map[string]string{}
		for n, name := range keys {
			k[name] = a.key[n]
		}
		out.List[i] = groupOut{Key: k, Count: a.n, First: utcText(a.first), Last: utcText(a.last)}
	}
	return out, nil
}

// ---- stations_find ----

type stationsIn struct {
	ID       int     `json:"id,omitempty" jsonschema:"one station by its id"`
	Text     string  `json:"text,omitempty" jsonschema:"text in the name, call sign, country or country code (any letter case)"`
	NavArea  int     `json:"navarea,omitempty"`
	B1       string  `json:"b1,omitempty" jsonschema:"station letter"`
	Freq     float64 `json:"freq_khz,omitempty" jsonschema:"490, 518, 486, 424 or 4209.5"`
	Heard    bool    `json:"heard_only,omitempty" jsonschema:"true: only stations with messages in the log"`
	Keywords bool    `json:"keywords,omitempty" jsonschema:"true: include each station's identification keywords"`
	Limit    int     `json:"limit,omitempty" jsonschema:"at most this many (default 50)"`
}

type stationOut struct {
	ID       int      `json:"id"`
	NavArea  int      `json:"navarea"`
	FreqKHz  float64  `json:"freq_khz"`
	B1       string   `json:"b1"`
	Callsign string   `json:"callsign"`
	Name     string   `json:"name"`
	Country  string   `json:"country"`
	CC       string   `json:"cc"`
	Lat      float64  `json:"lat"`
	Lon      float64  `json:"lon"`
	Times    []string `json:"times_utc"`
	Km       float64  `json:"km,omitempty"`
	Brg      float64  `json:"bearing_deg,omitempty"`
	Heard    int      `json:"messages_in_log"`
	Last     string   `json:"last_heard_utc,omitempty"`
	GID      []string `json:"geo_keywords,omitempty"`
	UID      []string `json:"unique_keywords,omitempty"`
}

type stationsOut struct {
	Total    int          `json:"total"` // stations that match
	Stations []stationOut `json:"stations"`
}

func (s *Server) toolStations(ctx context.Context, tok mcpToken, in stationsIn) (stationsOut, error) {
	_, list := s.cat.Stations()
	heard := s.st.HeardByStation()
	op := s.run.Config().Operator
	q := strings.ToLower(strings.TrimSpace(in.Text))
	lim := in.Limit
	if lim <= 0 {
		lim = 50
	}
	var out stationsOut
	for i, x := range list {
		id := i + 1
		h := heard[id]
		switch {
		case in.ID != 0 && id != in.ID,
			in.NavArea != 0 && x.NavArea != in.NavArea,
			in.B1 != "" && !strings.EqualFold(x.ID, strings.TrimSpace(in.B1)),
			in.Freq != 0 && math.Abs(x.FreqKHz-in.Freq) > 0.05,
			in.Heard && h.N == 0,
			q != "" && !strings.Contains(strings.ToLower(x.Name+"\x00"+x.Callsign+"\x00"+x.Country+"\x00"+x.CountryCode), q):
			continue
		}
		out.Total++
		if len(out.Stations) >= lim {
			continue
		}
		m := stationMsgFor(id, x, &op.LatDeg, &op.LonDeg)
		o := stationOut{ID: id, NavArea: x.NavArea, FreqKHz: x.FreqKHz, B1: x.ID, Callsign: x.Callsign, Name: x.Name, Country: x.Country, CC: x.CountryCode,
			Lat: x.Lat, Lon: x.Lon, Km: m.Km, Brg: m.Brg, Heard: h.N, Last: utcText(h.Last)}
		for _, t := range x.Times {
			if t != "" {
				o.Times = append(o.Times, t)
			}
		}
		if in.Keywords {
			o.GID, o.UID = x.GID, x.UID
		}
		out.Stations = append(out.Stations, o)
	}
	if in.ID != 0 && out.Total == 0 {
		return out, fmt.Errorf("there is no station %d (the table has %d)", in.ID, len(list))
	}
	return out, nil
}

// ---- schedule_at ----

type scheduleIn struct {
	Time    string  `json:"time,omitempty" jsonschema:"when (see resolve_time); default now"`
	Hours   float64 `json:"hours,omitempty" jsonschema:"0 (default): the stations on the air at that time; more: every transmission starting in this many hours after it (at most 24)"`
	Freq    float64 `json:"freq_khz,omitempty" jsonschema:"only this frequency"`
	NavArea int     `json:"navarea,omitempty" jsonschema:"only this NAVAREA"`
}

type txOut struct {
	Start     string  `json:"start_utc"`
	StartLc   string  `json:"start_local"`
	StationID int     `json:"station_id"`
	Name      string  `json:"name"`
	B1        string  `json:"b1"`
	NavArea   int     `json:"navarea"`
	FreqKHz   float64 `json:"freq_khz"`
	Km        float64 `json:"km,omitempty"`
}

type scheduleOut struct {
	At    string  `json:"at_utc"`
	AtLc  string  `json:"at_local"`
	Until string  `json:"until_utc,omitempty"`
	List  []txOut `json:"transmissions"`
}

func (s *Server) toolSchedule(ctx context.Context, tok mcpToken, in scheduleIn) (scheduleOut, error) {
	at := time.Now()
	if v := strings.TrimSpace(in.Time); v != "" && v != "now" {
		t, err := parseWhen(v, false, s.zone(), time.Now())
		if err != nil {
			return scheduleOut{}, err
		}
		at = t
	}
	at = at.UTC()
	if in.Hours < 0 || in.Hours > 24 {
		return scheduleOut{}, errors.New("hours must be 0 to 24")
	}
	// on the air at t: a transmission began less than 10 minutes before (or at) t; with hours: began in [t, t+hours)
	lo, hi := at.Add(-10*time.Minute), at
	if in.Hours > 0 {
		lo, hi = at, at.Add(time.Duration(in.Hours*float64(time.Hour)))
	}
	out := scheduleOut{At: utcText(at), AtLc: s.localText(at)}
	if in.Hours > 0 {
		out.Until = utcText(hi)
	}
	_, list := s.cat.Stations()
	op := s.run.Config().Operator
	for i, x := range list {
		if in.Freq != 0 && math.Abs(x.FreqKHz-in.Freq) > 0.05 || in.NavArea != 0 && x.NavArea != in.NavArea {
			continue
		}
		for _, c := range x.Times {
			m, ok := stations.ParseClock(c)
			if !ok {
				continue
			}
			for d := lo.Truncate(24 * time.Hour); d.Before(hi); d = d.Add(24 * time.Hour) {
				t := d.Add(time.Duration(m) * time.Minute)
				inside := !t.Before(lo) && t.Before(hi)
				if in.Hours == 0 {
					inside = t.After(lo) && !t.After(hi)
				}
				if inside {
					o := txOut{Start: utcText(t), StartLc: s.localText(t), StationID: i + 1, Name: x.Name, B1: x.ID, NavArea: x.NavArea, FreqKHz: x.FreqKHz}
					o.Km = stationMsgFor(i+1, x, &op.LatDeg, &op.LonDeg).Km
					out.List = append(out.List, o)
				}
			}
		}
	}
	sort.SliceStable(out.List, func(a, b int) bool { return out.List[a].Start < out.List[b].Start })
	return out, nil
}

// ---- status ----

type chanOut struct {
	Channel   int     `json:"channel"` // 1 = the first
	Running   bool    `json:"running"`
	Info      string  `json:"info,omitempty"`
	Input     string  `json:"input,omitempty"`
	Error     string  `json:"error,omitempty"`
	Since     string  `json:"since_utc,omitempty"`
	Quality   float64 `json:"quality,omitempty"`    // signal quality now
	PeakDB    float64 `json:"peak_level,omitempty"` // input level, 0..1
	Carrier   bool    `json:"carrier_found"`
	OffsetHz  float64 `json:"carrier_offset_hz,omitempty"`
	Receiving bool    `json:"receiving_text"`
}

type statusOut struct {
	Now      string    `json:"now_utc"`
	NowLc    string    `json:"now_local"`
	Version  string    `json:"version"`
	Channels []chanOut `json:"channels"`
	Records  int       `json:"messages_in_log"`
	Newest   *rowOut   `json:"newest_message,omitempty"`
	Browsers int       `json:"browsers_connected"`
}

func (s *Server) toolStatus(ctx context.Context, tok mcpToken, in struct{}) (statusOut, error) {
	now := time.Now()
	out := statusOut{Now: utcText(now), NowLc: s.localText(now), Version: Version, Records: s.st.Count(), Browsers: s.hub.Clients()}
	s.mu.Lock()
	last := s.last
	s.mu.Unlock()
	for i := range config.Channels {
		st := s.run.State(i)
		if i > 0 && !st.Running && st.Error == "" && st.Info == "" {
			continue // a second channel that is not in use
		}
		c := chanOut{Channel: i + 1, Running: st.Running, Info: st.Info, Input: st.Format, Error: st.Error}
		if !st.Since.IsZero() {
			c.Since = utcText(st.Since)
		}
		if m := last[i]; m != nil && st.Running {
			c.Quality, c.PeakDB, c.Carrier, c.OffsetHz, c.Receiving = m.Quality, m.Peak, m.Have, m.Offset, m.Data
		}
		out.Channels = append(out.Channels, c)
	}
	if recs, _ := s.st.Query(store.Filter{Limit: 1, Newest: true}); len(recs) > 0 {
		r := row(recs[0])
		out.Newest = &r
	}
	return out, nil
}

// ---- receiver_info ----

type infoOut struct {
	Version     string  `json:"version"`
	Lat         float64 `json:"latitude_deg,omitempty"`
	Lon         float64 `json:"longitude_deg,omitempty"`
	Zone        string  `json:"time_zone"`
	SunTimes    bool    `json:"sunrise_sunset_available"`
	Info        string  `json:"operator_info,omitempty"` // for reception reports
	Comment     string  `json:"operating_comment,omitempty"`
	ReportOrder string  `json:"report_order"`
	Records     int     `json:"messages_in_log"`
	Oldest      string  `json:"oldest_utc,omitempty"`
	Newest      string  `json:"newest_utc,omitempty"`
	Stations    int     `json:"stations_in_table"`
	TableVer    string  `json:"station_table_version"`
}

func (s *Server) toolInfo(ctx context.Context, tok mcpToken, in struct{}) (infoOut, error) {
	cfg := s.run.Config()
	z := s.zone()
	ver, list := s.cat.Stations()
	out := infoOut{Version: Version, Lat: cfg.Operator.LatDeg, Lon: cfg.Operator.LonDeg, Zone: z.Loc.String(), SunTimes: z.HavePos,
		Info: strings.TrimSpace(cfg.Operator.Info), Comment: cfg.Operator.Comment, ReportOrder: s.orderName(cfg.Report.Sort),
		Records: s.st.Count(), Stations: len(list), TableVer: ver}
	if r, _ := s.st.Query(store.Filter{Limit: 1}); len(r) > 0 {
		out.Oldest = utcText(r[0].Received)
	}
	if r, _ := s.st.Query(store.Filter{Limit: 1, Newest: true}); len(r) > 0 {
		out.Newest = utcText(r[0].Received)
	}
	return out, nil
}

// ---- resolve_time ----

type resolveIn struct {
	Value string `json:"value" jsonschema:"the expression, e.g. local:today-1@sunset-1h, local:today, 2026-12-01T06:00, now"`
	End   bool   `json:"end,omitempty" jsonschema:"true: read it as the end of a range (a date alone then means the end of that day)"`
}

type resolveOut struct {
	UTC   string `json:"utc"`
	Local string `json:"local"`
	Zone  string `json:"zone"`
}

func (s *Server) toolResolve(ctx context.Context, tok mcpToken, in resolveIn) (resolveOut, error) {
	now := time.Now()
	t := now
	if v := strings.TrimSpace(in.Value); v != "now" {
		var err error
		if t, err = parseWhen(v, in.End, s.zone(), now); err != nil {
			return resolveOut{}, err
		}
		if t.IsZero() {
			return resolveOut{}, errors.New("give an expression (see the tool's description)")
		}
	}
	return resolveOut{UTC: utcText(t), Local: s.localText(t), Zone: s.zone().Loc.String()}, nil
}

// ---- report_orders and report_build ----

type orderOut struct {
	Name    string `json:"name"`
	Sort    string `json:"sort"`
	Current bool   `json:"current,omitempty"` // the order the Report tab uses now
}

type ordersOut struct {
	Orders []orderOut `json:"orders"`
}

// orderName is the name of the named order whose sort is spec ("custom" when none has it).
func (s *Server) orderName(spec string) string {
	norm := func(v string) string { return strings.ToLower(strings.Join(strings.Fields(v), "")) }
	if strings.TrimSpace(spec) == "" {
		spec = config.DefaultReportSort
	}
	for _, o := range append(append([]namedOrder{}, builtinOrders...), s.orders.all()...) {
		if norm(o.Sort) == norm(spec) {
			return o.Name
		}
	}
	return "custom (" + spec + ")"
}

func (s *Server) toolOrders(ctx context.Context, tok mcpToken, in struct{}) (ordersOut, error) {
	cur := s.orderName(s.run.Config().Report.Sort)
	var out ordersOut
	seen := map[string]bool{}
	for _, o := range append(append([]namedOrder{}, builtinOrders...), s.orders.all()...) {
		if seen[strings.ToLower(o.Name)] {
			continue
		}
		seen[strings.ToLower(o.Name)] = true
		out.Orders = append(out.Orders, orderOut{Name: o.Name, Sort: o.Sort, Current: o.Name == cur})
	}
	return out, nil
}

type reportIn struct {
	IDs      []int64 `json:"ids" jsonschema:"the messages, by id"`
	Order    string  `json:"order,omitempty" jsonschema:"a named order from report_orders (default: the one the Report tab uses)"`
	Info     string  `json:"operator_info,omitempty" jsonschema:"header, footer or omit (default): where to put the operator's personal information"`
	Comments *bool   `json:"comments,omitempty" jsonschema:"false: leave out the messages' comments (default: included)"`
}

type reportOut struct {
	Order    string  `json:"order"`
	Messages int     `json:"messages"`
	Missing  []int64 `json:"missing_ids,omitempty"` // ids that are not in the log
	Text     string  `json:"text"`
}

func (s *Server) toolReport(ctx context.Context, tok mcpToken, in reportIn) (reportOut, error) {
	if len(in.IDs) == 0 {
		return reportOut{}, errors.New("give the ids of the messages (from log_search)")
	}
	if len(in.IDs) > 2000 {
		return reportOut{}, errors.New("at most 2000 messages in one report")
	}
	spec := s.run.Config().Report.Sort
	name := s.orderName(spec)
	if o := strings.TrimSpace(in.Order); o != "" {
		found := false
		for _, x := range append(append([]namedOrder{}, builtinOrders...), s.orders.all()...) {
			if strings.EqualFold(x.Name, o) {
				spec, name, found = x.Sort, x.Name, true
				break
			}
		}
		if !found {
			return reportOut{}, fmt.Errorf("there is no report order called %q (see report_orders)", o)
		}
	}
	info := strings.ToLower(strings.TrimSpace(in.Info))
	if info != "header" && info != "footer" {
		info = "omit"
	}
	out := reportOut{Order: name}
	seen := map[int64]bool{}
	for _, id := range in.IDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		if _, ok := s.st.Get(id); ok {
			out.Messages++
		} else {
			out.Missing = append(out.Missing, id)
		}
	}
	slices.Sort(out.Missing)
	out.Text = s.reportTextFor(in.IDs, spec, info, in.Comments == nil || *in.Comments, true)
	return out, nil
}
