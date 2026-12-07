package timeline

import (
	"testing"
	"time"
)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func names(es []Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Name)
	}
	return out
}

func TestRowsAndSlots(t *testing.T) {
	rows := Build(at("2026-11-29T12:34:56Z"), nil, nil, nil, nil)
	if len(rows) != 145 {
		t.Fatalf("%d rows, want 145 (twelve hours before the current slot, it, and twelve hours after)", len(rows))
	}
	if got := time.UnixMilli(rows[Span].T).UTC(); !got.Equal(at("2026-11-29T12:30:00Z")) {
		t.Errorf("the current slot starts %v, want 12:30", got)
	}
	if got := time.UnixMilli(rows[0].T).UTC(); !got.Equal(at("2026-11-29T00:30:00Z")) {
		t.Errorf("the first row starts %v, want 00:30", got)
	}
	if got := time.UnixMilli(rows[144].T).UTC(); !got.Equal(at("2026-11-30T00:30:00Z")) {
		t.Errorf("the last row starts %v, want 00:30 the next day", got)
	}
}

func TestDecodedStationsPerSlot(t *testing.T) {
	list := []Station{{ID: 1, Name: "Portsmouth"}, {ID: 2, Name: "Isabella"}}
	seen := []Seen{
		{At: at("2026-11-29T12:29:59Z"), StationID: 1, Rcv: 1, KHz: 518},                                                                                                                                       // the slot before
		{At: at("2026-11-29T12:30:00Z"), StationID: 1, Rcv: 1, KHz: 518}, {At: at("2026-11-29T12:31:00Z"), StationID: 1, Rcv: 1, KHz: 518}, {At: at("2026-11-29T12:39:59.9Z"), StationID: 1, Rcv: 1, KHz: 518}, // this slot
		{At: at("2026-11-29T12:32:00Z"), StationID: 2, Rcv: 1, KHz: 518}, {At: at("2026-11-29T12:33:00Z"), StationID: 0, Rcv: 1, KHz: 518},
		{At: at("2026-11-29T12:40:00Z"), StationID: 1, Rcv: 1, KHz: 518}, // the next slot: not decoded yet, so not shown
		{At: at("2026-11-28T23:00:00Z"), StationID: 1, Rcv: 1, KHz: 518}, // before the first row
	}
	rows := Build(at("2026-11-29T12:34:56Z"), seen, list, nil, nil)
	cur := rows[Span].Got
	if len(cur) != 3 || cur[0].Name != "Portsmouth" || cur[0].N != 3 || cur[1].N != 1 || cur[2].N != 1 {
		t.Errorf("current slot: %+v", cur)
	}
	found := map[string]int{}
	for _, e := range cur {
		found[e.Name] = e.N
	}
	if found["Isabella"] != 1 || found["unidentified"] != 1 {
		t.Errorf("current slot: %+v", cur)
	}
	if p := rows[Span-1].Got; len(p) != 1 || p[0].Name != "Portsmouth" || p[0].N != 1 {
		t.Errorf("previous slot: %+v", p)
	}
	for i := Span + 1; i < len(rows); i++ {
		if len(rows[i].Got) != 0 {
			t.Errorf("row %d (the future) lists decoded stations: %+v", i, rows[i].Got)
		}
	}
	if len(rows[0].Got) != 0 {
		t.Errorf("a message before the first row is shown: %+v", rows[0].Got)
	}
}

func TestDueStationsAreOnlyThePriorityOnes(t *testing.T) {
	lat, lon := 36.85, -76.3
	list := []Station{
		{ID: 1, Name: "Den Helder", Times: [6]string{"00:50", "04:50", "08:50", "12:50", "16:50", "20:50"}, Lat: 52.95, Lon: 4.78, Priority: true},
		{ID: 2, Name: "Not on the list", Times: [6]string{"12:50"}, Priority: false},
		{ID: 3, Name: "Now", Times: [6]string{"12:30"}, Priority: true},
		{ID: 4, Name: "Gone", Times: [6]string{"12:20"}, Priority: true}, // the slot before: past, nothing is promised
	}
	rows := Build(at("2026-11-29T12:34:56Z"), nil, list, &lat, &lon)
	if d := rows[Span+2].Due; len(d) != 1 || d[0].Name != "Den Helder" || d[0].Brg == nil || *d[0].Brg < 40 || *d[0].Brg > 60 {
		t.Errorf("12:50: %+v", d)
	}
	if d := rows[Span].Due; len(d) != 1 || d[0].Name != "Now" {
		t.Errorf("the current slot: %+v", d)
	}
	if d := rows[Span-1].Due; len(d) != 0 {
		t.Errorf("a past slot lists what was due: %+v", d)
	}
	for i, r := range rows {
		for _, e := range r.Due {
			if e.Name == "Not on the list" {
				t.Errorf("row %d lists a station that is not on the priority list", i)
			}
		}
	}
	// no position, no bearing
	rows = Build(at("2026-11-29T12:34:56Z"), nil, list, nil, nil)
	if d := rows[Span+2].Due; len(d) != 1 || d[0].Brg != nil {
		t.Errorf("without a position: %+v", d)
	}
}

func TestDueReachesOverMidnight(t *testing.T) {
	list := []Station{{ID: 1, Name: "Early", Times: [6]string{"00:00", "00:10", "04:00"}, Priority: true}}
	rows := Build(at("2026-11-29T23:55:00Z"), nil, list, nil, nil) // the current slot is 23:50
	if d := rows[Span+1].Due; len(d) != 1 {                        // 00:00 on the 30th
		t.Errorf("00:00 the next day: %+v", d)
	}
	if d := rows[Span+2].Due; len(d) != 1 { // 00:10
		t.Errorf("00:10 the next day: %+v", d)
	}
	rows = Build(at("2026-11-30T00:05:00Z"), nil, list, nil, nil) // the current slot is 00:00
	if d := rows[Span].Due; len(d) != 1 {
		t.Errorf("00:00 as the current slot: %+v", d)
	}
}

func TestSameNameOnTwoFrequenciesIsTold(t *testing.T) {
	list := []Station{{ID: 1, Name: "Portsmouth", Freq: 518}, {ID: 2, Name: "Portsmouth", Freq: 490}, {ID: 3, Name: "Isabella", Freq: 518}}
	seen := []Seen{{At: at("2026-11-29T12:31:00Z"), StationID: 1, Rcv: 1, KHz: 518}, {At: at("2026-11-29T12:32:00Z"), StationID: 2, Rcv: 1, KHz: 518}, {At: at("2026-11-29T12:33:00Z"), StationID: 3, Rcv: 1, KHz: 518}}
	got := names(Build(at("2026-11-29T12:34:56Z"), seen, list, nil, nil)[Span].Got)
	want := map[string]bool{"Portsmouth 518": true, "Portsmouth 490": true, "Isabella": true}
	if len(got) != 3 || !want[got[0]] || !want[got[1]] || !want[got[2]] {
		t.Errorf("names: %v", got)
	}
}

func TestSlotLetters(t *testing.T) {
	for _, c := range []struct{ t, want string }{
		{"2026-11-29T00:00:00Z", "A"}, {"2026-11-29T00:09:59Z", "A"}, {"2026-11-29T00:10:00Z", "B"},
		{"2026-11-29T03:50:00Z", "X"}, {"2026-11-29T04:00:00Z", "A"}, {"2026-11-29T12:30:00Z", "D"}, // 12:30 is 30 minutes into the cycle that began at 12:00: the fourth slot
		{"2026-11-29T23:50:00Z", "X"},
	} {
		if got := Letter(at(c.t)); got != c.want {
			t.Errorf("%s: %s, want %s", c.t, got, c.want)
		}
	}
	rows := Build(at("2026-11-29T12:34:56Z"), nil, nil, nil, nil)
	if rows[Span].Letter != "D" || rows[Span-1].Letter != "C" || rows[Span+1].Letter != "E" {
		t.Errorf("letters of the rows: %s %s %s", rows[Span-1].Letter, rows[Span].Letter, rows[Span+1].Letter)
	}
	rows = Build(at("2026-11-29T03:55:00Z"), nil, nil, nil, nil) // X, then A of the next cycle
	if rows[Span].Letter != "X" || rows[Span+1].Letter != "A" {
		t.Errorf("letters over the cycle: %s %s", rows[Span].Letter, rows[Span+1].Letter)
	}
}

func TestDecodedEntriesTellChannelAndFrequency(t *testing.T) {
	list := []Station{{ID: 1, Name: "Portsmouth", Freq: 518}}
	seen := []Seen{
		{At: at("2026-11-29T12:31:00Z"), StationID: 1, Rcv: 1, KHz: 518},
		{At: at("2026-11-29T12:32:00Z"), StationID: 1, Rcv: 3, KHz: 518},
		{At: at("2026-11-29T12:33:00Z"), StationID: 1, Rcv: 3, KHz: 518},
		{At: at("2026-11-29T12:34:00Z"), StationID: 1, Rcv: 2, KHz: 490},
	}
	g := Build(at("2026-11-29T12:34:56Z"), seen, list, nil, nil)[Span].Got
	if len(g) != 1 || g[0].N != 4 || len(g[0].Src) != 3 {
		t.Fatalf("one entry with three sources: %+v", g)
	}
	want := []Src{{1, 518, 1}, {2, 490, 1}, {3, 518, 2}}
	for i, s := range g[0].Src {
		if s != want[i] {
			t.Errorf("source %d: %+v, want %+v", i, s, want[i])
		}
	}
	// a station that is due tells its frequency
	due := []Station{{ID: 2, Name: "Den Helder", Freq: 490, Times: [6]string{"12:50"}, Priority: true}}
	if d := Build(at("2026-11-29T12:34:56Z"), nil, due, nil, nil)[Span+2].Due; len(d) != 1 || d[0].F != 490 {
		t.Errorf("due: %+v", d)
	}
}

// The path model: ground wave near, darkness along the path far.
func TestPathJudgement(t *testing.T) {
	rxLat, rxLon := 36.85, -76.3 // Norfolk, Virginia
	// Den Helder (about 6000 km): at 05:00 UTC the whole path across the Atlantic is dark, at 17:00 it is day there
	night := Judge(at("2026-12-07T05:00:00Z"), rxLat, rxLon, 52.95, 4.78)
	if night.Mark != "likely" || night.Dark != 100 || night.Km < 5500 || night.Km > 6500 {
		t.Errorf("Den Helder at 05:00: %+v", night)
	}
	day := Judge(at("2026-12-07T15:00:00Z"), rxLat, rxLon, 52.95, 4.78)
	if day.Mark != "unlikely" || day.Dark > 40 {
		t.Errorf("Den Helder at 15:00: %+v", day)
	}
	// at sunrise in Europe the far end is light, most of the path still dark; an hour later the last hop is in daylight
	dawn := Judge(at("2026-12-07T07:30:00Z"), rxLat, rxLon, 52.95, 4.78)
	if dawn.Mark != "possible" || dawn.Dark == 100 {
		t.Errorf("Den Helder at 07:30: %+v", dawn)
	}
	if later := Judge(at("2026-12-07T09:00:00Z"), rxLat, rxLon, 52.95, 4.78); later.Mark != "unlikely" || later.Dark < 50 {
		t.Errorf("Den Helder at 09:00: %+v", later)
	}
	// Portsmouth, Virginia (about 30 km): ground wave, likely at noon
	if p := Judge(at("2026-12-07T17:00:00Z"), rxLat, rxLon, 36.73, -76.02); p.Mark != "likely" || !p.Ground {
		t.Errorf("a near station at noon: %+v", p)
	}
	// Boston (about 750 km): possible by day on the ground wave
	if p := Judge(at("2026-12-07T17:00:00Z"), rxLat, rxLon, 41.71, -70.5); p.Mark != "possible" || !p.Ground {
		t.Errorf("Boston at noon: %+v", p)
	}
}

// A station that is due carries its path judgement when the receiver's position is known, and not without it.
func TestDueCarriesThePath(t *testing.T) {
	lat, lon := 36.85, -76.3
	list := []Station{{ID: 1, Name: "Den Helder", Freq: 518, Times: [6]string{"05:00"}, Lat: 52.95, Lon: 4.78, Priority: true}}
	d := Build(at("2026-12-07T03:00:00Z"), nil, list, &lat, &lon)[Span+12].Due
	if len(d) != 1 || d[0].Path == nil || d[0].Path.Mark != "likely" {
		t.Fatalf("due at 05:00: %+v", d)
	}
	if d := Build(at("2026-12-07T03:00:00Z"), nil, list, nil, nil)[Span+12].Due; len(d) != 1 || d[0].Path != nil {
		t.Errorf("without a position: %+v", d)
	}
}
