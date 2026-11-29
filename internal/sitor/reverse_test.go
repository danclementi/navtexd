package sitor

import "testing"

func TestReverse(t *testing.T) {
	// A=- S=' T=5 R=4 K=( H=£ N=, D=$ I=8 O=9
	if got := Reverse("ASTRAKHAN RADIO"); got != "-'54-(£-, 4-$89" {
		t.Errorf("forward: %q", got)
	}
	for _, s := range []string{"ASTRAKHAN RADIO", "NOAA 1234 WARNING", "WIND 25/30 KT"} {
		if back := Reverse(Reverse(s)); back != s {
			t.Errorf("Reverse twice: %q -> %q", s, back)
		}
	}
	if got := Reverse("-'54-"); got != "ASTRA" {
		t.Errorf("figures to letters: %q", got)
	}
	if got := Reverse("A B~\n"); got != "- ?~\n" {
		t.Errorf("unchanged characters: %q", got)
	}
}

// The marks the soft decoder prints on the 486 kHz channel for the letters that have no figure read back as those letters,
// and the letters F, G and J give the marks the other way round.
func TestReverseFigureMarks(t *testing.T) {
	if got := Reverse("$!&#;"); got != "DFGHJ" {
		t.Errorf("Reverse of the marks = %q, want DFGHJ", got)
	}
	if got := Reverse("DFGHJ"); got != "$!&£;" {
		t.Errorf("Reverse(DFGHJ) = %q, want $!&£;", got)
	}
	if got := Reverse("£"); got != "H" {
		t.Errorf("Reverse(£) = %q, want H (the older reading stays)", got)
	}
	if got := Reverse("-#"); got != "AH" { // A is '-' and H the mark: the "AH" that starts the digits and symbols of a Chinese message
		t.Errorf("Reverse(-#) = %q, want AH", got)
	}
}
