package fsk

import (
	"math"

	"navtex/internal/ddc"
)

// NotchMinWidthHz and NotchMaxWidthHz bound the stop-band width a Notch accepts (a narrower one needs a very long
// filter; a wider one takes out part of the signal).
const (
	NotchMinWidthHz = 5.0
	NotchMaxWidthHz = 200.0
	// NotchAttenDB is the attenuation the design guarantees across the whole stop band.
	NotchAttenDB = 45.0
)

// Notch is a narrow band-stop filter for the complex baseband, placed by hand on an interfering carrier. It is a
// linear-phase FIR: the unit impulse minus a Kaiser low-pass that has been moved to the notch frequency. Across the
// stop band (width Hz centred on the notch) the attenuation is at least NotchAttenDB; the transition on each side is
// half the stop-band width, so the whole notch spans twice its width. Everything outside is passed with a flat gain
// of 1. The output is delayed by Delay() samples (a long, narrow notch has a long filter).
//
// Width 0 switches it off: Process then passes its input through unchanged and without delay. The filter's history
// is kept up to date even then, so switching it on does not start from silence.
type Notch struct {
	fs    float64
	hz    float64      // notch centre, Hz from the baseband zero
	width float64      // 0 = off
	proto []float64    // the low-pass prototype of the current width
	taps  []complex128 // the notch filter: delta - proto moved to hz
	hist  []complex128 // the last len(taps)-1 input samples
	buf   []complex128
	out   []complex128
}

// NewNotch makes an inactive notch for sample rate fs.
func NewNotch(fs float64) *Notch { return &Notch{fs: fs} }

// On reports whether the notch is in the signal path.
func (n *Notch) On() bool { return n.width > 0 }

// Params returns the notch centre (Hz from baseband zero) and width (0 = off).
func (n *Notch) Params() (hz, width float64) { return n.hz, n.width }

// Delay is the delay in samples the notch adds while it is on (0 when off).
func (n *Notch) Delay() int {
	if !n.On() {
		return 0
	}
	return (len(n.taps) - 1) / 2
}

// NotchTaps returns the number of taps a notch of the given width has at sample rate fs.
func NotchTaps(fs, width float64) int {
	return len(ddc.DesignLowpass(fs, 0.75*width, 0.5*width, NotchAttenDB))
}

// Set moves the notch to hz with the given width; a width of 0 or less turns it off. Widths are limited to
// [NotchMinWidthHz, NotchMaxWidthHz]. The new response applies from the next sample.
func (n *Notch) Set(hz, width float64) {
	if width <= 0 || math.IsNaN(width) || math.IsNaN(hz) {
		n.width = 0
		return
	}
	width = math.Max(NotchMinWidthHz, math.Min(NotchMaxWidthHz, width))
	if width != n.width || n.proto == nil || len(n.taps) == 0 {
		n.proto = ddc.DesignLowpass(n.fs, 0.75*width, 0.5*width, NotchAttenDB)
		n.taps = make([]complex128, len(n.proto))
		// keep the history long enough for the new filter
		h := make([]complex128, len(n.proto)-1)
		copy(h[len(h)-min(len(h), len(n.hist)):], n.hist[len(n.hist)-min(len(h), len(n.hist)):])
		n.hist = h
	}
	n.width, n.hz = width, hz
	m := (len(n.proto) - 1) / 2
	w := 2 * math.Pi * hz / n.fs
	for k, p := range n.proto {
		s, c := math.Sincos(w * float64(k-m))
		n.taps[k] = complex(-p*c, -p*s)
	}
	n.taps[m] += 1
}

// Process filters in. The result is only valid until the next call. With the notch off it is in itself.
func (n *Notch) Process(in []complex128) []complex128 {
	nh := len(n.hist)
	if !n.On() {
		if nh > 0 { // keep the history current
			if len(in) >= nh {
				copy(n.hist, in[len(in)-nh:])
			} else {
				copy(n.hist, n.hist[len(in):])
				copy(n.hist[nh-len(in):], in)
			}
		}
		return in
	}
	need := nh + len(in)
	if cap(n.buf) < need {
		n.buf = make([]complex128, need)
	}
	buf := n.buf[:need]
	copy(buf, n.hist)
	copy(buf[nh:], in)
	if cap(n.out) < len(in) {
		n.out = make([]complex128, len(in))
	}
	out := n.out[:len(in)]
	t := n.taps
	for i := range out {
		var sr, si float64
		x := buf[i : i+nh+1] // x[nh-k] is the input k samples back
		for k, tk := range t {
			v := x[nh-k]
			sr += real(tk)*real(v) - imag(tk)*imag(v)
			si += real(tk)*imag(v) + imag(tk)*real(v)
		}
		out[i] = complex(sr, si)
	}
	copy(n.hist, buf[need-nh:])
	return out
}
