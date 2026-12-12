package server

import (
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
