package app

// The record pipeline: what happens to a message or fragment once the segmenter has finished it. The decoding goroutine
// of a channel only converts it (toStore) and queues it; one goroutine for all channels then identifies, corrects,
// filters and stores the records in the order they were finished, and hands them to the hooks. The decoding therefore
// never waits for the database: a long write (Identify again, Read again, an import over the whole log) holds the
// database's single write connection for a second or more, longer than a radio input can buffer its samples.

import (
	"fmt"
	"math"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"navtex/internal/config"
	"navtex/internal/gbcode"
	"navtex/internal/segment"
	"navtex/internal/store"
)

// intake is the queue of records waiting to be stored. Its goroutine runs only while there is work, so a stopped Runner
// leaves none behind.
type intake struct {
	mu      sync.Mutex
	q       []intakeItem
	busy    bool
	warned  bool
	process func(store.Record) // the work for each record (Runner.storeRecord)
	onPanic func(any, []byte)  // a record whose processing panicked: it is skipped, the queue goes on
}

// intakeItem is a record to store, or (done != nil) a mark that flush waits for.
type intakeItem struct {
	rec  store.Record
	done chan struct{}
}

// queueWarn is the length of the queue at which the System Log is told that storing falls behind (once per backlog).
const queueWarn = 200

// put adds an item and starts the goroutine if it is not running. It never waits.
func (in *intake) put(it intakeItem) (backlog int) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.q = append(in.q, it)
	if !in.busy {
		in.busy = true
		go in.run()
	}
	n := len(in.q)
	if n >= queueWarn && !in.warned {
		in.warned = true
		return n
	}
	return 0
}

func (in *intake) run() {
	for {
		in.mu.Lock()
		if len(in.q) == 0 {
			in.busy, in.warned = false, false
			in.q = nil
			in.mu.Unlock()
			return
		}
		it := in.q[0]
		in.q[0] = intakeItem{}
		in.q = in.q[1:]
		in.mu.Unlock()
		if it.done != nil {
			close(it.done)
			continue
		}
		in.one(it.rec)
	}
}

func (in *intake) one(rec store.Record) {
	defer func() {
		if v := recover(); v != nil && in.onPanic != nil {
			in.onPanic(v, debug.Stack())
		}
	}()
	in.process(rec)
}

// flush waits until every record queued before it has been dealt with.
func (in *intake) flush() {
	done := make(chan struct{})
	in.put(intakeItem{done: done})
	<-done
}

// queueRecord hands a converted record of channel c to the queue (called on the channel's decoding goroutine).
func (r *Runner) queueRecord(c *chain, rec store.Record) {
	if n := r.in.put(intakeItem{rec: rec}); n > 0 {
		r.logc(c.idx, "warn", fmt.Sprintf("storing records falls behind: %d are waiting for the database (a long database task is running?)", n))
	}
}

// storeRecord completes (identification), corrects, filters and stores one finished message or fragment, logging what
// happened, and hands it to the hooks and the channel comparison. It runs on the queue's goroutine. It reports whether
// the record was stored.
func (r *Runner) storeRecord(rec store.Record) bool {
	ch := rec.Rcv
	cfg := r.ChanConfig(ch)
	if r.Enrich != nil {
		r.Enrich(&rec)
	}
	notes := r.Correct(&rec)
	sc := cfg.Segment
	var known func(string) bool
	if rec.Kind == "fragment" && sc.MinFragmentWords > 0 && useVocab(sc.FragVocab, cfg.Channel.FrequencyHz) {
		known = r.corr.Known
	}
	if keep, n := fragmentKept(rec, sc, known); !keep {
		r.log("info", fmt.Sprintf("DATABASE: fragment not stored (%d word(s) of %d+ letters, %d needed).", n, sc.FragWordLetters, sc.MinFragmentWords))
		return false
	}
	head := strings.TrimSpace(rec.B1 + rec.B2 + rec.Serial)
	if head == "" {
		head = "???"
	}
	if r.Keep != nil && !r.Keep(rec) {
		r.log("info", fmt.Sprintf("DATABASE: %s %s/%s not stored (selective logging).", rec.Kind, head, rec.Station))
		return false
	}
	saved, err := r.st.Add(rec)
	if err != nil {
		r.log("error", "cannot store record: "+err.Error())
		return false
	}
	switch {
	case saved.Kind == "fragment":
		r.log("info", fmt.Sprintf("DATABASE: fragment stored (%d lines).", len(saved.Lines)))
	case saved.B1 == "":
		r.log("info", fmt.Sprintf("DATABASE: no valid ID-char for %s/%d, %s stored.", head, saved.NavArea, saved.Kind))
	case saved.StationID == 0:
		r.log("info", fmt.Sprintf("DATABASE: %s %s/UNID stored, station could not be identified.", saved.Kind, head))
	default:
		r.log("info", fmt.Sprintf("DATABASE: %s %s/%s stored (%s).", saved.Kind, head, saved.Station, saved.IdentMethod))
	}
	for i, n := range notes {
		if i == 12 {
			r.log("info", fmt.Sprintf("autocorrect: ... and %d more words", len(notes)-i))
			break
		}
		r.log("info", "autocorrect: "+n)
	}
	if r.h.Record != nil {
		r.h.Record(saved)
	}
	r.compareAdd(ch, saved)
	return true
}

// toStore converts a segmenter record. cfg is the configuration of the channel that received it: the record carries the
// operator's comment and the channel's own comment.
func toStore(r segment.Record, cfg config.Config, wallAt func(float64) time.Time) store.Record {
	comment := cfg.Operator.Comment
	if c := strings.TrimSpace(cfg.Channel.Comment); c != "" {
		if comment != "" {
			comment += "; "
		}
		comment += c
	}
	rec := store.Record{
		Channel:  int(math.Round(cfg.Channel.FrequencyHz)),
		Received: wallAt(r.StartS), End: wallAt(r.EndS),
		Kind: r.Kind.String(), B1: r.B1, B2: r.B2, Serial: r.Serial, StartFix: r.StartFix, Quality: store.F2(r.Quality), Comment: comment,
	}
	for _, l := range r.Lines {
		rec.Lines = append(rec.Lines, store.Line{Time: wallAt(l.StreamS), Quality: store.F2(l.Quality), Text: l.Text, Inv: l.Inv})
	}
	return rec
}

// chineseHz is the carrier of the national NAVTEX service of China.
const chineseHz = 486000

// Correct fills in the autocorrected text of a record (the raw lines are not touched). It returns what was corrected.
func (r *Runner) Correct(rec *store.Record) []string {
	// The national service of China (486 kHz only) sends GB 2312 characters as three letters each. Other channels are never
	// read that way: a test of "looks Chinese" took a Spanish forecast for it.
	if lines := rec.EffectiveLines(); rec.Channel == chineseHz {
		wrap := r.ChanConfig(rec.Rcv).Segment.MaxLineChars
		if wrap < 20 {
			wrap = 200
		}
		if text, ok := gbcode.DecodeChinese(lines, wrap); ok {
			rec.Corrected = strings.Join(text, "\n")
			return nil
		}
	}
	c, cfg := r.Corrector()
	body, notes := c.Body(rec.EffectiveLines(), cfg) // the operator's revisions count, the raw lines are not touched
	if f := rec.StartFix; f != "" {                  // the repaired start is shown like any repaired word
		if body == "" {
			body = strings.Join(rec.EffectiveLines(), "\n")
		}
		if strings.HasPrefix(body, f) {
			body = "[ZCZC]" + body[len(f):]
			notes = append(notes, f+" corrected to ZCZC")
		}
	}
	rec.Corrected = body
	return notes
}
