package geo

import (
	"math"
	"testing"
)

func TestDistanceBearing(t *testing.T) {
	// London (51.5, -0.12) to New York (40.71, -74.0): about 5570 km, initial bearing about 288 degrees.
	if d := DistanceKm(51.5, -0.12, 40.71, -74.0); math.Abs(d-5570) > 30 {
		t.Errorf("distance %.0f", d)
	}
	if b := BearingDeg(51.5, -0.12, 40.71, -74.0); math.Abs(b-288) > 2 {
		t.Errorf("bearing %.1f", b)
	}
	if d := DistanceKm(10, 20, 10, 20); d != 0 {
		t.Errorf("same point %v", d)
	}
	if b := BearingDeg(0, 0, 10, 0); math.Abs(b) > 1e-6 {
		t.Errorf("north bearing %v", b)
	}
}

func TestIntermediate(t *testing.T) {
	// the ends, and the midpoint lies at half the distance from both ends
	la, lo := 36.85, -76.3 // Norfolk, Virginia
	lb, lob := 52.95, 4.78 // Den Helder
	if a, b := Intermediate(la, lo, lb, lob, 0); math.Abs(a-la) > 1e-6 || math.Abs(b-lo) > 1e-6 {
		t.Errorf("start %v %v", a, b)
	}
	if a, b := Intermediate(la, lo, lb, lob, 1); math.Abs(a-lb) > 1e-6 || math.Abs(b-lob) > 1e-6 {
		t.Errorf("end %v %v", a, b)
	}
	ma, mo := Intermediate(la, lo, lb, lob, 0.5)
	d1, d2, all := DistanceKm(la, lo, ma, mo), DistanceKm(ma, mo, lb, lob), DistanceKm(la, lo, lb, lob)
	if math.Abs(d1-d2) > 1 || math.Abs(d1+d2-all) > 1 {
		t.Errorf("midpoint %v %v: %v + %v of %v km", ma, mo, d1, d2, all)
	}
	if ma < 50 { // the great circle to Europe bends north of both ends
		t.Errorf("midpoint latitude %v, want north of 50", ma)
	}
}
