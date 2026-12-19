package store

import (
	"testing"
	"time"
)

func TestInvertedFilter(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mk := func(min int, inv bool) int64 {
		r, err := s.Add(Record{Received: at.Add(time.Duration(min) * time.Minute), End: at.Add(time.Duration(min+1) * time.Minute), Channel: 518000, Kind: "message",
			Lines: []Line{{Time: at, Text: "ZCZC FA01"}, {Time: at, Text: "TEXT", Inv: inv}, {Time: at, Text: "NNNN"}}})
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	mk(1, false)
	b := mk(2, true)
	mk(3, false)
	recs, total := s.Query(Filter{Inverted: true})
	if total != 1 || len(recs) != 1 || recs[0].ID != b || recs[0].InvertedLines() != 1 {
		t.Fatalf("total %d, %+v", total, recs)
	}
	if got, _ := s.Get(b); !got.Lines[1].Inv || got.Lines[0].Inv {
		t.Errorf("the flags were not kept: %+v", got.Lines)
	}
	if (Filter{Inverted: true}).match(&recs[0]) != true {
		t.Error("match")
	}
}
