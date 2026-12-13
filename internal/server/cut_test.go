package server

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"navtex/internal/config"
	"navtex/internal/store"
)

// cutSample is the shape of record 0x497F: Moisie's forecast fading out, Santa Marta's coastal warning coming up in the
// middle of a line.
func cutSample() store.Record {
	t0 := time.Date(2026, 12, 13, 8, 23, 0, 590e6, time.UTC)
	at := func(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }
	lines := []store.Line{
		{Time: at(0), Quality: 44.09, Text: "ZCZC CE05"},
		{Time: at(1.7), Quality: 47.57, Text: "130650 UTC DEC 26"},
		{Time: at(4.8), Quality: 39.28, Text: "NAVTEX/2 FOR MOISIE VCF AT 3:00 AM AST SUN 13 DEC 2026."},
		{Time: at(88.3), Quality: 0, Text: "SW~AA~AA~WW~W~~~AQU~UAOPW ~ACQ~~P"},
		{Time: at(93.5), Quality: 3.67, Text: "QE D~CVM WGWY QIM~R ~UTC COASTAL WARNING"},
		{Time: at(99.8), Quality: 16.49, Text: "COLOMBIAN CARIBBEAN SEU/XSX"},
		{Time: at(99.8), Quality: 17.05, Text: ""},
		{Time: at(104.4), Quality: 21.63, Text: "COLM~~IU 340/26"},
		{Time: at(106.9), Quality: 17.61, Text: ",.353949)9)8:-) !943:-'5 :-48??3-,"},
		{Time: at(148.7), Quality: 6.23, Text: "NNNN"},
	}
	return store.Record{Channel: 518000, Rcv: 2, Received: t0, End: at(149.1), Kind: "message", B1: "C", B2: "E", Serial: "05",
		Comment: "hi-Z V-dipole", Lines: lines, Station: "HJW Santa Marta,CLM", StationID: 98, Manual: true, Picked: 98,
		Revs: []store.Revision{{Line: 8, Start: 16, End: 34, Old: "!943:-'5 :-48??3-,", New: "FORECAST CARIBBEAN"}, {Line: 4, Start: 0, End: 2, Old: "QE", New: "XX"}}}
}

func TestCutRecord(t *testing.T) {
	rec := cutSample()
	col := strings.Index(rec.Lines[4].Text, "~UTC")
	a, b, notes, err := cutRecord(rec, 4, col)
	if err != nil {
		t.Fatal(err)
	}
	if a.Kind != "incomplete" || a.B1 != "C" || a.B2 != "E" || a.Serial != "05" || len(a.Lines) != 5 || a.Lines[4].Text != "QE D~CVM WGWY QIM~R " {
		t.Errorf("part 1: %s %s%s%s %d lines, last %q", a.Kind, a.B1, a.B2, a.Serial, len(a.Lines), a.Lines[len(a.Lines)-1].Text)
	}
	if b.Kind != "fragment" || b.B1 != "" || b.Lines[0].Text != "~UTC COASTAL WARNING" || b.Lines[len(b.Lines)-1].Text != "NNNN" || len(b.Lines) != 6 {
		t.Errorf("part 2: %s %q %d lines", b.Kind, b.Lines[0].Text, len(b.Lines))
	}
	// times: part 2 starts 20 characters into the line (70 ms each); part 1 ends there
	want := rec.Lines[4].Time.Add(20 * charDur)
	if !b.Received.Equal(want) || !a.End.Equal(want) || !a.Received.Equal(rec.Received) || !b.End.Equal(rec.End) {
		t.Errorf("times: a %v-%v, b %v-%v (want the cut at %v)", a.Received, a.End, b.Received, b.End, want)
	}
	// the operator's choices are not carried over; the comment and the channel are
	if a.Manual || b.Picked != 0 || a.StationID != 0 || a.Comment != rec.Comment || b.Rcv != 2 || b.Channel != 518000 {
		t.Errorf("carried over: %+v / %+v", a, b)
	}
	// the revisions follow their lines: "QE" stays in part 1, the one on ",.3539..." moves to line 4 of part 2 (the blank line inside stays)
	if len(a.Revs) != 1 || a.Revs[0].Line != 4 || len(b.Revs) != 1 || b.Revs[0].Line != 4 || b.Revs[0].Start != 16 || len(notes) != 0 {
		t.Errorf("revisions: %+v / %+v %v", a.Revs, b.Revs, notes)
	}
	if b.Quality <= 0 || a.Quality <= b.Quality {
		t.Errorf("quality %v / %v", a.Quality, b.Quality)
	}

	// a cut through a revision drops it, and says so
	_, _, notes, err = cutRecord(rec, 4, 1)
	if err != nil || len(notes) != 1 || !strings.Contains(notes[0], "QE") {
		t.Errorf("through a revision: %v %v", notes, err)
	}
	// at the start of a line: whole lines go to each part; a part starting with ZCZC gets its own header
	rec.Lines[5].Text = "ZCZC CA12"
	a, b, _, _ = cutRecord(rec, 5, 0)
	if len(a.Lines) != 5 || b.Kind != "message" || b.B1 != "C" || b.B2 != "A" || b.Serial != "12" || !b.Received.Equal(rec.Lines[5].Time) {
		t.Errorf("at a ZCZC: %d lines / %s %s%s%s", len(a.Lines), b.Kind, b.B1, b.B2, b.Serial)
	}
	for _, c := range [][2]int{{0, 0}, {9, 4}, {-1, 0}, {4, 99}, {12, 0}} {
		if _, _, _, err := cutRecord(rec, c[0], c[1]); err == nil {
			t.Errorf("cut at %v accepted", c)
		}
	}
	// a fragment cut in two gives two fragments
	rec.Kind = "fragment"
	if a, b, _, _ := cutRecord(rec, 5, 0); a.Kind != "fragment" || a.B1 != "" || b.Kind != "message" {
		t.Errorf("fragment: %s / %s", a.Kind, b.Kind)
	}
}

func TestCutEndpointAndUndo(t *testing.T) {
	s, _, st, _ := setup(t, config.Default())
	ts := httptest.NewServer(s.handler(false))
	defer ts.Close()
	orig, err := st.Add(cutSample())
	if err != nil {
		t.Fatal(err)
	}
	before := st.Count()
	path := "/api/messages/" + strconv.FormatInt(orig.ID, 10) + "/cut"
	if code, _ := do(t, ts, "POST", path, map[string]any{"v": orig.Version + 1, "line": 4, "col": 20}, nil); code != 409 {
		t.Errorf("stale version: %d", code)
	}
	if code, _ := do(t, ts, "POST", path, map[string]any{"v": orig.Version, "line": 0, "col": 0}, nil); code != 400 {
		t.Errorf("cut at the very start: %d", code)
	}
	code, b := do(t, ts, "POST", path, map[string]any{"v": orig.Version, "line": 4, "col": 20}, nil)
	if code != 200 {
		t.Fatalf("cut: %d %v", code, b)
	}
	ids := b["ids"].([]any)
	p1, _ := st.Get(int64(ids[0].(float64)))
	p2, _ := st.Get(int64(ids[1].(float64)))
	if p1.Kind != "incomplete" || p2.Kind != "fragment" || p2.Station != "UNID" || st.Count() != before+1 {
		t.Errorf("parts: %s %s/%s %s/%s, count %d", p1.Kind, p1.Station, p1.IdentMethod, p2.Kind, p2.Station, st.Count())
	}
	if u := b["undo"].(map[string]any); u["kind"] != "cut" || u["hex"] != hexID(orig.ID) {
		t.Errorf("undo entry: %v", u)
	}
	code, b = do(t, ts, "POST", "/api/messages/undo", nil, nil)
	if code != 200 || b["kind"] != "cut" || len(b["removed"].([]any)) != 2 || len(b["ids"].([]any)) != 1 {
		t.Fatalf("undo: %d %v", code, b)
	}
	back, ok := st.Get(orig.ID)
	if !ok || back.Kind != "message" || len(back.Lines) != len(orig.Lines) || !back.Manual || back.Picked != 98 || st.Count() != before {
		t.Errorf("after undo: %+v, count %d", back, st.Count())
	}
}
