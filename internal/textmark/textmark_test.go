package textmark

import "testing"

func TestMarks(t *testing.T) {
	for _, l := range "DFGHJ" {
		m, ok := Figure(l)
		if !ok {
			t.Fatalf("no mark for %c", l)
		}
		if back, ok := LetterOf(m); !ok || back != l {
			t.Errorf("%c -> %c -> %c", l, m, back)
		}
		if !IsUnreadable(m) {
			t.Errorf("%c is not unreadable", m)
		}
	}
	if l, ok := LetterOf('£'); !ok || l != 'H' {
		t.Errorf("£ -> %c", l)
	}
	for _, r := range "ABZ09-/.,() ?:'=+@" {
		if IsUnreadable(r) {
			t.Errorf("%q counts as unreadable", r)
		}
	}
	if !IsUnreadable('~') || !IsUnreadable('*') || !IsUnreadableByte('$') || IsUnreadableByte('A') {
		t.Error("the unreadable marks")
	}
	if _, ok := Figure('A'); ok {
		t.Error("A has a figure")
	}
}
