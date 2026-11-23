package server

import (
	"sort"
	"testing"
	"time"

	"navtex/internal/store"
)

// A report is ordered by frequency, then by decoding channel, then by time.
func TestReportOrder(t *testing.T) {
	t0 := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	recs := []store.Record{
		{ID: 1, Channel: 490000, Rcv: 0, Received: at(1)},
		{ID: 2, Channel: 518000, Rcv: 2, Received: at(1)},
		{ID: 3, Channel: 518000, Rcv: 0, Received: at(9)},
		{ID: 4, Channel: 518000, Rcv: 1, Received: at(5)},
		{ID: 5, Channel: 518000, Rcv: 0, Received: at(3)},
		{ID: 6, Channel: 518000, Rcv: 2, Received: at(0)},
		{ID: 7, Channel: 4209500, Rcv: 1, Received: at(0)},
	}
	sort.SliceStable(recs, func(i, j int) bool { return reportLess(recs[i], recs[j]) })
	var got []int64
	for _, r := range recs {
		got = append(got, r.ID)
	}
	want := []int64{5, 3, 4, 6, 2, 1, 7}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
}
