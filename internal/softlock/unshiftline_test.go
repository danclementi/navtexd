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
		c := newCombiner(eol, false)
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

// The letters that have no figure are not lost in the figures shift, on every channel (with and without the Chinese line
// rule): D, F, G, H and J print a mark that names the letter, so that reversing a stretch received in the wrong shift gives
// the letters back.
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
	for _, eol := range []bool{false, true} {
		for l, m := range want {
			c := newCombiner(eol, false)
			c.decode(fig)
			if ch, ok := c.decode(code(l)); ch != m || !ok {
				t.Errorf("eol=%v: %c in the figures shift read %q, want %q", eol, l, ch, m)
			}
			// a second mark in the same figures run is text in the wrong shift: it and what follows are letters
			if ch, _ := c.decode(code(l)); ch != l {
				t.Errorf("eol=%v: a second %c in the figures shift read %q, want the letter", eol, l, ch)
			}
			if ch, _ := c.decode(code('A')); ch != 'A' {
				t.Errorf("eol=%v: A after two marks read %q", eol, ch)
			}
		}
		c := newCombiner(eol, false)
		// the letters shift is untouched, and the figures that do exist stay what they were
		c.decode(fig) // the shift is still figures
		if ch, _ := c.decode(code('A')); ch != '-' {
			t.Errorf("eol=%v: A in the figures shift read %q", eol, ch)
		}
		c.decode(controls[2].code) // letters
		for l := range want {
			if ch, _ := c.decode(code(l)); ch != l {
				t.Errorf("eol=%v: %c in the letters shift read %q", eol, l, ch)
			}
		}
	}
}

// Two unreadable characters in a row (a fade) return to the letters shift: the LTRS that ended a number may have been
// lost with them. One unreadable character does not, so a number with one bad figure stays in figures. KeepShift (the
// reference decoder) keeps the shift.
func TestCombinerFadeUnshift(t *testing.T) {
	soft := func(c Code) *[7]float64 {
		var s [7]float64
		for i := range s {
			if c&(1<<(6-i)) != 0 { // (soft[0] is the first bit, the top bit of the code)
				s[i] = 1
			} else {
				s[i] = -1
			}
		}
		return &s
	}
	var bad [7]float64 // all zero: weight 0, unreadable
	letterCode := func(r rune) Code {
		for _, x := range traffic {
			if x.letter == r {
				return x.code
			}
		}
		t.Fatalf("no code for %q", r)
		return 0
	}
	a := soft(letterCode('A'))
	for _, tc := range []struct {
		bads int
		keep bool
		want rune
	}{{1, false, '-'}, {2, false, 'A'}, {3, false, 'A'}, {2, true, '-'}} {
		c := newCombiner(false, tc.keep)
		c.combine(soft(controls[3].code), soft(controls[3].code)) // figures
		for range tc.bads {
			if ch, _ := c.combine(&bad, &bad); ch != '~' {
				t.Fatalf("the unreadable pair read %q", ch)
			}
		}
		if ch, _ := c.combine(a, a); ch != tc.want {
			t.Errorf("%d unreadable (keep %v), then A read %q, want %q", tc.bads, tc.keep, ch, tc.want)
		}
	}
}
