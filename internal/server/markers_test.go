package server

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// The marker scan of the Review tab (web/markers.js) is checked with node when it is installed.
func TestMarkerScan(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	js, _ := filepath.Abs("web/markers.js")
	type hit struct {
		S, E int
		P    string
	}
	cases := []struct {
		in   string
		want []hit
	}{
		{"", nil},
		{"ZCZC SA38", []hit{{0, 4, "ZCZC"}}},
		{"NNNN", []hit{{0, 4, "NNNN"}}},
		{"+:+:", []hit{{0, 4, "+:+:"}}},
		{",,,,", []hit{{0, 4, ",,,,"}}},
		{"ZC~C", []hit{{0, 4, "ZCZC"}}}, // an unreadable character is not a mismatch
		{"NN*N", []hit{{0, 4, "NNNN"}}}, //
		{"~~ZC", nil},                   // two right characters are not enough
		{"~~~~", nil},                   // nor are no right characters
		{"Z~~C", nil},
		// the examples of the user who asked for this
		{"AGH~7CZCP}J", []hit{{4, 8, "ZCZC"}}},
		{"AGH~ZCLCP}J", []hit{{4, 8, "ZCZC"}}},
		{"AGH~ZJFZCP}J", nil},
		{"NNNE", []hit{{0, 4, "NNNN"}}},
		{",,,;", []hit{{0, 4, ",,,,"}}},
		{"ZC ZC", nil},                  // two right characters
		{"ZC C", []hit{{0, 4, "ZCZC"}}}, // a blank can be a damaged letter
		{"NNN ", []hit{{0, 4, "NNNN"}}},
		{"ANNNN", []hit{{1, 5, "NNNN"}}}, // the exact one wins over an earlier damaged one
		{"NNNNN", []hit{{0, 4, "NNNN"}}}, // overlapping hits: the earlier one
		{"NNNNNNNN", []hit{{0, 4, "NNNN"}, {4, 8, "NNNN"}}},
		{"XXNNNNNE", []hit{{2, 6, "NNNN"}}}, // (the damaged NNNE overlaps the exact one: the exact one wins)
		{"ZCZC NNNN", []hit{{0, 4, "ZCZC"}, {5, 9, "NNNN"}}},
		{"é~ZCZC", []hit{{2, 6, "ZCZC"}}},
	}
	in := make([]string, len(cases))
	for i, c := range cases {
		in[i] = c.in
	}
	arg, _ := json.Marshal(in)
	script := `const m=require(process.argv[1]);const cs=JSON.parse(process.argv[2]);` +
		`console.log(JSON.stringify(cs.map(c=>m.findMarkers(c).map(h=>({S:h.s,E:h.e,P:h.p})))))`
	out, err := exec.Command(node, "-e", script, js, string(arg)).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got [][]hit
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for i, c := range cases {
		if len(c.want) == 0 && len(got[i]) == 0 {
			continue
		}
		if !reflect.DeepEqual(got[i], c.want) {
			t.Errorf("%q: got %v, want %v", c.in, got[i], c.want)
		}
	}
}
