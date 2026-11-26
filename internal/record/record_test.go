package record

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"navtex/internal/clip"
)

func readWAV(t *testing.T, path string) (rate int, frames []complex64) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b[0:4]) != "RIFF" || string(b[8:16]) != "WAVEfmt " || binary.LittleEndian.Uint16(b[20:]) != 3 || binary.LittleEndian.Uint16(b[22:]) != 2 {
		t.Fatalf("%s: not a stereo float WAV", path)
	}
	rate = int(binary.LittleEndian.Uint32(b[24:]))
	n := int(binary.LittleEndian.Uint32(b[40:]))
	if n != len(b)-44 || int(binary.LittleEndian.Uint32(b[4:])) != 36+n {
		t.Fatalf("%s: header says %d data bytes, file has %d", path, n, len(b)-44)
	}
	for i := 0; i+8 <= n; i += 8 {
		re := math.Float32frombits(binary.LittleEndian.Uint32(b[44+i:]))
		im := math.Float32frombits(binary.LittleEndian.Uint32(b[48+i:]))
		frames = append(frames, complex(re, im))
	}
	return
}

func signal(n, from int) []complex128 {
	x := make([]complex128, n)
	for i := range x {
		k := float64(from + i)
		x[i] = complex(math.Sin(k*0.01), 0.5*math.Cos(k*0.013))
	}
	return x
}

func TestSegmentsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	r, err := Open(Config{Dir: dir, Rate: 4000, ChannelHz: 518000, Channel: 1, Name: "Channel 1", Software: "test", SegmentS: 2})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 26, 18, 0, 10, 0, time.UTC)
	var all []complex128
	// blocks of an awkward size, 5.3 s in all: three segments (2 s, 2 s, 1.3 s)
	for sent := 0; sent < 21200; {
		n := min(997, 21200-sent)
		x := signal(n, sent)
		all = append(all, x...)
		sent += n
		now = now.Add(time.Duration(float64(n) / 4000 * float64(time.Second)))
		r.Write(x, now)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "rec_*_ch1_518000Hz.wav"))
	if len(files) != 3 {
		t.Fatalf("%d files, want 3: %v", len(files), files)
	}
	var got []complex64
	for i, f := range files {
		rate, fr := readWAV(t, f)
		if rate != 4000 {
			t.Errorf("%s: rate %d", f, rate)
		}
		if i < 2 && len(fr) != 8000 {
			t.Errorf("%s: %d frames, want 8000", f, len(fr))
		}
		got = append(got, fr...)
		m, ok := clip.ReadMeta(f)
		if !ok || m.Kind != "iq" || m.CentreHz != 518000 || m.ChannelHz != 518000 || m.Frames != len(fr) || m.Channel != 1 || m.SampleRate != 4000 {
			t.Errorf("%s: sidecar %+v ok=%v", f, m, ok)
		}
	}
	if len(got) != len(all) {
		t.Fatalf("%d frames in the files, %d written", len(got), len(all))
	}
	for i, v := range all {
		if got[i] != complex(float32(real(v)), float32(imag(v))) {
			t.Fatalf("frame %d: %v, wrote %v", i, got[i], v)
		}
	}
	// the first file starts at the wall-clock time of its first sample
	m, _ := clip.ReadMeta(files[0])
	if !strings.HasPrefix(m.StartUTC, "2026-11-26 18:00:10") {
		t.Errorf("start %s", m.StartUTC)
	}
	st := r.Status()
	if !st.On || st.Seconds < 5.2 || st.Seconds > 5.4 {
		t.Errorf("status %+v", st)
	}
}

// A file is valid while it is still being written, to within the last half minute.
func TestHeaderCurrentWhileWriting(t *testing.T) {
	dir := t.TempDir()
	r, _ := Open(Config{Dir: dir, Rate: 4000, ChannelHz: 518000, SegmentS: 3600})
	now := time.Now()
	for i := 0; i < 40; i++ { // 40 s
		r.Write(signal(4000, i*4000), now)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.wav"))
	b, _ := os.ReadFile(files[0])
	n := int(binary.LittleEndian.Uint32(b[40:]))
	if n < 30*4000*8 || n > len(b)-44 {
		t.Errorf("header says %d bytes, %d on disk", n, len(b)-44)
	}
	r.Close()
}

func TestStopsWhenDiskIsFull(t *testing.T) {
	defer func(f func(string) (int64, bool)) { FreeBytes = f }(FreeBytes)
	free := int64(100e9)
	FreeBytes = func(string) (int64, bool) { return free, true }
	dir := t.TempDir()
	r, err := Open(Config{Dir: dir, Rate: 4000, ChannelHz: 518000, SegmentS: 100, MinFreeBytes: 5e9})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	r.Write(signal(4000*70, 0), now) // 70 s: the 60 s check comes up
	if !r.Status().On {
		t.Fatal("stopped with plenty of space")
	}
	free = 1e9
	r.Write(signal(4000*70, 0), now)
	st := r.Status()
	if st.On || !strings.Contains(st.Err, "free") {
		t.Errorf("status %+v", st)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.wav"))
	if len(files) != 1 {
		t.Fatalf("%v", files)
	}
	if _, fr := readWAV(t, files[0]); len(fr) < 4000*70 { // what was recorded is complete and valid
		t.Errorf("%d frames kept", len(fr))
	}
	// and it will not start when there is no room
	if _, err := Open(Config{Dir: t.TempDir(), Rate: 4000, ChannelHz: 518000, MinFreeBytes: 5e9}); err == nil {
		t.Error("opened with 1 GB free and a 5 GB limit")
	}
}

func TestMaxBytesRemovesOldestFiles(t *testing.T) {
	dir := t.TempDir()
	seg := int64(2 * 4000 * 8) // 2 s segments
	r, _ := Open(Config{Dir: dir, Rate: 4000, ChannelHz: 518000, SegmentS: 2, MaxBytes: 3*seg + 1000})
	now := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 6; i++ { // six segments
		now = now.Add(2 * time.Second)
		r.Write(signal(8000, 0), now)
	}
	r.Close()
	files, _ := filepath.Glob(filepath.Join(dir, "*.wav"))
	if len(files) > 4 || len(files) < 3 {
		t.Errorf("%d files kept: %v", len(files), files)
	}
	if js, _ := filepath.Glob(filepath.Join(dir, "*.json")); len(js) != len(files) {
		t.Errorf("%d sidecars for %d files", len(js), len(files))
	}
	if !strings.Contains(files[len(files)-1], "T000010Z") { // the newest is always there
		t.Errorf("newest file missing: %v", files)
	}
}

func TestOpenErrors(t *testing.T) {
	if _, err := Open(Config{Dir: "", Rate: 4000}); err == nil {
		t.Error("no folder accepted")
	}
	f := filepath.Join(t.TempDir(), "file")
	os.WriteFile(f, nil, 0o644)
	if _, err := Open(Config{Dir: filepath.Join(f, "sub"), Rate: 4000}); err == nil {
		t.Error("a folder under a file accepted")
	}
}

func TestSidecarIsJSON(t *testing.T) {
	dir := t.TempDir()
	r, _ := Open(Config{Dir: dir, Rate: 4000, ChannelHz: 490000, Settings: json.RawMessage(`{"a":1}`), SegmentS: 10})
	r.Write(signal(4000, 0), time.Now())
	r.Close()
	js, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	b, _ := os.ReadFile(js[0])
	var m clip.Meta
	if err := json.Unmarshal(b, &m); err != nil || m.ChannelHz != 490000 || strings.Join(strings.Fields(string(m.Settings)), "") != `{"a":1}` || m.Seconds != 1 {
		t.Errorf("%v %+v", err, m)
	}
}

// Two channels on the same frequency (two receivers) record into different files.
func TestSameFrequencyTwoChannels(t *testing.T) {
	dir := t.TempDir()
	var rs []*Recorder
	for ch := 1; ch <= 2; ch++ {
		r, err := Open(Config{Dir: dir, Rate: 4000, ChannelHz: 518000, Channel: ch, SegmentS: 3600})
		if err != nil {
			t.Fatal(err)
		}
		rs = append(rs, r)
	}
	x := make([]complex128, 4000)
	for _, r := range rs {
		r.Write(x, time.Now())
		r.Close()
	}
	files, _ := filepath.Glob(filepath.Join(dir, "rec_*.wav"))
	if len(files) != 2 {
		t.Fatalf("files: %v", files)
	}
}
