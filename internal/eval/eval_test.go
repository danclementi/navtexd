package eval

import (
	"context"
	"encoding/binary"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"navtex/internal/config"
)

func TestDiscover(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"b_422250Hz.wav", "a.wav", "skipme.wav", "c.wav"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}
	m := Manifest{
		Cases: []Case{{Name: "c", Tags: []string{"noise"}}, {Name: "a+notch", Clip: "a.wav", Sets: []string{"x=1"}}},
		Skip:  []string{"skipme.wav"},
	}
	cs, err := Discover(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range cs {
		names = append(names, c.Name)
	}
	want := []string{"a", "a+notch", "b_422250Hz", "c"}
	if len(names) != len(want) {
		t.Fatalf("cases %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("cases %v, want %v", names, want)
		}
	}
	if !cs[3].Has("noise") || cs[3].Clip != "c.wav" {
		t.Errorf("manifest case c: %+v", cs[3])
	}
	if _, err := Discover(dir, Manifest{Cases: []Case{{Name: "x"}, {Name: "x"}}}); err == nil {
		t.Error("a case named twice was accepted")
	}
}

func TestTuning(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "s_500000Hz.json"), []byte(`{"channel_hz":490000,"centre_hz":480000,"kind":"iq"}`), 0o644)
	for _, tc := range []struct {
		c           Case
		khz, centre float64
	}{
		{Case{Clip: "s_500000Hz.wav"}, 490, 480000},                          // from the sidecar
		{Case{Clip: "s_500000Hz.wav", ChannelKHz: 518, CentreHz: 1}, 518, 1}, // the case wins
		{Case{Clip: "x_422250Hz.wav"}, 424, 0},
		{Case{Clip: "x_517000Hz.wav"}, 518, 0},
		{Case{Clip: "x_500000Hz.wav"}, 518, 0},
		{Case{Clip: "noname.wav"}, 518, 0},
	} {
		if k, c := tuning(dir, tc.c); k != tc.khz || c != tc.centre {
			t.Errorf("%+v: channel %v centre %v, want %v %v", tc.c, k, c, tc.khz, tc.centre)
		}
	}
}

func TestCompare(t *testing.T) {
	base := Result{TextHash: "a", Unreadable: 10, Messages: 2, FirstLockS: 5, Unlocks: 1}
	sig := Case{Name: "sig"}
	noise := Case{Name: "n", Tags: []string{"noise"}}
	for _, tc := range []struct {
		name string
		c    Case
		cur  Result
		want string
	}{
		{"identical", sig, base, Same},
		{"text only", sig, Result{TextHash: "b", Unreadable: 11, Messages: 2, FirstLockS: 5.5, Unlocks: 1}, Changed},
		{"more unreadable", sig, Result{TextHash: "b", Unreadable: 20, Messages: 2, FirstLockS: 5, Unlocks: 1}, Worse},
		{"fewer unreadable", sig, Result{TextHash: "b", Unreadable: 2, Messages: 2, FirstLockS: 5, Unlocks: 1}, Better},
		{"lost message", sig, Result{TextHash: "b", Unreadable: 10, Messages: 1, FirstLockS: 5, Unlocks: 1}, Worse},
		{"later lock", sig, Result{TextHash: "b", Unreadable: 10, Messages: 2, FirstLockS: 8, Unlocks: 1}, Worse},
		{"no lock", sig, Result{TextHash: "b", Unreadable: 0, Messages: 2, FirstLockS: -1, Unlocks: 1}, Mixed},
		{"mixed", sig, Result{TextHash: "b", Unreadable: 3, Messages: 2, FirstLockS: 9, Unlocks: 1}, Mixed},
		{"more unlocks", sig, Result{TextHash: "b", Unreadable: 10, Messages: 2, FirstLockS: 5, Unlocks: 4}, Worse},
	} {
		if v, notes := Compare(tc.c, base, tc.cur, DefaultTolerance); v != tc.want {
			t.Errorf("%s: %s (%v), want %s", tc.name, v, notes, tc.want)
		}
	}
	nb := Result{TextHash: "a", FirstLockS: -1}
	if v, _ := Compare(noise, nb, Result{TextHash: "b", Chars: 40, FirstLockS: 3}, DefaultTolerance); v != Worse {
		t.Errorf("text from a noise clip: %s, want worse", v)
	}
	if v, _ := Compare(sig, nb, Result{TextHash: "b", Chars: 40, FirstLockS: 3}, DefaultTolerance); v != Better {
		t.Errorf("a lock on a clip that had none: %s, want better", v)
	}
}

func TestFirstDifference(t *testing.T) {
	if FirstDifference("a\nb", "a\nb") != "" {
		t.Error("equal texts differ")
	}
	if d := FirstDifference("a\nb\nc", "a\nB\nc"); d == "" || d[:6] != "line 2" {
		t.Errorf("difference %q", d)
	}
}

func TestBaselineRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.json")
	b, err := LoadBaseline(p)
	if err != nil || len(b.Cases) != 0 {
		t.Fatalf("missing baseline: %v %v", b, err)
	}
	b.Cases["x"] = Result{Chars: 5, TextHash: "h", FirstLockS: -1}
	if err := b.Save(p); err != nil {
		t.Fatal(err)
	}
	c, err := LoadBaseline(p)
	if err != nil || c.Cases["x"] != b.Cases["x"] {
		t.Errorf("round trip: %v %v", c, err)
	}
}

// A recording of noise decodes to nothing, and Run reports it without an error.
func TestRunNoise(t *testing.T) {
	dir := t.TempDir()
	const rate, secs = 48000, 6
	r := rand.New(rand.NewSource(1))
	data := make([]byte, 0, 2*rate*secs)
	for i := 0; i < rate*secs; i++ {
		data = binary.LittleEndian.AppendUint16(data, uint16(int16(r.NormFloat64()*3000)))
	}
	hdr := make([]byte, 0, 44)
	hdr = append(hdr, "RIFF"...)
	hdr = binary.LittleEndian.AppendUint32(hdr, uint32(36+len(data)))
	hdr = append(hdr, "WAVEfmt "...)
	hdr = binary.LittleEndian.AppendUint32(hdr, 16)
	hdr = binary.LittleEndian.AppendUint16(hdr, 1)
	hdr = binary.LittleEndian.AppendUint16(hdr, 1)
	hdr = binary.LittleEndian.AppendUint32(hdr, rate)
	hdr = binary.LittleEndian.AppendUint32(hdr, 2*rate)
	hdr = binary.LittleEndian.AppendUint16(hdr, 2)
	hdr = binary.LittleEndian.AppendUint16(hdr, 16)
	hdr = append(hdr, "data"...)
	hdr = binary.LittleEndian.AppendUint32(hdr, uint32(len(data)))
	if err := os.WriteFile(filepath.Join(dir, "noise.wav"), append(hdr, data...), 0o644); err != nil {
		t.Fatal(err)
	}
	c := Case{Name: "noise", Clip: "noise.wav", ChannelKHz: 518, CentreHz: 516800, Tags: []string{"noise"}}
	res, text, err := Run(context.Background(), dir, c, config.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Chars != 0 || res.Messages != 0 || res.FirstLockS >= 0 || text != "" {
		t.Errorf("noise decoded to %d characters, %d messages, lock at %v", res.Chars, res.Messages, res.FirstLockS)
	}
	if res.Seconds < secs-1 || res.TextHash == "" {
		t.Errorf("result %+v", res)
	}
	if _, _, err := Run(context.Background(), dir, c, config.Default(), []string{"no.such.option=1"}); err == nil {
		t.Error("an unknown option was accepted")
	}
}

func TestCountWords(t *testing.T) {
	for _, tc := range []struct {
		text string
		want int
	}{
		{"", 0},
		{"BERMUDA ARE ADVISED TO KEEP A MINIMUM", 3}, // BERMUDA ADVISED MINIMUM (short words do not count)
		{"?34.7$- -43 -$=8'3$ 59 (330 - .8,8.7.", 0}, // the same in figures
		{"WARNING, warning WARNINGXQZ", 2},           // punctuation and case do not matter; unknown words do not count
	} {
		if got := CountWords(tc.text); got != tc.want {
			t.Errorf("CountWords(%q) = %d, want %d", tc.text, got, tc.want)
		}
	}
}
