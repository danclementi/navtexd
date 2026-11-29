package softlock

import "testing"

// With UnshiftOnLine a line end returns to the letters shift: the digits of a Chinese header ("ZCZC AA26", the time group)
// come in the figures shift and the text lines after them are all letters. Without it the shift stays until a letters shift.
func TestCombinerUnshiftOnLine(t *testing.T) {
	code := func(r rune) Code {
		for _, x := range traffic {
			if x.letter == r {
				return x.code
			}
		}
		t.Fatalf("no code for %q", r)
		return 0
	}
	fig, cr, lf := controls[3].code, controls[0].code, controls[1].code
	for _, eol := range []bool{false, true} {
		c := newCombiner(eol)
		c.decode(fig)
		if ch, _ := c.decode(code('W')); ch != '2' {
			t.Errorf("eol=%v: W in the figures shift read %q, want 2 (the header digits must survive)", eol, ch)
		}
		c.decode(cr)
		c.decode(lf)
		want := '-'
		if eol {
			want = 'A'
		}
		if ch, _ := c.decode(code('A')); ch != want {
			t.Errorf("eol=%v: A after the line end read %q, want %q", eol, ch, want)
		}
	}
}

// With the marks on (the 486 kHz channel) the letters that have no figure are not lost in the figures shift: D, F, G, H and J
// print a mark that names the letter, so that reversing a stretch received in the wrong shift gives the letters back. Without
// the marks (every other channel) D, F, G and H are unreadable and J is the bell, as before.
func TestCombinerFigureMarks(t *testing.T) {
	code := func(r rune) Code {
		for _, x := range traffic {
			if x.letter == r {
				return x.code
			}
		}
		t.Fatalf("no code for %q", r)
		return 0
	}
	fig := controls[3].code
	want := map[rune]rune{'D': '$', 'F': '!', 'G': '&', 'H': '#', 'J': ';'}
	for _, marks := range []bool{false, true} {
		c := newCombiner(marks)
		c.decode(fig)
		for l, m := range want {
			ch, ok := c.decode(code(l))
			exp, expOK := '~', true
			if l == 'J' {
				exp = '\a'
			}
			if marks {
				exp = m
			}
			if ch != exp || ok != expOK {
				t.Errorf("marks=%v: %c in the figures shift read %q, want %q", marks, l, ch, exp)
			}
		}
		// the letters shift is untouched, and the figures that do exist stay what they were
		c.decode(fig) // the shift is still figures
		if ch, _ := c.decode(code('A')); ch != '-' {
			t.Errorf("marks=%v: A in the figures shift read %q", marks, ch)
		}
		c.decode(controls[2].code) // letters
		for l := range want {
			if ch, _ := c.decode(code(l)); ch != l {
				t.Errorf("marks=%v: %c in the letters shift read %q", marks, l, ch)
			}
		}
	}
	for l, m := range want {
		if back, ok := LetterOfMark(m); !ok || back != l {
			t.Errorf("LetterOfMark(%q) = %q, want %q", m, back, l)
		}
	}
}
