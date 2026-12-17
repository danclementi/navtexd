package fsk

import (
	"math"
	"math/cmplx"
	"testing"
)

// quarterJumps: two neighbouring quarters that agree on a jump are decoded with their own timing, and the tracker takes a
// jump in the last quarter at once; a lone quarter, a weak one or a small difference moves nothing.
func TestQuarterJumps(t *testing.T) {
	d := NewDemod(DefaultParams(4000), 0)
	sps := d.sps // 40 samples
	set := func(q int, tau, conf float64) {
		d.zq[q] = cmplx.Rect(conf, -2*math.Pi*(tau-d.toneShift)/sps)
		d.suq[q] = 1
	}
	run := func(taus, confs [nQ]float64) [nQ]float64 {
		d.trkD, d.prevQ = 212, jumpCand{} // timing 12 in the symbol
		for q := range taus {
			set(q, taus[q], confs[q])
		}
		var qd [nQ]float64
		for q := range qd {
			qd[q] = d.trkD
		}
		d.quarterJumps(&qd)
		return qd
	}
	strong := [nQ]float64{0.2, 0.2, 0.2, 0.2}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

	// quarters 3 and 4 jump to 21: decoded there, and the tracker follows
	qd := run([nQ]float64{12, 12.5, 21, 21.5}, strong)
	if !near(qd[0], 212) || !near(qd[1], 212) || !near(qd[2], 221) || !near(qd[3], 221.5) || !near(d.trkD, 221.5) {
		t.Errorf("jump at the end: %v, tracker %v", qd, d.trkD)
	}
	// a lone quarter moves nothing
	qd = run([nQ]float64{12, 21, 12, 12}, strong)
	if qd != [nQ]float64{212, 212, 212, 212} || d.trkD != 212 {
		t.Errorf("lone quarter: %v, tracker %v", qd, d.trkD)
	}
	// two that disagree, two that are weak, two that are close to the tracker: nothing
	for _, c := range []struct {
		taus, confs [nQ]float64
	}{
		{[nQ]float64{12, 21, 30, 12}, strong},
		{[nQ]float64{12, 21, 21, 12}, [nQ]float64{0.2, 0.02, 0.02, 0.2}},
		{[nQ]float64{12, 15, 15, 12}, strong},
	} {
		if qd = run(c.taus, c.confs); qd != [nQ]float64{212, 212, 212, 212} || d.trkD != 212 {
			t.Errorf("%v / %v: %v, tracker %v", c.taus, c.confs, qd, d.trkD)
		}
	}
	// a jump in the middle: those quarters only, the tracker stays
	qd = run([nQ]float64{12, 22, 22, 12}, strong)
	if !near(qd[1], 222) || !near(qd[2], 222) || qd[0] != 212 || qd[3] != 212 || d.trkD != 212 {
		t.Errorf("jump in the middle: %v, tracker %v", qd, d.trkD)
	}
	// across blocks: the previous block's last quarter is a neighbour
	d.trkD, d.prevQ = 212, jumpCand{true, 221}
	for q, tau := range [nQ]float64{21, 12, 12, 12} {
		set(q, tau, 0.2)
	}
	qd = [nQ]float64{212, 212, 212, 212}
	d.quarterJumps(&qd)
	if !near(qd[0], 221) || qd[1] != 212 {
		t.Errorf("across blocks: %v", qd)
	}
}
