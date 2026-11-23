package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"navtex/internal/config"
	"navtex/internal/store"
)

// Receivers on one frequency: the report keeps them apart, with one heading for the frequency and a blank line between the
// receivers.
func TestReportBlankBetweenReceivers(t *testing.T) {
	cfg := config.Default()
	cfg.Input.File.Path = "/nonexistent.wav"
	cfg.Input.Source = "file"
	s, _, st, _ := setup(t, cfg)
	srv := httptest.NewServer(s.handler(false))
	defer srv.Close()
	day := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	add := func(rcv int, h int, text string) int64 {
		at := day.Add(time.Duration(h) * time.Hour)
		r := store.Record{Channel: 518000, Rcv: rcv, Kind: "message", B1: "F", B2: "E", Serial: "01", Received: at, End: at.Add(time.Minute), Quality: 50}
		r.Lines = append(r.Lines, store.Line{Time: at, Text: "ZCZC FE01"}, store.Line{Time: at, Text: text}, store.Line{Time: at, Text: "NNNN"})
		s.cat.Enrich(&r)
		saved, err := st.Add(r)
		if err != nil {
			t.Fatal(err)
		}
		return saved.ID
	}
	a := add(1, 5, "R1LATE")
	b := add(0, 9, "R0LATE")
	c := add(1, 3, "R1EARLY")
	d := add(0, 2, "R0EARLY")
	body, _ := json.Marshal(map[string]any{"ids": []int64{a, b, c, d}})
	req, _ := http.NewRequest("POST", srv.URL+"/api/report/text", bytes.NewReader(body))
	req.Header.Set("X-Navtex", "1")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	lines := strings.Split(strings.ReplaceAll(string(out), "\r", ""), "\n")
	var table []string
	for _, ln := range lines {
		if ln == "RAW LOG" {
			break
		}
		table = append(table, ln)
	}
	var shape []string
	for _, ln := range table {
		switch {
		case strings.HasPrefix(ln, "YYYYMMDD"):
			shape = append(shape, "H")
		case ln == "":
			shape = append(shape, "_")
		case strings.HasPrefix(ln, "20261115 "):
			shape = append(shape, "m")
		}
	}
	if g := strings.Join(shape, ""); g != "Hmm_mm_" {
		t.Errorf("table shape %q\n%s", g, out)
	}
	if i, j, k, l := strings.Index(string(out), "R0EARLY"), strings.Index(string(out), "R0LATE"), strings.Index(string(out), "R1EARLY"), strings.Index(string(out), "R1LATE"); !(i < j && j < k && k < l) {
		t.Errorf("raw log order:\n%s", out)
	}
}
