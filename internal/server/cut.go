package server

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"navtex/internal/navtex"
	"navtex/internal/store"
)

// Cutting a record in two (SERVER_DESIGN §63): two transmissions that ran together in one record (one fading out as
// another came up) are separated at a point the operator chooses in the received text. Each part is then read as if it
// had been received that way: its kind from its own start and end, its header from its own ZCZC line, identified and
// autocorrected afresh. The record is replaced by the parts as one action that Undo takes back.

// charDur is the time NAVTEX takes for one character (7 bits at 100 baud).
const charDur = 70 * time.Millisecond

// cutRecord splits rec before character col (counted in characters, not bytes) of received line line. The parts carry
// the channel, decoding channel and comment of rec; identification and correction are left to the caller. notes says
// what could not be kept (a revision that the cut goes through).
func cutRecord(rec store.Record, line, col int) (a, b store.Record, notes []string, err error) {
	if line < 0 || line >= len(rec.Lines) {
		return a, b, nil, errors.New("the cut is outside the text")
	}
	text := rec.Lines[line].Text
	if col < 0 || col > utf8.RuneCountInString(text) {
		return a, b, nil, errors.New("the cut is outside the line")
	}
	cb := len(string([]rune(text)[:col])) // the cut in bytes (revisions count in bytes)
	at := rec.Lines[line].Time.Add(time.Duration(col) * charDur)
	if line+1 < len(rec.Lines) && at.After(rec.Lines[line+1].Time) {
		at = rec.Lines[line+1].Time
	}
	if rec.End.After(rec.Received) && at.After(rec.End) {
		at = rec.End
	}
	// the lines of each part, and where each came from (line of rec, and the byte offset its text starts at in that line)
	type src struct{ l, off int }
	var la, lb []store.Line
	var sa, sb []src
	for i, l := range rec.Lines {
		switch {
		case i < line:
			la, sa = append(la, l), append(sa, src{i, 0})
		case i > line:
			lb, sb = append(lb, l), append(sb, src{i, 0})
		default:
			if cb > 0 {
				la, sa = append(la, store.Line{Time: l.Time, Quality: l.Quality, Text: text[:cb], Inv: l.Inv}), append(sa, src{i, 0})
			}
			if cb < len(text) {
				lb, sb = append(lb, store.Line{Time: at, Quality: l.Quality, Text: text[cb:], Inv: l.Inv}), append(sb, src{i, cb})
			}
		}
	}
	blank := func(l store.Line) bool { return strings.TrimSpace(l.Text) == "" }
	for len(la) > 0 && blank(la[len(la)-1]) {
		la, sa = la[:len(la)-1], sa[:len(sa)-1]
	}
	for len(lb) > 0 && blank(lb[0]) {
		lb, sb = lb[1:], sb[1:]
	}
	for len(lb) > 0 && blank(lb[len(lb)-1]) {
		lb, sb = lb[:len(lb)-1], sb[:len(sb)-1]
	}
	if len(la) == 0 {
		return a, b, nil, errors.New("there is no text before the cut")
	}
	if len(lb) == 0 {
		return a, b, nil, errors.New("there is no text after the cut")
	}
	mk := func(lines []store.Line, from []src, first bool) store.Record {
		p := store.Record{Channel: rec.Channel, Rcv: rec.Rcv, Comment: rec.Comment, Lines: lines, Received: lines[0].Time, End: rec.End}
		if first {
			p.End = at
		}
		ended := strings.TrimSpace(lines[len(lines)-1].Text) == "NNNN"
		started := false
		switch {
		case first && rec.Kind != "fragment":
			started = true
			p.B1, p.B2, p.Serial, p.StartFix = rec.B1, rec.B2, rec.Serial, rec.StartFix
		case !first && strings.HasPrefix(strings.TrimSpace(lines[0].Text), "ZCZC"):
			started = true
			p.B1, p.B2, p.Serial, _ = navtex.SplitHeader(strings.TrimPrefix(strings.TrimSpace(lines[0].Text), "ZCZC"))
		}
		switch {
		case !started:
			p.Kind = "fragment"
		case ended:
			p.Kind = "message"
		default:
			p.Kind = "incomplete"
		}
		var qs, n float64 // the quality of the part: its lines' quality, weighted by their visible characters
		for _, l := range lines {
			w := float64(len(strings.ReplaceAll(l.Text, " ", "")))
			qs, n = qs+float64(l.Quality)*w, n+w
		}
		if n > 0 {
			p.Quality = store.F2(qs / n)
		}
		// the operator's revisions go with their line; one that the cut goes through cannot be kept
		for _, v := range rec.Revs {
			for k, s := range from {
				if s.l != v.Line {
					continue
				}
				end := s.off + len(lines[k].Text)
				if v.Start >= s.off && v.End <= end {
					w := v
					w.Line, w.Start, w.End = k, v.Start-s.off, v.End-s.off
					p.Revs = append(p.Revs, w)
				}
			}
		}
		return p
	}
	a, b = mk(la, sa, true), mk(lb, sb, false)
	for _, v := range rec.Revs {
		if v.Line == line && v.Start < cb && v.End > cb {
			notes = append(notes, fmt.Sprintf("the replacement of %q by %q was dropped (the cut goes through it)", v.Old, v.New))
		}
	}
	return a, b, notes, nil
}

// cutMessage answers POST /api/messages/{id}/cut {v, line, col}: the record is cut before character col of line, and the
// two new records replace it (Undo puts it back).
func (s *Server) cutMessage(w http.ResponseWriter, r *http.Request, id Identity) {
	n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var body struct {
		V    int `json:"v"`
		Line int `json:"line"`
		Col  int `json:"col"`
	}
	if err := readBody(r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	rec, ok := s.st.Get(n)
	if !ok {
		fail(w, 404, errors.New("no such record"))
		return
	}
	if body.V != 0 && body.V != rec.Version {
		fail(w, 409, errors.New("the record has changed since it was shown; look at it again"))
		return
	}
	a, b, notes, err := cutRecord(rec, body.Line, body.Col)
	if err != nil {
		fail(w, 400, err)
		return
	}
	parts := []store.Record{a, b}
	for i := range parts {
		s.cat.Enrich(&parts[i]) // identified and corrected as a new record
		s.run.Correct(&parts[i])
	}
	got, err := s.st.Cut(rec.ID, rec.Version, parts, "cut")
	switch {
	case errors.Is(err, store.ErrConflict):
		fail(w, 409, errors.New("the record has changed since it was shown; look at it again"))
		return
	case errors.Is(err, store.ErrNotFound):
		fail(w, 404, errors.New("no such record"))
		return
	case err != nil:
		fail(w, 500, err)
		return
	}
	desc := func(p store.Record) string {
		head := strings.TrimSpace(p.B1 + p.B2 + p.Serial)
		if head == "" {
			head = "???"
		}
		return fmt.Sprintf("%s (%s %s/%s)", hexID(p.ID), p.Kind, head, p.Station)
	}
	msg := fmt.Sprintf("record %s cut in two: %s and %s", hexID(rec.ID), desc(got[0]), desc(got[1]))
	if len(notes) > 0 {
		msg += "; " + strings.Join(notes, "; ")
	}
	s.run.Log("info", msg)
	s.hub.Publish("record", recordMsg{Action: "delete", ID: rec.ID}, false, false)
	for _, p := range got {
		s.publishRecord("new", p)
	}
	writeJSON(w, 200, map[string]any{"ids": []int64{got[0].ID, got[1].ID}, "notes": notes, "undo": s.undoState()})
}
