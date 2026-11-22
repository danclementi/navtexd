package sitor

import (
	"strings"
	"testing"

	"navtex/internal/fsk"
)

// jisBytes converts text to the JIS bytes sent: ASCII CR/LF as they are, other characters as two bytes of row/cell.
func jisWordBits(code int) []float64 {
	var w []float64
	ones := 0
	for k := 0; k < 7; k++ {
		if code>>k&1 == 1 {
			w = append(w, 1)
			ones++
		} else {
			w = append(w, -1)
		}
	}
	c := 7 - ones
	for k := 2; k >= 0; k-- {
		if c>>k&1 == 1 {
			w = append(w, 1)
		} else {
			w = append(w, -1)
		}
	}
	return w
}

// jisStream builds the symbols of: phasing, then the codes in new slots (every other slot) each repeated five slots later.
func jisStream(codes []int, pol float64) []fsk.Symbol {
	var slots []int
	for i := 0; i < 60; i++ { // phasing: alternating 123 and 102
		slots = append(slots, []int{123, 102}[i%2])
	}
	start := len(slots)
	if start%2 == 0 {
		start++ // text in the odd slots
	}
	for len(slots) < start {
		slots = append(slots, 102)
	}
	n := start + 2*len(codes) + 12
	for len(slots) < n {
		slots = append(slots, 102)
	}
	// fill: slot start+2k carries code k and slot start+2k+5 repeats it; the other slots of the text hold the repeats
	for k, c := range codes {
		slots[start+2*k] = c
	}
	for k, c := range codes {
		slots[start+2*k+5] = c
	}
	// the repeat of code k lands in an even slot (start+2k+5 has the other parity), which holds no new code
	var syms []fsk.Symbol
	for _, c := range slots {
		for _, b := range jisWordBits(c) {
			syms = append(syms, fsk.Symbol{Soft: b * pol * 0.8})
		}
	}
	return syms
}

func jisCodes(bs []byte) []int {
	var out []int
	for _, b := range bs {
		out = append(out, 127-int(b))
	}
	return out
}

func TestJISDecoder(t *testing.T) {
	// ＺＣＺＣ　ＧＡ８７９ CR LF 日本 CR LF ＮＮＮＮ  (full-width alphanumerics are row 3, 0x23xx)
	var bs []byte
	for _, r := range "ZCZC GA879" {
		switch {
		case r == ' ':
			bs = append(bs, 0x21, 0x21)
		default:
			bs = append(bs, 0x23, byte(r))
		}
	}
	bs = append(bs, 13, 10, 0x46, 0x7c, 0x4b, 0x5c, 13, 10, 0x23, 'N', 0x23, 'N', 0x23, 'N', 0x23, 'N', 13, 10)
	for _, pol := range []float64{1, -1} {
		d := NewJISDecoder(DefaultConfig())
		var out strings.Builder
		for _, ev := range append(d.Process(jisStream(jisCodes(bs), pol)), d.Flush()...) {
			if ev.Kind == EvText {
				out.WriteString(ev.Text)
			}
		}
		want := "ZCZC GA879\n日本\nNNNN\n"
		if out.String() != want {
			t.Errorf("pol %+.0f: got %q, want %q", pol, out.String(), want)
		}
	}
}
