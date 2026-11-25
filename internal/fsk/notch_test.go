package fsk

import (
	"math"
	"math/cmplx"
	"testing"
)

// gainAt measures the notch's gain at baseband frequency f (a steady tone, after the filter has settled).
func gainAt(n *Notch, fs, f float64) float64 {
	N := 3 * len(n.taps)
	if N < 2000 {
		N = 2000
	}
	in := make([]complex128, N)
	for i := range in {
		s, c := math.Sincos(2 * math.Pi * f * float64(i) / fs)
		in[i] = complex(c, s)
	}
	out := n.Process(in)
	var p float64
	cnt := 0
	for _, v := range out[N-1000:] {
		p += real(v)*real(v) + imag(v)*imag(v)
		cnt++
	}
	return 10 * math.Log10(p/float64(cnt))
}

func TestNotchResponse(t *testing.T) {
	const fs = 4000.0
	for _, c := range []struct{ hz, w float64 }{{0, 40}, {-30, 20}, {85, 10}, {60, 40}} {
		n := NewNotch(fs)
		n.Set(c.hz, c.w)
		// stop band: at least 40 dB down (design 45) across the whole width
		for _, d := range []float64{-0.5, -0.25, 0, 0.25, 0.5} {
			if g := gainAt(n, fs, c.hz+d*c.w); g > -40 {
				t.Errorf("notch %.0f Hz width %.0f: gain at %+.2f of the width is %.1f dB, want <= -40", c.hz, c.w, d, g)
			}
		}
		// beyond the transition (one width away) the signal passes unchanged
		for _, d := range []float64{-3, -1.2, 1.2, 3} {
			if g := gainAt(n, fs, c.hz+d*c.w); math.Abs(g) > 0.15 {
				t.Errorf("notch %.0f Hz width %.0f: gain %.2f dB at %+.1f widths away, want 0", c.hz, c.w, g, d)
			}
		}
		t.Logf("notch %.0f Hz width %.0f: %d taps, delay %d samples (%.0f ms)", c.hz, c.w, len(n.taps), n.Delay(), 1000*float64(n.Delay())/fs)
	}
}

func TestNotchOffIsTransparent(t *testing.T) {
	n := NewNotch(4000)
	in := make([]complex128, 100)
	for i := range in {
		in[i] = complex(float64(i), -float64(i))
	}
	out := n.Process(in)
	for i := range in {
		if out[i] != in[i] {
			t.Fatal("an inactive notch must pass its input through unchanged")
		}
	}
	if n.Delay() != 0 {
		t.Error("an inactive notch has no delay")
	}
}

// Any split of the input into blocks gives the same output, and the output is the input delayed by Delay().
func TestNotchBlocksAndDelay(t *testing.T) {
	const fs = 4000.0
	in := make([]complex128, 6000)
	for i := range in {
		in[i] = cmplx.Rect(1, 0.37*float64(i)) + complex(math.Sin(float64(i)*0.01), 0)
	}
	run := func(block int) []complex128 {
		n := NewNotch(fs)
		n.Set(500, 40) // far from the signal: passes it
		var all []complex128
		for s := 0; s < len(in); s += block {
			all = append(all, n.Process(in[s:min(len(in), s+block)])...)
		}
		return all
	}
	a, b := run(1000), run(77)
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("block dependence at %d", i)
		}
	}
	n := NewNotch(fs)
	n.Set(500, 40)
	d := n.Delay()
	var worst float64
	for i := 2 * d; i < len(in); i++ {
		worst = math.Max(worst, cmplx.Abs(a[i]-in[i-d]))
	}
	if worst > 0.02 {
		t.Errorf("output differs from the delayed input by %.3f", worst)
	}
}

// Turning the notch on and off keeps the stream continuous in the sense that the history is current: the first output
// after switching on is made from real past samples, not zeros.
func TestNotchHistoryWhileOff(t *testing.T) {
	const fs = 4000.0
	n := NewNotch(fs)
	n.Set(0, 40)
	n.Set(0, 0)
	in := make([]complex128, 4000)
	for i := range in {
		in[i] = 1
	}
	n.Process(in)
	n.Set(300, 40)
	out := n.Process(in[:10])
	if cmplx.Abs(out[0]-1) > 0.05 {
		t.Errorf("first output after switching on is %v, want about 1 (history kept)", out[0])
	}
}
