package server

import (
	"net/http/httptest"
	"testing"
	"time"

	"navtex/internal/config"
	"navtex/internal/stations"
)

func TestTimelineAndPriorityList(t *testing.T) {
	cfg := config.Default()
	cfg.Input.File.Path = "/nonexistent.wav"
	cfg.Input.Source = "file"
	cfg.Operator.LatDeg, cfg.Operator.LonDeg = 36.85, -76.3
	s, _, st, _ := setup(t, cfg)
	admin := httptest.NewServer(s.handler(false))
	defer admin.Close()
	tunnel := httptest.NewServer(s.handler(true))
	defer tunnel.Close()

	// station 101 (NMF Boston in the shipped table) and the first of its six daily times
	_, l := do(t, admin, "GET", "/api/stations", nil, nil)
	bos := l["stations"].([]any)[100].(map[string]any)
	clock := bos["times"].([]any)[0].(string)
	m, ok := stations.ParseClock(clock)
	if !ok {
		t.Fatalf("time %q", clock)
	}
	due := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC).Add(time.Duration(m) * time.Minute)
	now := due.Add(-25 * time.Minute) // the slot of 'due' is two or three rows ahead
	url := "/api/timeline?now=" + now.Format(time.RFC3339)

	// nobody is on the priority list: nothing is due; two messages are in the current slot
	addMsg(t, st, s.cat, "F", now.Add(-time.Minute), "ONE")
	addMsg(t, st, s.cat, "F", now.Add(-2*time.Minute), "TWO")
	code, j := do(t, tunnel, "GET", url, nil, nil)
	if code != 200 {
		t.Fatalf("timeline: %d %v", code, j)
	}
	rows := j["rows"].([]any)
	span := int(j["span"].(float64))
	if len(rows) != 2*span+1 || span != 72 || j["slot_ms"].(float64) != 600000 {
		t.Fatalf("rows %d span %v slot %v", len(rows), j["span"], j["slot_ms"])
	}
	total := func(r any) (n int) {
		for _, e := range r.(map[string]any)["got"].([]any) {
			n += int(e.(map[string]any)["n"].(float64))
		}
		return
	}
	if n := total(rows[span]) + total(rows[span-1]); n != 2 { // (the minute before 'now' may fall into the slot before)
		t.Errorf("messages in the slots around now: %d, want 2", n)
	}
	for _, r := range rows {
		if len(r.(map[string]any)["due"].([]any)) != 0 {
			t.Fatalf("a station is due with an empty priority list: %v", r)
		}
	}

	// the viewer cannot change the list; the administrator can, and everybody sees it in the station list
	if code, _ = do(t, tunnel, "PUT", "/api/stations/101/priority", map[string]any{"on": true}, nil); code != 403 {
		t.Errorf("viewer put priority: %d", code)
	}
	if code, _ = do(t, admin, "PUT", "/api/stations/9999/priority", map[string]any{"on": true}, nil); code != 404 {
		t.Errorf("unknown station: %d", code)
	}
	if code, _ = do(t, admin, "PUT", "/api/stations/101/priority", map[string]any{"on": true}, nil); code != 200 {
		t.Fatalf("put priority: %d", code)
	}
	_, l = do(t, tunnel, "GET", "/api/stations", nil, nil)
	if l["stations"].([]any)[100].(map[string]any)["pri"] != true || l["stations"].([]any)[101].(map[string]any)["pri"] != nil {
		t.Errorf("station list: pri flags %v %v", l["stations"].([]any)[100].(map[string]any)["pri"], l["stations"].([]any)[101].(map[string]any)["pri"])
	}

	// now the station is due in its slot: with a bearing for the administrator, without one for the viewer
	var wantRow = span + int(due.Truncate(10*time.Minute).Sub(now.Truncate(10*time.Minute))/(10*time.Minute))
	for _, c := range []struct {
		ts   *httptest.Server
		brg  bool
		name string
	}{{admin, true, "admin"}, {tunnel, false, "viewer"}} {
		_, j = do(t, c.ts, "GET", url, nil, nil)
		rows = j["rows"].([]any)
		d := rows[wantRow].(map[string]any)["due"].([]any)
		if len(d) == 0 {
			t.Fatalf("%s: nothing due in row %d: %v", c.name, wantRow, rows)
		}
		e := d[0].(map[string]any)
		if e["id"].(float64) != 101 {
			t.Errorf("%s: due %v", c.name, e)
		}
		if (e["brg"] != nil) != c.brg {
			t.Errorf("%s: bearing %v", c.name, e["brg"])
		}
	}
	if j["priority"].(float64) != 1 {
		t.Errorf("priority count %v", j["priority"])
	}

	// the list survives a restart of the catalog: it is in the data folder, by the station's key
	if ids := s.cat.Priority(); len(ids) != 1 || ids[0] != 101 {
		t.Errorf("Priority() = %v", ids)
	}
	if code, _ = do(t, admin, "PUT", "/api/stations/101/priority", map[string]any{"on": false}, nil); code != 200 || len(s.cat.Priority()) != 0 {
		t.Errorf("take off: %d %v", code, s.cat.Priority())
	}
}

func TestTimelineTellsChannels(t *testing.T) {
	cfg := config.Default()
	cfg.Input.File.Path = "/nonexistent.wav"
	cfg.Input.Source = "file"
	s, _, _, _ := setup(t, cfg)
	admin := httptest.NewServer(s.handler(false))
	defer admin.Close()
	code, j := do(t, admin, "GET", "/api/timeline", nil, nil)
	if code != 200 {
		t.Fatalf("timeline: %d %v", code, j)
	}
	ch := j["channels"].([]any)
	if len(ch) != config.Channels {
		t.Fatalf("channels: %v", ch)
	}
	first := ch[0].(map[string]any)
	if first["ch"].(float64) != 1 || first["on"] != true || first["khz"].(float64) != cfg.Channel.FrequencyHz/1000 {
		t.Errorf("channel 1: %v (config %v Hz)", first, cfg.Channel.FrequencyHz)
	}
	if r := j["rows"].([]any)[72].(map[string]any); len(r["letter"].(string)) != 1 {
		t.Errorf("row letter: %v", r["letter"])
	}
}
