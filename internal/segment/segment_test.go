package segment

import (
	"fmt"
	"strings"
	"testing"
)

func run(t *testing.T, cfg Config, chunks ...string) []Record {
	t.Helper()
	var out []Record
	s := New(cfg, func(a, b float64) float64 { return 50 }, func(r Record) { out = append(out, r) })
	tm := 0.0
	for _, c := range chunks {
		tm += 1
		s.Feed(c, tm)
	}
	s.Flush(tm)
	return out
}

func TestMessagesAndFragments(t *testing.T) {
	cfg := DefaultConfig()
	recs := run(t, cfg,
		"garbage before the first message here\n",
		"\nZCZC EA78\n", "1. FIRST LINE\n", "2. SECOND ", "LINE NNNN\n",
		"tail text after nnnn that is long enough\n",
		"\nZCZC FE80\n", "cut short message\n", "\nZCZC FA97\n", "ok\n", "NNNN")
	var kinds []string
	for _, r := range recs {
		kinds = append(kinds, r.Kind.String())
	}
	if got := strings.Join(kinds, ","); got != "fragment,message,fragment,incomplete,message" {
		t.Fatalf("kinds = %s", got)
	}
	m := recs[1]
	if m.B1 != "E" || m.B2 != "A" || m.Serial != "78" {
		t.Errorf("header %q %q %q", m.B1, m.B2, m.Serial)
	}
	if m.Body() != "1. FIRST LINE\n2. SECOND LINE" {
		t.Errorf("body %q", m.Body())
	}
	if m.Lines[0].Text != "ZCZC EA78" || m.Lines[len(m.Lines)-1].Text != "NNNN" {
		t.Errorf("lines %v", m.Lines)
	}
	if recs[3].B1 != "F" || recs[3].Body() != "cut short message" {
		t.Errorf("incomplete: %+v", recs[3])
	}
	if recs[4].Kind != Message || recs[4].Body() != "ok" || recs[4].Quality != 50 {
		t.Errorf("last: %+v", recs[4])
	}
}

func TestShortFragmentsDropped(t *testing.T) {
	cfg := DefaultConfig()
	if r := run(t, cfg, "B~K\n"); len(r) != 0 {
		t.Errorf("short fragment kept: %v", r)
	}
	cfg.MinFragmentChars = 0
	if r := run(t, cfg, "B~K\n"); len(r) != 1 {
		t.Errorf("fragment lost with limit 0")
	}
}

func TestIdleClose(t *testing.T) {
	var out []Record
	s := New(DefaultConfig(), nil, func(r Record) { out = append(out, r) })
	s.Feed("ZCZC EA01\nhello\n", 10)
	s.Tick(50)
	if len(out) != 0 {
		t.Fatal("closed too early")
	}
	s.Tick(80)
	if len(out) != 1 || out[0].Kind != Incomplete {
		t.Fatalf("idle close: %+v", out)
	}
}

func TestLongLineBreaks(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MinFragmentChars = 0
	r := run(t, cfg, strings.Repeat("A", 450))
	if len(r) != 1 || len(r[0].Lines) != 3 || len(r[0].Lines[0].Text) != 200 {
		t.Errorf("lines: %d", len(r[0].Lines))
	}
}

func TestDamagedStarts(t *testing.T) {
	for _, c := range []struct{ line, tok string }{{"ZCZ~ EA78", "ZCZ~"}, {"CZC EA78", "CZC"}, {"~BR~ZCZ~ E~78", "ZCZ~"}, {"~C~C EA7~", "~C~C"}} {
		recs := run(t, DefaultConfig(), "some earlier noise text here ok\n", c.line+"\n", "BODY LINE ONE\n", "NNNN")
		if len(recs) != 2 || recs[1].Kind != Message || recs[1].StartFix != c.tok {
			t.Errorf("%q: %+v", c.line, recs)
			continue
		}
		if recs[1].Body() != "BODY LINE ONE" || recs[1].Serial == "" && !strings.Contains(c.line, "~78") && !strings.Contains(c.line, "7~") {
			t.Errorf("%q: body %q serial %q", c.line, recs[1].Body(), recs[1].Serial)
		}
	}
	// ordinary text is left alone
	for _, l := range []string{"ZCAB EA78", "SEE ATTACHED FIG AB12", "ABC DEFG HIJK 1234"} {
		for _, r := range run(t, DefaultConfig(), l+"\n", "more text of the fragment\n") {
			if r.Kind != Fragment {
				t.Errorf("%q became %v", l, r.Kind)
			}
		}
	}
}

func TestDamagedEnd(t *testing.T) {
	for _, end := range []string{"NN~N", "~NNN", "NNN*"} {
		recs := run(t, DefaultConfig(), "\nZCZC EA78\n", "BODY LINE\n", end+"\n", "\nZCZC FE80\n", "NEXT\n", "NNNN")
		if len(recs) != 2 || recs[0].Kind != Message || recs[0].Lines[len(recs[0].Lines)-1].Text != "NNNN" {
			t.Errorf("%q: got %d records, first kind %v", end, len(recs), recs[0].Kind)
		}
	}
	if damagedEnd([]rune("NNNN")) || damagedEnd([]rune("N~~N")) || damagedEnd([]rune("NAN~")) {
		t.Error("damagedEnd accepts too much")
	}
}

// The Chinese full-width NNNN (letters AIZ) ends a message even without the plain NNNN after it.
func TestFullWidthEnd(t *testing.T) {
	recs := run(t, DefaultConfig(),
		"\nZCZC FA57\n", "2611171449\n", "ABCDEF\n", "AIZAIZAIZAIZ\n", "\n", "\nZCZC FA53\n", "x\n", "cut short\n")
	if len(recs) != 2 || recs[0].Kind != Message || recs[1].Kind != Incomplete {
		t.Fatalf("records %+v", recs)
	}
}

// Lines decoded after a lock in inverted polarity are marked when most of the message was decoded so; a short inverted
// stretch inside a message decoded the right way round is a false lock on a weak signal and is not marked.
func TestInvertedLinesAreMarked(t *testing.T) {
	run := func(feed func(s *Segmenter)) []bool {
		var got []Record
		s := New(DefaultConfig(), nil, func(r Record) { got = append(got, r) })
		feed(s)
		if len(got) != 1 {
			t.Fatalf("%d records", len(got))
		}
		var inv []bool
		for _, l := range got[0].Lines {
			inv = append(inv, l.Inv)
		}
		return inv
	}
	// mostly inverted: the inverted lines are marked, a line that mixes both too
	inv := run(func(s *Segmenter) {
		s.Feed("ZCZC FA01\nFIRST ", 1)
		s.SetInverted(true)
		s.Feed("LINE\nSECOND LINE OF THE TEXT\nTHIRD LINE OF THE TEXT\nNNNN", 2)
	})
	if want := []bool{false, true, true, true, true}; fmt.Sprint(inv) != fmt.Sprint(want) {
		t.Errorf("mostly inverted: %v, want %v", inv, want)
	}
	// a short inverted stretch inside a normal message: nothing marked
	inv = run(func(s *Segmenter) {
		s.Feed("ZCZC FA01\nFIRST LINE OF THE TEXT\nSECOND ", 1)
		s.SetInverted(true)
		s.Feed("~X~\n", 2)
		s.SetInverted(false)
		s.Feed("FOURTH LINE OF THE TEXT\nNNNN", 3)
	})
	for i, v := range inv {
		if v {
			t.Errorf("line %d marked in a message decoded mostly the right way round: %v", i, inv)
		}
	}
}
