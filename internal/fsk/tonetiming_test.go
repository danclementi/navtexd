package fsk

import (
	"math"
	"math/rand"
	"testing"
)

// synFSK makes 100 baud FSK at 4 kHz with the carrier at c Hz, random bits and white noise of the given SNR in 170 Hz.
func synFSK(c, snrDB float64, nb int, seed int64) (x []complex128, bits []int) {
	const fs, sps = 4000.0, 40
	r := rand.New(rand.NewSource(seed))
	bits = make([]int, nb)
	for i := range bits {
		bits[i] = r.Intn(2)
	}
	x = make([]complex128, nb*sps)
	sg := math.Sqrt(math.Pow(10, -snrDB/10) * (fs / 170) / 2)
	ph := 0.0
	for i := range x {
		f := c - 85
		if bits[i/sps] == 1 {
			f = c + 85
		}
		ph += 2 * math.Pi * f / fs
		x[i] = complex(math.Cos(ph)+r.NormFloat64()*sg, math.Sin(ph)+r.NormFloat64()*sg)
	}
	return
}

func timingPhase(t *testing.T, d *Demod, x []complex128, delay int) float64 {
	t.Helper()
	var sc, ss float64
	n := 0
	for i := 0; i < len(x); i += 1000 {
		for _, s := range d.Process(x[i:min(i+1000, len(x))]) {
			if s.Locked {
				a := 2 * math.Pi * math.Mod(s.Center-float64(delay), 40) / 40
				sc += math.Cos(a)
				ss += math.Sin(a)
				n++
			}
		}
	}
	if n < 1000 {
		t.Fatalf("only %d locked symbols", n)
	}
	return math.Mod(math.Atan2(ss, sc)/(2*math.Pi)*40+40, 40)
}

// refParams are the default parameters with the symbol timing and the bits read from the discriminator, as in the
// Python reference the golden vectors come from.
func refParams(fs float64) Params {
	p := DefaultParams(fs)
	p.TimingMetric = -1
	p.BitMetric = -1
	return p
}

// Read from the tone bands the symbol timing is the same as from the discriminator, to within a couple of samples.
func TestToneTimingAgreesWithDiscriminator(t *testing.T) {
	x, _ := synFSK(10, 25, 3000, 1)
	a := NewDemod(refParams(4000), 10)
	b := NewDemod(DefaultParams(4000), 10)
	pa, pb := timingPhase(t, a, x, 0), timingPhase(t, b, x, 0)
	if d := math.Abs(math.Mod(pa-pb+60, 40) - 20); d > 2 {
		t.Errorf("timing %.1f samples (discriminator) against %.1f (tone bands)", pa, pb)
	}
}

// The tone bands are the default; timing_metric = -1 selects the discriminator, whatever the notch does.
func TestToneTimingIsTheDefault(t *testing.T) {
	r := NewReceiver(DefaultReceiverConfig(4000))
	if !r.Demod().ToneTiming() {
		t.Error("tone timing is not the default")
	}
	r.SetNotch(0, 40)
	if !r.Demod().ToneTiming() {
		t.Error("tone timing off with the notch on")
	}
	c := DefaultReceiverConfig(4000)
	c.TimingMetric = -1
	if NewReceiver(c).Demod().ToneTiming() {
		t.Error("timing_metric = -1 does not select the discriminator")
	}
}

// A notch at the carrier centre, between the tones, takes no bits from a clean signal and does not move the timing.
func TestNotchBetweenTonesKeepsTimingAndBits(t *testing.T) {
	x, bits := synFSK(10, 25, 3000, 2)
	var phases []float64
	for _, w := range []float64{0, 20, 40, 60} {
		r := NewReceiver(DefaultReceiverConfig(4000))
		r.SetAutotune(false)
		r.SetCarrier(10)
		r.SetNotch(0, w)
		var syms []Symbol
		for i := 0; i < len(x); i += 1000 {
			syms = append(syms, r.Process(x[i:min(i+1000, len(x))])...)
		}
		best := 1.0
		for lag := 0; lag < 40; lag++ {
			bad, n := 0, 0
			for k, s := range syms {
				b := k - lag
				if !s.Locked || b < 100 || b >= len(bits)-100 {
					continue
				}
				n++
				if (s.Soft > 0) != (bits[b] == 1) {
					bad++
				}
			}
			if n > 1000 {
				best = math.Min(best, float64(bad)/float64(n))
			}
		}
		if best > 0.002 {
			t.Errorf("notch width %v: bit error rate %.4f", w, best)
		}
		var sc, ss float64
		for _, s := range syms {
			if s.Locked {
				a := 2 * math.Pi * math.Mod(s.Center-float64(r.Notch().Delay()), 40) / 40
				sc, ss = sc+math.Cos(a), ss+math.Sin(a)
			}
		}
		phases = append(phases, math.Atan2(ss, sc)/(2*math.Pi)*40)
	}
	for _, p := range phases[1:] {
		if d := math.Abs(math.Mod(p-phases[0]+60, 40) - 20); d > 3 {
			t.Errorf("timing moved with the notch: %v samples", phases)
		}
	}
}
