package server

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"navtex/internal/config"
	"navtex/internal/timeline"
)

func (s *Server) timelineRoutes(mux *http.ServeMux, tunnel bool) {
	mux.HandleFunc("GET /api/timeline", s.viewer(tunnel, s.timeline))
	mux.HandleFunc("PUT /api/stations/{id}/priority", s.admin(tunnel, s.stationPriority))
}

// timeline serves the rows of the Timeline tab: the slot of now and eight on each side of it (section 58 of the server design).
// The bearings are only given to a client that may know the receiver's position (as the distance and bearing of the station list).
func (s *Server) timeline(w http.ResponseWriter, r *http.Request, id Identity) {
	now := time.Now().UTC()
	if v := r.URL.Query().Get("now"); v != "" { // (for tests and for looking at another moment)
		t, err := parseTime(v)
		if err != nil || t.IsZero() {
			fail(w, 400, errors.New("now: not a time"))
			return
		}
		now = t.UTC()
	}
	_, list := s.cat.Stations()
	stns := make([]timeline.Station, len(list))
	for i, x := range list {
		stns[i] = timeline.Station{ID: i + 1, Name: x.Name, Freq: x.FreqKHz, Times: x.Times, Lat: x.Lat, Lon: x.Lon, Priority: s.cat.IsPriority(i + 1)}
	}
	cur := timeline.Slot(now)
	from := cur.Add(-timeline.Span * timeline.SlotLen)
	seen := make([]timeline.Seen, 0)
	for _, m := range s.st.SeenBetween(from, cur.Add(timeline.SlotLen)) {
		seen = append(seen, timeline.Seen{At: m.At, StationID: m.StationID, Rcv: m.Rcv, KHz: m.KHz})
	}
	var lat, lon *float64
	if op := s.run.Config().Operator; s.withDist(id) {
		lat, lon = &op.LatDeg, &op.LonDeg
	}
	// the decoding channels and their frequencies: the filter of the tab by channel keeps the stations due on a frequency that
	// one of the chosen channels receives
	type chn struct {
		Ch  int     `json:"ch"`
		KHz float64 `json:"khz"`
		On  bool    `json:"on"`
	}
	cfg := s.run.Config()
	chans := make([]chn, config.Channels)
	for i := range chans {
		chans[i] = chn{Ch: i + 1, KHz: cfg.ForChannel(i).Channel.FrequencyHz / 1000, On: cfg.ChannelEnabled(i)}
	}
	writeJSON(w, 200, map[string]any{
		"now":      now.UnixMilli(),
		"channels": chans,
		"slot_ms":  int64(timeline.SlotLen / time.Millisecond),
		"span":     timeline.Span,
		"rows":     timeline.Build(now, seen, stns, lat, lon),
		"priority": len(s.cat.Priority()),
	})
}

// stationPriority puts a station on the priority list of the Timeline tab or takes it off: {"on": true}.
func (s *Server) stationPriority(w http.ResponseWriter, r *http.Request, id Identity) {
	n, _ := strconv.Atoi(r.PathValue("id"))
	var b struct {
		On bool `json:"on"`
	}
	if err := readBody(r, &b); err != nil {
		fail(w, 400, err)
		return
	}
	st, ok := s.cat.Station(n)
	if !ok {
		fail(w, 404, errors.New("no such station"))
		return
	}
	if err := s.cat.SetPriority(n, b.On); err != nil {
		fail(w, 500, err)
		return
	}
	what := "taken off the priority list"
	if b.On {
		what = "put on the priority list"
	}
	s.stationChanged(w, fmt.Sprintf("%s %s (%s)", what, st.Name, st.ID), n)
}
