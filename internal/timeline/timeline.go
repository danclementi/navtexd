// Package timeline builds the rows of the Timeline tab: for each 10-minute transmission slot, which stations were decoded in it
// (the past) or are scheduled to broadcast in it and are on the operator's priority list (the future).
package timeline

import (
	"math"
	"sort"
	"time"

	"navtex/internal/geo"
	"navtex/internal/stations"
)

// SlotLen is the length of a row: the NAVTEX transmission slot (each station has six a day, 10 minutes long).
const SlotLen = 10 * time.Minute

// Span is how many rows before and after the current slot are built (the tab shows nine of them: the current one and eight more).
const Span = 8

// Station is what the rows need of a station of the table.
type Station struct {
	ID       int // the place in the table (1-based)
	Name     string
	Freq     float64
	Times    [6]string // transmission start times, "hh:mm" UTC
	Lat, Lon float64
	Priority bool
}

// Seen is one message received: when it began and the station it was identified as (0 = none).
type Seen struct {
	At        time.Time
	StationID int
}

// Entry is one station in a row. N is how many messages were decoded (the past); Brg the bearing from the receiver in degrees
// (the future; nil when the position is not known or not to be shown).
type Entry struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	N    int    `json:"n,omitempty"`
	Brg  *int   `json:"brg,omitempty"`
}

// Row is one time slot. Got holds the stations decoded in it (rows up to and including the current slot), Due the stations of
// the priority list that are scheduled to start in it (the current slot and later ones).
type Row struct {
	T   int64   `json:"t"` // start of the slot, ms since 1970
	Got []Entry `json:"got"`
	Due []Entry `json:"due"`
}

// Slot returns the start of the slot that t is in.
func Slot(t time.Time) time.Time { return t.UTC().Truncate(SlotLen) }

// Build makes the 2*Span+1 rows around the slot of now, oldest first. opLat and opLon, when not nil, give the bearings.
func Build(now time.Time, seen []Seen, list []Station, opLat, opLon *float64) []Row {
	cur := Slot(now)
	rows := make([]Row, 2*Span+1)
	for i := range rows {
		rows[i] = Row{T: cur.Add(time.Duration(i-Span) * SlotLen).UnixMilli(), Got: []Entry{}, Due: []Entry{}}
	}
	byID := make(map[int]Station, len(list))
	for _, s := range list {
		byID[s.ID] = s
	}
	row := func(t time.Time) int { // the index of the row that t is in, -1 outside
		i := int(Slot(t).Sub(cur)/SlotLen) + Span
		if i < 0 || i >= len(rows) {
			return -1
		}
		return i
	}

	type key struct{ row, id int }
	count := map[key]int{}
	for _, m := range seen {
		if i := row(m.At); i >= 0 && i <= Span {
			count[key{i, m.StationID}]++
		}
	}
	for k, n := range count {
		name := "unidentified"
		if s, ok := byID[k.id]; ok {
			name = s.Name
		}
		rows[k.row].Got = append(rows[k.row].Got, Entry{ID: k.id, Name: name, N: n})
	}

	day := cur.Truncate(24 * time.Hour)
	for _, s := range list {
		if !s.Priority {
			continue
		}
		var brg *int
		if opLat != nil && opLon != nil && (*opLat != 0 || *opLon != 0) {
			b := int(math.Round(geo.BearingDeg(*opLat, *opLon, s.Lat, s.Lon))) % 360
			brg = &b
		}
		added := map[int]bool{}
		for _, c := range s.Times {
			m, ok := stations.ParseClock(c)
			if !ok {
				continue
			}
			for d := -1; d <= 1; d++ { // (the rows may reach over midnight)
				t := day.Add(time.Duration(d)*24*time.Hour + time.Duration(m)*time.Minute)
				if i := row(t); i >= Span && !added[i] {
					added[i] = true
					rows[i].Due = append(rows[i].Due, Entry{ID: s.ID, Name: s.Name, Brg: brg})
				}
			}
		}
	}

	for i := range rows {
		disambiguate(rows[i].Got, byID)
		disambiguate(rows[i].Due, byID)
		sort.SliceStable(rows[i].Got, func(a, b int) bool {
			g := rows[i].Got
			if g[a].N != g[b].N {
				return g[a].N > g[b].N
			}
			return g[a].Name < g[b].Name
		})
		sort.SliceStable(rows[i].Due, func(a, b int) bool { return rows[i].Due[a].Name < rows[i].Due[b].Name })
	}
	return rows
}

// disambiguate adds the frequency to the names that occur more than once in a row (the same site on 490 and 518 kHz).
func disambiguate(es []Entry, byID map[int]Station) {
	n := map[string]int{}
	for _, e := range es {
		n[e.Name]++
	}
	for i, e := range es {
		if n[e.Name] > 1 {
			if s, ok := byID[e.ID]; ok {
				es[i].Name = e.Name + " " + stations.FreqString(s.Freq)
			}
		}
	}
}
