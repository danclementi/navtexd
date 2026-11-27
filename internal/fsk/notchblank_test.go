package fsk

import (
	"math"
	"math/cmplx"
	"math/rand"
	"testing"
)

// tonePower is the power of x at frequency hz (a single DFT bin over the whole of x).
func tonePower(x []complex128, fs, hz float64) float64 {
	var s complex128
	for n, v := range x {
		s += v * cmplx.Exp(complex(0, -2*math.Pi*hz*float64(n)/fs))
	}
	return real(s)*real(s)/float64(len(x)*len(x)) + imag(s)*imag(s)/float64(len(x)*len(x))
}

// bandPower is the mean periodogram of x over a few bins around hz (the signal's power density there).
func bandPower(x []complex128, fs, hz float64) float64 {
	var s float64
	for d := -8.0; d <= 8; d += 2 {
		s += tonePower(x, fs, hz+d) * float64(len(x))
	}
	return s / 9
}

// A noise impulse reaches the output of the notch with a long opposite low-pass tail, so blanking the notched signal
// puts back what the notch took out. Blanking the raw signal at the places found on the notched one keeps the notch
// deep. Noise only, as seen on a quiet channel, two impulses a second.
func TestBlankerDoesNotFillTheNotch(t *testing.T) {
	const fs, centre = 4000.0, 60.0
	rng := rand.New(rand.NewSource(3))
	n := int(40 * fs)
	x := make([]complex128, n)
	for i := range x {
		x[i] = complex(rng.NormFloat64(), rng.NormFloat64())
	}
	for k := 1; k < 80; k++ {
		x[int(float64(k)*0.5*fs)] += 60
	}
	cfg := DefaultReceiverConfig(fs)
	run := func(old bool) []complex128 {
		var out []complex128
		if old { // blanker after the notch
			nt, bl := NewNotch(fs), NewBlanker(fs, cfg.BlankK)
			nt.Set(centre, 40)
			for i := 0; i < n; i += 1000 {
				out = append(out, bl.Process(nt.Process(x[i:i+1000]))...)
			}
			return out
		}
		r := NewReceiver(cfg)
		r.SetNotch(centre, 40)
		for i := 0; i < n; i += 1000 {
			out = append(out, r.front(x[i:i+1000])...)
		}
		return out
	}
	depth := func(y []complex128) float64 {
		y = y[int(5*fs):int(35*fs)]
		return 10 * math.Log10(bandPower(y, fs, 300)/bandPower(y, fs, centre))
	}
	old, now := depth(run(true)), depth(run(false))
	t.Logf("notch depth in the noise: %.1f dB with the blanker after the notch, %.1f dB now", old, now)
	if old > now-10 {
		t.Errorf("expected the old order to fill the notch in (%.1f dB against %.1f dB)", old, now)
	}
	if now < 35 {
		t.Errorf("the notch is only %.1f dB deep with impulses present", now)
	}
}

// With the notch off, the blanker works on the raw signal exactly as before; with it on, the stream is as long and
// the blanked samples are in the same places.
func TestFrontWithoutNotchIsTheBlanker(t *testing.T) {
	const fs = 4000.0
	rng := rand.New(rand.NewSource(4))
	x := make([]complex128, int(10*fs))
	for i := range x {
		x[i] = complex(rng.NormFloat64(), rng.NormFloat64())
	}
	for k := 1; k < 20; k++ {
		x[k*1900] *= 40
	}
	cfg := DefaultReceiverConfig(fs)
	r := NewReceiver(cfg)
	bl := NewBlanker(fs, cfg.BlankK)
	var a, b []complex128
	for i := 0; i < len(x); i += 700 {
		e := min(i+700, len(x))
		a = append(a, r.front(x[i:e])...)
		b = append(b, bl.Process(x[i:e])...)
	}
	if len(a) != len(b) {
		t.Fatalf("lengths %d and %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("sample %d differs", i)
		}
	}
}
