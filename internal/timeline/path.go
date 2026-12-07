package timeline

import (
	"math"
	"time"

	"navtex/internal/astro"
	"navtex/internal/geo"
)

// The path model of the Timeline tab: how open the path from the receiver to a station is likely to be on 490 and 518 kHz
// (the lower MF range) at a time, from where it is dark along it. It is a rough guide, not a prediction of reception:
//
//   - By day the D layer absorbs medium-wave skywave; only the ground wave is left, a few hundred kilometres (NAVTEX is
//     planned for about 400 nautical miles over sea). A station within groundKm is likely at any hour, within groundMaxKm
//     at least possible.
//   - After dark the D layer fades and the E layer carries the signal over thousands of kilometres. What counts is the
//     part of the path where the signal meets the ionosphere, so the sun is looked at in points from 10 % to 90 % of the
//     way (the hops of a long path reflect anywhere there). A point is dark when the sun is darkDeg or more below the
//     horizon there (the D layer goes some time after sunset and comes back before sunrise).
//   - All points dark: likely. At least half dark, with the sun below the horizon at the points nearest both ends (where
//     the first and the last hop meet the ionosphere): possible. Less: unlikely.
//
// Geomagnetic storms, static and the station's power are not in it.
const (
	groundKm    = 400.0
	groundMaxKm = 800.0
	darkDeg     = -10.0
	pathPoints  = 9 // at 10, 20 ... 90 % of the way
)

// Path is the judgement for one station in one slot.
type Path struct {
	Mark   string `json:"mark"`             // likely, possible or unlikely
	Km     int    `json:"km"`               // great-circle distance
	Dark   int    `json:"dark"`             // percent of the points along the path that are dark
	SunRx  int    `json:"sun_rx"`           // the sun's elevation (degrees) at the receiver,
	SunMid int    `json:"sun_mid"`          // half way,
	SunTx  int    `json:"sun_tx"`           // and at the station
	Ground bool   `json:"ground,omitempty"` // within ground-wave range (the mark does not depend on the dark)
}

// Judge looks at the path from (rxLat, rxLon) to (txLat, txLon) at time t.
func Judge(t time.Time, rxLat, rxLon, txLat, txLon float64) Path {
	km := geo.DistanceKm(rxLat, rxLon, txLat, txLon)
	p := Path{Km: int(math.Round(km))}
	dark, endsDown := 0, true
	for i := 1; i <= pathPoints; i++ {
		la, lo := geo.Intermediate(rxLat, rxLon, txLat, txLon, float64(i)/float64(pathPoints+1))
		el := astro.Elevation(t, la, lo)
		if el <= darkDeg {
			dark++
		}
		if (i == 1 || i == pathPoints) && el > 0 {
			endsDown = false
		}
	}
	p.Dark = int(math.Round(100 * float64(dark) / pathPoints))
	ml, mo := geo.Intermediate(rxLat, rxLon, txLat, txLon, 0.5)
	p.SunRx = int(math.Round(astro.Elevation(t, rxLat, rxLon)))
	p.SunMid = int(math.Round(astro.Elevation(t, ml, mo)))
	p.SunTx = int(math.Round(astro.Elevation(t, txLat, txLon)))
	switch {
	case km <= groundKm:
		p.Mark, p.Ground = "likely", true
	case dark == pathPoints:
		p.Mark = "likely"
	case 2*dark >= pathPoints && endsDown:
		p.Mark = "possible"
	case km <= groundMaxKm:
		p.Mark, p.Ground = "possible", true
	default:
		p.Mark = "unlikely"
	}
	return p
}
