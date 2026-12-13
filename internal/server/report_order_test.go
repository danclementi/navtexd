package server

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"navtex/internal/config"
	"navtex/internal/store"
)

func orderTestRecs() []store.Record {
	t0 := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	return []store.Record{
		{ID: 1, Channel: 490000, Rcv: 0, Received: at(1), NavArea: 1, B1: "E"},
		{ID: 2, Channel: 518000, Rcv: 2, Received: at(1), NavArea: 1, B1: "A"},
		{ID: 3, Channel: 518000, Rcv: 0, Received: at(9), NavArea: 3, B1: "?"},
		{ID: 4, Channel: 518000, Rcv: 1, Received: at(5), NavArea: 0, B1: "E"},
		{ID: 5, Channel: 518000, Rcv: 0, Received: at(3), NavArea: 1, B1: "A"},
		{ID: 6, Channel: 518000, Rcv: 2, Received: at(0), NavArea: 3, B1: ""},
		{ID: 7, Channel: 4209500, Rcv: 1, Received: at(0), NavArea: 1, B1: "E"},
	}
}

func orderOf(t *testing.T, spec string) (reportSorted, string) {
	t.Helper()
	levels, err := config.ParseReportSort(spec)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	r := sortReport(orderTestRecs(), levels, s.reportKey)
	var b strings.Builder
	for i, rec := range r.recs {
		if i > 0 {
			switch r.sep(i) {
			case "heading":
				b.WriteString(" | ")
			case "blank":
				b.WriteString(" / ")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString(string(rune('0' + rec.ID)))
	}
	return r, b.String()
}

// The default order is the one reports always had: by frequency (a heading each), by decoding channel (a blank line
// between them), by time.
func TestReportOrder(t *testing.T) {
	for _, c := range []struct{ spec, want, says string }{
		{"", "5 3 / 4 / 6 2 | 1 | 7", "Frequency › Channel › Date/Time"},
		{"none", "6 7 1 2 5 4 3", "Date/Time"},
		{"navarea:heading,b1:blank", "2 5 / 7 1 | 6 3 | 4", "NAVAREA › B1"},
		{"b1:blank", "2 5 / 7 1 4 / 6 3", "B1"},
		// a change at a higher level starts the groups below it too: the strongest separator of those levels counts
		{"frequency:none,channel:heading", "5 3 | 4 | 6 2 | 1 | 7", "Frequency › Channel"},
		{"channel:blank", "1 5 3 / 7 4 / 6 2", "Channel"},
	} {
		r, got := orderOf(t, c.spec)
		if got != c.want {
			t.Errorf("%q: %s, want %s", c.spec, got, c.want)
		}
		if r.describe() != c.says {
			t.Errorf("%q: described as %q", c.spec, r.describe())
		}
	}
}

func TestReportOrderByComment(t *testing.T) {
	recs := orderTestRecs()
	recs[0].Comment = "beta"
	recs[3].Comment = "Alpha"
	recs[5].Comment = "alpha "
	levels, _ := config.ParseReportSort("comment:blank")
	r := sortReport(recs, levels, (&Server{}).reportKey)
	var got []int64
	for _, rec := range r.recs {
		got = append(got, rec.ID)
	}
	// alpha (case and spaces ignored: 6 before 4 in time), beta, then the records without a comment in time order
	if fmt.Sprint(got) != "[6 4 1 7 2 5 3]" {
		t.Errorf("by comment: %v", got)
	}
	if r.sep(1) != "none" || r.sep(2) != "blank" || r.sep(3) != "blank" || r.describe() != "Comment" {
		t.Errorf("separators %s %s %s, %q", r.sep(1), r.sep(2), r.sep(3), r.describe())
	}
}

func TestReportOrderPresets(t *testing.T) {
	s, _, _, dir := setup(t, config.Default())
	ts := httptest.NewServer(s.handler(false))
	defer ts.Close()
	code, b := do(t, ts, "GET", "/api/report/orders", nil, nil)
	if code != 200 || b["current"] != config.DefaultReportSort || len(b["saved"].([]any)) != 0 {
		t.Fatalf("list: %d %v", code, b)
	}
	if code, b := do(t, ts, "PUT", "/api/report/orders", map[string]any{"name": "  By   station ", "sort": "station:heading,time:none"}, nil); code != 200 || len(b["saved"].([]any)) != 1 {
		t.Fatalf("save: %d %v", code, b)
	}
	if code, b := do(t, ts, "PUT", "/api/report/orders", map[string]any{"name": "by STATION", "sort": "Station:Blank"}, nil); code != 200 {
		t.Fatalf("replace: %d %v", code, b)
	} else if x := b["saved"].([]any); len(x) != 1 || x[0].(map[string]any)["sort"] != "station:blank" || x[0].(map[string]any)["name"] != "by STATION" {
		t.Errorf("after replacing: %v", x)
	}
	for _, bad := range []map[string]any{{"name": "standard", "sort": "time"}, {"name": "x", "sort": "time:bogus"}, {"name": " ", "sort": "time"}} {
		if code, _ := do(t, ts, "PUT", "/api/report/orders", bad, nil); code != 400 {
			t.Errorf("%v accepted: %d", bad, code)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, reportOrdersFile)); err != nil || !strings.Contains(string(b), "by STATION") {
		t.Errorf("file: %s %v", b, err)
	}
	// kept across a restart
	if o := openReportOrders(dir); len(o.all()) != 1 {
		t.Errorf("reloaded: %v", o.all())
	}
	if code, b := do(t, ts, "POST", "/api/report/orders/delete", map[string]any{"name": "By station"}, nil); code != 200 || len(b["saved"].([]any)) != 0 {
		t.Errorf("delete: %d %v", code, b)
	}
	if code, _ := do(t, ts, "POST", "/api/report/orders/delete", map[string]any{"name": "Standard"}, nil); code != 404 {
		t.Errorf("deleting the built-in: %d", code)
	}
}
