package fsk

import (
	"math"
	"math/cmplx"
	"math/rand"
	"testing"
)

// synPairs makes 100 Bd FSK at 4 kHz around carrier c, in groups of 70 bits where bits 35..69 repeat 0..34 (as SITOR-B
// sends every character twice), with white noise at the given Eb/N0 and the mark tone markDB louder than the space.
func synPairs(c, ebn0, markDB float64, groups int, seed int64) ([]complex128, []int) {
	const fs, sps = 4000.0, 40
	r := rand.New(rand.NewSource(seed))
	bits := make([]int, groups*70)
	for g := 0; g < groups; g++ {
		for i := 0; i < 35; i++ {
			b := r.Intn(2)
			bits[g*70+i], bits[g*70+35+i] = b, b
		}
	}
	x := make([]complex128, len(bits)*sps)
	sg := math.Sqrt(fs / 100 / 2 / math.Pow(10, ebn0/10)) // per component: N0*fs/2 with Eb = 1/100 s
	ml := math.Pow(10, markDB/20)
	ph := 0.0
	for i := range x {
		f, a := c-85, 1.0
		if bits[i/sps] == 1 {
			f, a = c+85, ml
		}
		ph += 2 * math.Pi * f / fs
		x[i] = complex(a, 0)*cmplx.Exp(complex(0, ph)) + complex(r.NormFloat64()*sg, r.NormFloat64()*sg)
	}
	return x, bits
}

// pairErrors: the bit error rate after adding the soft values of the two copies of each bit (best symbol lag).
func pairErrors(syms []Symbol, bits []int) float64 {
	best := 1.0
	for lag := 0; lag < 120; lag++ {
		bad, n := 0, 0
		for k := 300 + lag; k+35 < len(syms) && k-lag < len(bits); k++ {
			if b := k - lag; b%70 < 35 {
				n++
				if (syms[k].Soft+syms[k+35].Soft > 0) != (bits[b] == 1) {
					bad++
				}
			}
		}
		if n > 1000 {
			best = math.Min(best, float64(bad)/float64(n))
		}
	}
	return best
}

// Per-tone detection (the default bit metric) against the discriminator on the same signals. In white noise at 8 dB
// Eb/N0 it made about a third of the errors (after the two copies are added: 0.23 % against 0.74 %, SERVER_DESIGN
// section 66); with the mark tone 6 dB weaker than the space, about a third again (3.1 % against 9.7 %). The test asks
// for a clear margin on a shorter run.
func TestBitMetricToneBeatsDiscriminator(t *testing.T) {
	for _, c := range []struct {
		name         string
		ebn0, markDB float64
		maxRatio     float64
	}{{"white noise", 8, 0, 0.6}, {"mark 6 dB weaker", 8, -6, 0.6}} {
		x, bits := synPairs(10, c.ebn0, c.markDB, 120, 7)
		disc := DefaultParams(4000)
		disc.BitMetric = -1
		ed := pairErrors(feedDemod(NewDemod(disc, 10), x, 1000), bits)
		et := pairErrors(feedDemod(NewDemod(DefaultParams(4000), 10), x, 1000), bits)
		t.Logf("%s: errors after combining, discriminator %.4f, per-tone %.4f", c.name, ed, et)
		if ed < 0.002 || et > c.maxRatio*ed {
			t.Errorf("%s: per-tone %.4f is not clearly below the discriminator's %.4f", c.name, et, ed)
		}
	}
}

// Freq stays the discriminator's frequency in Hz whatever the bit metric, so the carrier tracker keeps working: with
// the signal 20 Hz above where the demodulator is told it is, the mark and space medians sit near 105 and -65 Hz.
func TestSymbolFreqIsTheDiscriminator(t *testing.T) {
	x, _ := synPairs(30, 20, 0, 40, 3)
	var pos, neg []float64
	for _, s := range feedDemod(NewDemod(DefaultParams(4000), 10), x, 1000) {
		if !s.Locked {
			continue
		}
		if s.Freq > 20 {
			pos = append(pos, s.Freq)
		} else if s.Freq < 20 {
			neg = append(neg, s.Freq)
		}
	}
	mid := func(v []float64) float64 {
		s := 0.0
		for _, x := range v {
			s += x
		}
		return s / float64(len(v))
	}
	if len(pos) < 500 || len(neg) < 500 {
		t.Fatalf("too few locked symbols: %d / %d", len(pos), len(neg))
	}
	if off := (mid(pos) + mid(neg)) / 2; math.Abs(off-20) > 3 {
		t.Errorf("Freq centre %.1f Hz, want about 20", off)
	}
}
