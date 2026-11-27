package fsk

import (
	"math"
	"math/rand"
	"testing"
)

// fskWithSpur makes n seconds of 100 baud FSK (tones at carrier +/- 85 Hz, amplitude 1) in complex noise, plus a
// constant carrier of spurAmp at spurHz.
func fskWithSpur(fs, carrier, spurHz, spurAmp, noise float64, secs int, seed int64) []complex128 {
	rng := rand.New(rand.NewSource(seed))
	x := make([]complex128, int(fs)*secs)
	var ph, ps float64
	var bit int
	for i := range x {
		if i%int(fs/100) == 0 {
			bit = rng.Intn(2)
		}
		f := carrier - 85
		if bit == 1 {
			f = carrier + 85
		}
		ph += 2 * math.Pi * f / fs
		ps += 2 * math.Pi * spurHz / fs
		v := complex(math.Cos(ph), math.Sin(ph)) + complex(spurAmp*math.Cos(ps), spurAmp*math.Sin(ps))
		x[i] = v + complex(noise*rng.NormFloat64(), noise*rng.NormFloat64())
	}
	return x
}

// A strong carrier between (or beside) the tones must not win the comb search over the real signal when the score
// needs both tones; the sum score is fooled by it.
func TestCombScoreIgnoresLoneSpur(t *testing.T) {
	const fs = 4000.0
	for _, spur := range []float64{-20, -5, 0, 5, 20, 120, -120} { // relative to the carrier
		for _, amp := range []float64{2, 5, 10} { // 6, 14, 20 dB over one tone
			x := fskWithSpur(fs, 30, 30+spur, amp, 0.3, 4, 7)
			cs := NewCarrierSearch(fs, 170, 400)
			f0, _ := cs.Estimate(x)
			if math.Abs(f0-30) > 15 {
				t.Errorf("spur %+.0f Hz amp %.0f: carrier at %.1f, want about 30", spur, amp, f0)
			}
		}
	}
}

func TestCombScoreSumIsFooledBaseline(t *testing.T) {
	const fs = 4000.0
	fooled := 0
	for _, spur := range []float64{-20, -5, 0, 5, 20} {
		x := fskWithSpur(fs, 30, 30+spur, 10, 0.3, 4, 7)
		cs := NewCarrierSearch(fs, 170, 400)
		cs.SumScore = true
		if f0, _ := cs.Estimate(x); math.Abs(f0-30) > 15 {
			fooled++
		}
	}
	t.Logf("sum score fooled in %d of 5 cases", fooled)
}

// symbolErrors decodes the receiver's soft symbols against the known bit stream of fskWithSpur (same seed): the
// stream is the Soft sign, compared after finding the best alignment.
func softOf(syms []Symbol) []float64 {
	var v []float64
	for _, s := range syms {
		if s.Locked {
			v = append(v, s.Soft)
		}
	}
	return v
}

// With a strong carrier close to the signal's centre a manually placed carrier decodes worse; the notch brings it back.
func TestNotchHelpsManualCarrier(t *testing.T) {
	const fs = 4000.0
	const carrier = 30.0
	x := fskWithSpur(fs, carrier, carrier+4, 6, 0.3, 40, 11)
	run := func(width float64) (locked int, sep float64) {
		r := NewReceiver(DefaultReceiverConfig(fs))
		r.SetAutotune(false)
		r.SetCarrier(carrier)
		r.SetNotch(carrier+4, width)
		var syms []Symbol
		for s := 0; s < len(x); s += 1000 {
			syms = append(syms, r.Process(x[s:min(len(x), s+1000)])...)
		}
		syms = append(syms, r.Flush()...)
		var a, n float64
		for _, v := range softOf(syms) {
			a += math.Abs(v)
			n++
		}
		if n == 0 {
			return 0, 0
		}
		return int(n), a / n
	}
	l0, s0 := run(0)
	l1, s1 := run(40)
	t.Logf("no notch: %d locked symbols, mean |soft| %.1f Hz; notch 40 Hz: %d, %.1f Hz", l0, s0, l1, s1)
	if l1 < l0 || l1 < 2000 {
		t.Errorf("with the notch %d symbols locked, without %d", l1, l0)
	}
	if s1 < 70 || s1 > 100 {
		t.Errorf("mean |soft| with the notch = %.1f Hz, want about 85", s1)
	}
}

// The weaker-tone score chooses the position and, with the sum score, has to stand out too: a weak signal is accepted
// nearly as often as with the sum score alone (windows come every second, so the first lock is hardly delayed; the
// price of refusing noise with a spur is about one window in twenty at the edge of detectability), and a window with
// nothing but a strong carrier is not accepted.
func TestCombAcceptanceNotLater(t *testing.T) {
	const fs = 4000.0
	accept := func(sum bool, noise float64) (n int) {
		for seed := int64(1); seed <= 60; seed++ {
			cs := NewCarrierSearch(fs, 170, 400)
			cs.SumScore = sum
			if _, c := cs.Estimate(fskWithSpur(fs, 30, 0, 0, noise, 4, seed)); c >= 2.5 {
				n++
			}
		}
		return n
	}
	for _, noise := range []float64{3.0, 3.5, 4.0} {
		o, n := accept(true, noise), accept(false, noise)
		if n < o-o/10-1 {
			t.Errorf("noise %.1f: accepted in %d of 60 windows, the sum score in %d", noise, n, o)
		}
	}
	rng := rand.New(rand.NewSource(5))
	x := make([]complex128, int(fs)*4)
	var ph float64
	for i := range x { // a strong carrier alone, in weak noise
		ph += 2 * math.Pi * 40 / fs
		x[i] = complex(8*math.Cos(ph)+0.3*rng.NormFloat64(), 8*math.Sin(ph)+0.3*rng.NormFloat64())
	}
	if _, c := NewCarrierSearch(fs, 170, 400).Estimate(x); c >= 2.5 {
		t.Errorf("a lone carrier was accepted (contrast %.2f)", c)
	}
}

// Noise with a strong line at one tone position of an offset carrier used to pass: the line fills one tone, bursts of
// noise (static) lift the other above the 1.8 the pair had to reach. Nothing here is a signal; none may be accepted.
func TestLineAndBurstyNoiseIsNotACarrier(t *testing.T) {
	const fs = 4000.0
	accepted := 0
	for seed := int64(1); seed <= 200; seed++ {
		rng := rand.New(rand.NewSource(seed))
		x := make([]complex128, int(fs)*4)
		for i := range x {
			if i%200 == 0 { // 50 ms segments of very different strength
				g := math.Exp(0.55 * rng.NormFloat64())
				for j := i; j < i+200 && j < len(x); j++ {
					x[j] = complex(g*rng.NormFloat64(), g*rng.NormFloat64())
				}
			}
			x[i] += complex(12, 0) // the line at 0 Hz
		}
		if _, c := NewCarrierSearch(fs, 170, 400).Estimate(x); c >= 2.5 {
			accepted++
		}
	}
	if accepted > 0 {
		t.Errorf("%d of 200 windows of a line and bursty noise were taken for a carrier", accepted)
	}
}
