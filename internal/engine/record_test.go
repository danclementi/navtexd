package engine

import (
	"encoding/binary"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"navtex/internal/clip"
	"navtex/internal/config"
	"navtex/internal/iq"
)

func noiseBlock(r *rand.Rand, n int) []complex64 {
	x := make([]complex64, n)
	for i := range x {
		x[i] = complex(float32(r.NormFloat64()*0.1), float32(r.NormFloat64()*0.1))
	}
	return x
}

func wavFrames(t *testing.T, path string) int {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	n := int(binary.LittleEndian.Uint32(b[40:]))
	if n != len(b)-44 {
		t.Fatalf("%s: header says %d bytes, %d on disk", path, n, len(b)-44)
	}
	return n / 8
}

// The record setting starts and stops the recording of the signal after the down-converter, at once.
func TestRecordingFollowsTheSetting(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	var status []string
	var last *Meters
	e, err := New(48000, 518000, iq.IQ, cfg, Handlers{
		Rec:    RecordSetup{Dir: dir, Channel: 1, Software: "test"},
		Status: func(s string) { status = append(status, s) },
		Meters: func(m Meters) { c := m; last = &c },
	})
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewSource(1))
	feed := func(sec int) {
		for i := 0; i < sec*3; i++ {
			e.Process(noiseBlock(r, 16000)) // 1/3 s
		}
	}
	feed(2)
	if files, _ := filepath.Glob(filepath.Join(dir, "recordings", "*.wav")); len(files) != 0 || (last != nil && last.Rec != nil) {
		t.Fatalf("recorded while the setting is off: %v", files)
	}
	cfg.Record.Enabled = true
	e.Reconfigure(cfg)
	feed(10)
	if last == nil || last.Rec == nil || !last.Rec.On || last.Rec.Seconds < 8 {
		t.Fatalf("meters while recording: %+v", last)
	}
	cfg.Record.Enabled = false
	e.Reconfigure(cfg)
	files, _ := filepath.Glob(filepath.Join(dir, "recordings", "rec_*_ch1_518000Hz.wav"))
	if len(files) != 1 {
		t.Fatalf("files: %v", files)
	}
	rate := e.front.OutputRate()
	if fr := wavFrames(t, files[0]); math.Abs(float64(fr)-10*rate) > 0.01*10*rate+200 {
		t.Errorf("%d frames for 10 s at %.0f Hz", fr, rate)
	}
	m, ok := clip.ReadMeta(files[0])
	if !ok || m.CentreHz != 518000 || m.Kind != "iq" || m.SampleRate != rate || m.Software != "test" || len(m.Settings) != 0 && m.Settings[0] != '{' {
		t.Errorf("sidecar %+v ok=%v", m, ok)
	}
	feed(1)
	if last.Rec != nil {
		t.Errorf("meters after stopping: %+v", last.Rec)
	}
	joined := strings.Join(status, "\n")
	if !strings.Contains(joined, "recording the signal") || !strings.Contains(joined, "recording stopped") {
		t.Errorf("status lines: %q", joined)
	}
}

// An engine without a folder (a file replay) never records, whatever the setting says.
func TestNoRecordingWithoutFolder(t *testing.T) {
	cfg := config.Default()
	cfg.Record.Enabled = true
	e, err := New(48000, 518000, iq.IQ, cfg, Handlers{})
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewSource(2))
	for i := 0; i < 6; i++ {
		e.Process(noiseBlock(r, 16000))
	}
	if e.rec != nil {
		t.Error("recording without a folder")
	}
}

// A recording that cannot start (here: not enough free space) says so and does not start again until the setting is
// switched off and on.
func TestRecordingThatCannotStart(t *testing.T) {
	cfg := config.Default()
	cfg.Record = config.Record{Enabled: true, Dir: "recordings", SegmentMinutes: 60, MinFreeGB: 1e9} // an absurd limit
	var status []string
	var last *Meters
	e, err := New(48000, 518000, iq.IQ, cfg, Handlers{Rec: RecordSetup{Dir: t.TempDir(), Channel: 1},
		Status: func(s string) { status = append(status, s) }, Meters: func(m Meters) { c := m; last = &c }})
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewSource(3))
	for i := 0; i < 9; i++ {
		e.Process(noiseBlock(r, 16000))
	}
	if e.rec != nil {
		t.Skip("free space cannot be read on this system")
	}
	if !strings.Contains(strings.Join(status, "\n"), "recording not started") || last == nil || last.Rec == nil || last.Rec.Err == "" || last.Rec.On {
		t.Errorf("status %q meters %+v", status, last)
	}
	n := len(status)
	e.Reconfigure(cfg) // the same setting again: no new attempt
	if len(status) != n {
		t.Errorf("tried again: %q", status[n:])
	}
}
