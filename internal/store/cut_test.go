package store

import (
	"testing"
	"time"
)

func TestCutAndUndo(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if s != nil {
			s.Close()
		}
	}() // (Windows cannot delete the folder of a database that is still open)
	t0 := time.Date(2026, 12, 13, 8, 23, 0, 0, time.UTC)
	other, _ := s.Add(Record{Received: t0.Add(-time.Hour), Kind: "message", B1: "A"})
	orig, _ := s.Add(Record{Received: t0, Kind: "message", B1: "C", B2: "E", Serial: "05", Comment: "ant",
		Lines: []Line{{Time: t0, Text: "ZCZC CE05"}, {Time: t0.Add(time.Minute), Text: "MOISIE ~UTC COASTAL WARNING"}, {Time: t0.Add(2 * time.Minute), Text: "NNNN"}}})
	if s.Count() != 2 {
		t.Fatalf("count %d", s.Count())
	}
	p1 := Record{Received: t0, Kind: "incomplete", B1: "C", B2: "E", Serial: "05", Comment: "ant", Lines: orig.Lines[:1]}
	p2 := Record{Received: t0.Add(time.Minute), Kind: "fragment", Comment: "ant", Lines: orig.Lines[1:]}
	if _, err := s.Cut(orig.ID, orig.Version+1, []Record{p1, p2}, "cut"); err != ErrConflict {
		t.Fatalf("a stale version must conflict: %v", err)
	}
	parts, err := s.Cut(orig.ID, orig.Version, []Record{p1, p2}, "cut 0x2")
	if err != nil || len(parts) != 2 || parts[0].ID <= orig.ID || parts[1].ID != parts[0].ID+1 {
		t.Fatalf("cut: %+v %v", parts, err)
	}
	if _, ok := s.Get(orig.ID); ok {
		t.Error("the original is still in the log")
	}
	if tr, n := s.Trash(Filter{}); n != 0 {
		t.Errorf("the original is in the trash: %v", tr)
	}
	if s.Count() != 3 {
		t.Errorf("count after cut %d", s.Count())
	}
	last, ok := s.LastDeletion()
	if !ok || last.Kind != "cut" || last.RecID != orig.ID || last.Count != 1 || last.Desc != "cut 0x2" {
		t.Fatalf("undo entry %+v", last)
	}
	// an edit of a part comes after the cut: undone first
	p := parts[1]
	p.B1 = "C"
	if _, err := s.UpdateUndoable(p, "B1 change"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.UndoAction(); err != nil {
		t.Fatal(err)
	}
	recs, removed, err := s.UndoAction()
	if err != nil || len(recs) != 1 || recs[0].ID != orig.ID || len(removed) != 2 || removed[0] != parts[0].ID {
		t.Fatalf("undo cut: %+v %v %v", recs, removed, err)
	}
	got, ok := s.Get(orig.ID)
	if !ok || got.Kind != "message" || len(got.Lines) != 3 || got.Comment != "ant" || got.Version <= orig.Version {
		t.Fatalf("original after undo: %+v %v", got, ok)
	}
	for _, id := range removed {
		if _, ok := s.Get(id); ok {
			t.Errorf("part %d still there", id)
		}
	}
	if s.Count() != 2 {
		t.Errorf("count after undo %d", s.Count())
	}
	if _, ok := s.LastDeletion(); ok {
		t.Error("something left to undo")
	}
	// a part deleted after the cut: undoing the cut still removes it from the trash
	parts, _ = s.Cut(orig.ID, got.Version, []Record{p1, p2}, "cut again")
	s.Delete(parts[0].ID)
	s.UndoAction() // the deletion
	s.Delete(parts[0].ID)
	if _, err := s.Undo(); err != nil { // the deletion again
		t.Fatal(err)
	}
	if _, err := s.Undo(); err != nil { // the cut
		t.Fatal(err)
	}
	if tr, n := s.Trash(Filter{}); n != 0 || s.Count() != 2 {
		t.Errorf("after undoing: trash %v, count %d", tr, s.Count())
	}
	_ = other
	// it all survives reopening
	s.Close()
	if s, err = Open(dir); err != nil {
		t.Fatal(err)
	}
	if s.Count() != 2 {
		t.Errorf("count after reopening %d", s.Count())
	}
}
