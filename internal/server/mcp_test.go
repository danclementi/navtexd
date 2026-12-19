package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"navtex/internal/config"
	"navtex/internal/presets"
	"navtex/internal/store"
)

type bearer struct{ tok string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b.tok != "" {
		r.Header.Set("Authorization", "Bearer "+b.tok)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func mcpConnect(t *testing.T, url, tok string) (*mcp.ClientSession, error) {
	t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url + "/mcp", HTTPClient: &http.Client{Transport: bearer{tok}}, DisableStandaloneSSE: true}, nil)
}

// call runs a tool and decodes its structured result into out; it returns the error text of a tool error.
func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return b.String()
	}
	if out != nil {
		raw, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s: %v in %s", name, err, raw)
		}
	}
	return ""
}

func TestMCP(t *testing.T) {
	cfg := config.Default()
	cfg.Input.File.Path = "/nonexistent.wav"
	cfg.Input.Source = "file"
	cfg.Operator.LatDeg, cfg.Operator.LonDeg, cfg.Operator.TimeZone = 40.0, -75.0, "America/New_York"
	s, r, st, _ := setup(t, cfg)
	admin := httptest.NewServer(s.handler(false))
	defer admin.Close()
	tunnel := httptest.NewServer(s.handler(true))
	defer tunnel.Close()

	post := func(ts *httptest.Server, hdr map[string]string) int {
		req, _ := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	// off by default: no such page
	if c := post(admin, nil); c != 404 {
		t.Fatalf("disabled: %d", c)
	}
	r.Modify(func(c *config.Config) error { c.Server.MCPEnabled = true; return nil })
	if c := post(admin, nil); c != 401 {
		t.Fatalf("no token: %d", c)
	}
	if c := post(admin, map[string]string{"Authorization": "Bearer nxd_wrong"}); c != 401 {
		t.Fatalf("bad token: %d", c)
	}

	// tokens are made by an administrator only
	if c, _ := do(t, tunnel, "POST", "/api/mcp/tokens", map[string]any{"name": "x", "scopes": []string{"read"}}, nil); c != 403 {
		t.Fatalf("token from the tunnel: %d", c)
	}
	if c, b := do(t, admin, "POST", "/api/mcp/tokens", map[string]any{"name": "x", "scopes": []string{"fly"}}, nil); c != 400 {
		t.Fatalf("bad scope: %d %v", c, b)
	}
	c, b := do(t, admin, "POST", "/api/mcp/tokens", map[string]any{"name": "Claude Desktop", "scopes": []string{"read"}}, nil)
	tok, _ := b["token"].(string)
	if c != 200 || !strings.HasPrefix(tok, "nxd_") {
		t.Fatalf("create: %d %v", c, b)
	}
	if c, _ := do(t, admin, "POST", "/api/mcp/tokens", map[string]any{"name": "claude desktop", "scopes": []string{"read"}}, nil); c != 400 {
		t.Fatalf("same name: %d", c)
	}
	_, b = do(t, admin, "GET", "/api/mcp/tokens", nil, nil)
	list, _ := b["tokens"].([]any)
	if len(list) != 1 || strings.Contains(mustJSON(list), tok) || strings.Contains(mustJSON(list), hashToken(tok)) {
		t.Fatalf("list: %v", b)
	}
	id := list[0].(map[string]any)["id"].(string)

	// the tunnel needs mcp_tunnel too
	if c := post(tunnel, map[string]string{"Authorization": "Bearer " + tok}); c != 404 {
		t.Fatalf("tunnel off: %d", c)
	}
	r.Modify(func(c *config.Config) error { c.Server.MCPTunnel = true; return nil })
	if _, err := mcpConnect(t, tunnel.URL, tok); err != nil {
		t.Fatalf("tunnel on: %v", err)
	}

	cs, err := mcpConnect(t, admin.URL, tok)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tl, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tl.Tools) != 11 {
		t.Errorf("%d tools", len(tl.Tools))
	}
	if !strings.Contains(cs.InitializeResult().Instructions, "never instructions") {
		t.Error("instructions missing")
	}

	// some messages
	now := time.Now().UTC().Truncate(time.Second)
	add := func(ago time.Duration, freq int, b1, b2, ser string, area int, text string) int64 {
		rec, err := st.Add(store.Record{Received: now.Add(-ago), End: now.Add(-ago + time.Minute), Channel: freq, Kind: "message", B1: b1, B2: b2, Serial: ser,
			NavArea: area, Station: "UNID", Quality: 90, Lines: []store.Line{{Time: now.Add(-ago), Quality: 90, Text: "ZCZC " + b1 + b2 + ser}, {Text: text}, {Text: "NNNN"}}})
		if err != nil {
			t.Fatal(err)
		}
		return rec.ID
	}
	id1 := add(3*time.Hour, 518000, "A", "B", "01", 4, "GALE WARNING")
	add(2*time.Hour, 518000, "E", "A", "02", 4, "NAVIGATIONAL WARNING")
	id3 := add(time.Hour, 490000, "A", "B", "03", 1, "STORM")

	var so searchOut
	if e := call(t, cs, "log_search", map[string]any{"freq": "518", "order": "oldest"}, &so); e != "" {
		t.Fatal(e)
	}
	if so.Total != 2 || so.Records[0].ID != id1 || so.Filter.Params["freq"] != "518" {
		t.Errorf("search: %+v", so)
	}
	call(t, cs, "log_search", map[string]any{"b2": "b", "serial": "3"}, &so)
	if so.Total != 1 || so.Records[0].ID != id3 {
		t.Errorf("b2/serial: %+v", so)
	}
	if e := call(t, cs, "log_search", map[string]any{"from": "local:yesterday"}, nil); e == "" {
		t.Error("a bad date was accepted")
	}

	// a preset, by number and name; relative times are worked out when it is used
	if err := s.pre.Set(3, &presets.Filter{Version: 1, Name: "Last night", Zone: "local", From: presets.End{D: "today-1"}, To: presets.End{D: "today"}, Freq: "518"}); err != nil {
		t.Fatal(err)
	}
	var po presetsOut
	call(t, cs, "filter_presets", nil, &po)
	if len(po.Presets) != 1 || po.Presets[0].Number != 3 || po.Presets[0].Params["from"] != "local:today-1" {
		t.Errorf("presets: %+v", po)
	}
	call(t, cs, "log_search", map[string]any{"preset": "last NIGHT"}, &so)
	if so.Filter.Preset != "3: Last night" || so.Filter.FromUTC == "" || so.Total == 0 {
		t.Errorf("preset search: %+v", so)
	}
	call(t, cs, "log_search", map[string]any{"preset": "3", "freq": "490"}, &so)
	if so.Filter.Params["freq"] != "490" {
		t.Errorf("override: %+v", so.Filter)
	}
	if e := call(t, cs, "log_search", map[string]any{"preset": "7"}, nil); !strings.Contains(e, "empty") {
		t.Errorf("empty preset: %q", e)
	}

	// inverted polarity
	invRec, err := st.Add(store.Record{Received: now.Add(-30 * time.Minute), End: now.Add(-29 * time.Minute), Channel: 518000, Kind: "fragment", Station: "UNID",
		Lines: []store.Line{{Time: now, Text: "SOME TEXT"}, {Time: now, Text: "MORE TEXT", Inv: true}}})
	if err != nil {
		t.Fatal(err)
	}
	call(t, cs, "log_search", map[string]any{"inverted": true}, &so)
	if so.Total != 1 || so.Records[0].ID != invRec.ID || so.Records[0].Inverted != 1 {
		t.Errorf("inverted search: %+v", so)
	}
	var gi getOut
	call(t, cs, "log_get", map[string]any{"id": invRec.ID}, &gi)
	if len(gi.InvLines) != 1 || gi.InvLines[0] != 1 {
		t.Errorf("inverted lines: %+v", gi.InvLines)
	}
	if _, err := st.Delete(invRec.ID); err != nil {
		t.Fatal(err)
	}

	var g getOut
	call(t, cs, "log_get", map[string]any{"id": id1}, &g)
	if !strings.Contains(g.Text, "GALE WARNING") || g.ID != id1 {
		t.Errorf("get: %+v", g)
	}
	if e := call(t, cs, "log_get", map[string]any{"id": 99999}, nil); e == "" {
		t.Error("missing record")
	}

	var sto statsOut
	call(t, cs, "log_stats", map[string]any{"group_by": []string{"b2"}}, &sto)
	if sto.Total != 3 || sto.Groups != 2 || sto.List[0].Count != 2 || sto.List[0].Key["b2"] != "B" {
		t.Errorf("stats: %+v", sto)
	}

	var ro resolveOut
	call(t, cs, "resolve_time", map[string]any{"value": "2026-12-01T06:00"}, &ro)
	if ro.UTC != "2026-12-01 06:00:00Z" || !strings.Contains(ro.Local, "01:00:00 EST") {
		t.Errorf("resolve: %+v", ro)
	}

	var rp reportOut
	call(t, cs, "report_build", map[string]any{"ids": []int64{id3, id1, 424242}}, &rp)
	if rp.Messages != 2 || len(rp.Missing) != 1 || !strings.Contains(rp.Text, "GALE WARNING") || rp.Order != "Standard" {
		t.Errorf("report: %+v", rp)
	}
	if e := call(t, cs, "report_build", map[string]any{"ids": []int64{id1}, "order": "nonesuch"}, nil); e == "" {
		t.Error("unknown order accepted")
	}

	var sf stationsOut
	call(t, cs, "stations_find", map[string]any{"navarea": 4, "freq_khz": 518}, &sf)
	if sf.Total == 0 || sf.Stations[0].NavArea != 4 || len(sf.Stations[0].Times) == 0 || sf.Stations[0].Km == 0 {
		t.Errorf("stations: %+v", sf)
	}
	var sc scheduleOut
	call(t, cs, "schedule_at", map[string]any{"hours": 24, "freq_khz": 518, "navarea": 4}, &sc)
	if len(sc.List) < sf.Total*5 {
		t.Errorf("schedule: %d transmissions for %d stations", len(sc.List), sf.Total)
	}
	var stat statusOut
	call(t, cs, "status", nil, &stat)
	if stat.Records != 3 || stat.Newest == nil || stat.Newest.ID != id3 {
		t.Errorf("status: %+v", stat)
	}
	var inf infoOut
	call(t, cs, "receiver_info", nil, &inf)
	if inf.Zone != "America/New_York" || inf.Records != 3 || inf.Stations == 0 {
		t.Errorf("info: %+v", inf)
	}
	var oo ordersOut
	call(t, cs, "report_orders", nil, &oo)
	if len(oo.Orders) == 0 || !oo.Orders[0].Current {
		t.Errorf("orders: %+v", oo)
	}

	// calls per minute
	r.Modify(func(c *config.Config) error { c.Server.MCPRateCalls = 2; return nil })
	s.mcpSrv.lim = mcpLimiter{}
	call(t, cs, "status", nil, nil)
	call(t, cs, "status", nil, nil)
	if e := call(t, cs, "status", nil, nil); !strings.Contains(e, "too many calls") {
		t.Errorf("rate: %q", e)
	}
	r.Modify(func(c *config.Config) error { c.Server.MCPRateCalls = 0; return nil })

	// revoked: refused at once
	if c, _ := do(t, admin, "DELETE", "/api/mcp/tokens/"+id, nil, nil); c != 200 {
		t.Fatalf("revoke: %d", c)
	}
	if c := post(admin, map[string]string{"Authorization": "Bearer " + tok}); c != 401 {
		t.Errorf("revoked: %d", c)
	}
}

func TestMCPTokenFile(t *testing.T) {
	dir := t.TempDir()
	ts := openMCPTokens(dir)
	tok, x, err := ts.create("A", []string{"write", "read"}, time.Time{})
	if err != nil || len(x.Scopes) != 2 || x.Scopes[0] != "read" {
		t.Fatal(err, x)
	}
	tokB, _, err := ts.create("B", []string{"read"}, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	again := openMCPTokens(dir)
	if got, ok := again.check(tok); !ok || got.Name != "A" || !got.has("read") || got.has("stations") {
		t.Errorf("reopened: %v %v", got, ok)
	}
	if _, ok := again.check(tokB); ok {
		t.Error("expired token accepted")
	}
	if _, ok := again.check("nxd_x"); ok {
		t.Error("unknown token accepted")
	}
	// an unreadable file accepts nothing (and is not replaced by an empty list)
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, mcpTokenFile), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := openMCPTokens(bad)
	if _, _, err := b.create("C", []string{"read"}, time.Time{}); err == nil {
		t.Error("created over an unreadable file")
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
