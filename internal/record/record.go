// Package record writes the signal after the down-converter (complex baseband at about 4 kHz) to disk, continuously, as
// a series of stereo WAV files (I left, Q right, 32-bit float). A day of one channel is about 2.7 GB, so the files are
// cut into segments (an hour by default) and the recorder watches the free space. The files are a source for
// the decoder like any other: a recording replays through the program with the channel frequency as its centre
// frequency (the sidecar says so), and a stretch of it can be cut out as a clip.
package record

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"navtex/internal/atomicfile"
	"navtex/internal/clip"
)

// Config says what to record and where.
type Config struct {
	Dir          string                 // folder of this channel's files (created)
	Rate         float64                // sample rate of the signal, Hz
	ChannelHz    float64                // channel frequency; the window is centred on it
	Channel      int                    // 1 = first channel
	Name         string                 // name of the channel, for the sidecar
	Software     string                 // for the sidecar
	Settings     json.RawMessage        // the decoding settings in force, for the sidecar (optional)
	SettingsFn   func() json.RawMessage // asked for them at the start of every segment instead, when set
	SegmentS     float64                // seconds per file
	MinFreeBytes int64                  // stop recording when less than this is free on the disk (0 = do not look)
	MaxBytes     int64                  // delete the oldest files of this channel beyond this total (0 = keep all)
}

// Status is what the recorder can say about itself.
type Status struct {
	On      bool    `json:"on"`
	Seconds float64 `json:"seconds"` // recorded since it started
	Bytes   int64   `json:"bytes"`   // written since it started
	File    string  `json:"file,omitempty"`
	Err     string  `json:"err,omitempty"` // why it stopped, if it did
}

// FreeBytes tells how much space is free on the disk holding path; ok is false when that is not known. A variable so
// that tests can replace it.
var FreeBytes = freeBytes

const (
	headerBytes   = 44
	frameBytes    = 8 // I and Q as float32
	headerEveryS  = 30
	diskCheckEveS = 60
)

// Recorder writes the segments. Write is called from one goroutine; Status may be called from any.
type Recorder struct {
	cfg Config

	mu     sync.Mutex
	f      *os.File
	w      *bufio.Writer
	file   string
	meta   clip.Meta
	frames int64 // in the open segment
	segMax int64 // frames per segment
	total  int64 // frames since the start
	err    error
	buf    []byte
	hdrAt  int64 // frames at the last header update
	diskAt int64
}

// Open prepares a recorder; nothing is written before the first Write.
func Open(cfg Config) (*Recorder, error) {
	if cfg.Rate <= 0 || cfg.Dir == "" {
		return nil, errors.New("record: no sample rate or folder")
	}
	if cfg.SegmentS <= 0 {
		cfg.SegmentS = 3600
	}
	if err := os.MkdirAll(cfg.Dir, 0o755); err != nil {
		return nil, err
	}
	r := &Recorder{cfg: cfg, segMax: int64(cfg.SegmentS * cfg.Rate)}
	if r.segMax < 1 {
		r.segMax = 1
	}
	if err := r.checkDisk(0); err != nil {
		return nil, err
	}
	return r, nil
}

// Name is the base file name (without extension) of a segment starting at t. The channel number is in it because two
// channels can be on the same frequency (two receivers, two antennas).
func Name(t time.Time, channel int, channelHz float64) string {
	return fmt.Sprintf("rec_%s_ch%d_%.0fHz", t.UTC().Format("20060102T150405Z"), channel, channelHz)
}

// Write appends a block of baseband samples; now is the wall-clock time of the end of the block. After an error (disk
// full, no write access) the recorder stops and Status reports why.
func (r *Recorder) Write(x []complex128, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return
	}
	for len(x) > 0 {
		if r.f == nil {
			start := now.Add(-time.Duration(float64(len(x)) / r.cfg.Rate * float64(time.Second)))
			if err := r.openSegment(start); err != nil {
				r.fail(err)
				return
			}
		}
		n := len(x)
		if room := r.segMax - r.frames; int64(n) > room {
			n = int(room)
		}
		if err := r.put(x[:n]); err != nil {
			r.fail(err)
			return
		}
		x = x[n:]
		if r.frames >= r.segMax {
			if err := r.closeSegment(); err != nil {
				r.fail(err)
				return
			}
		}
	}
	if r.f != nil {
		if r.frames-r.hdrAt >= int64(headerEveryS*r.cfg.Rate) {
			if err := r.updateHeader(); err != nil {
				r.fail(err)
			}
		}
		if r.total-r.diskAt >= int64(diskCheckEveS*r.cfg.Rate) {
			if err := r.checkDisk(0); err != nil {
				r.fail(err)
			}
		}
	}
}

func (r *Recorder) fail(err error) {
	r.err = err
	if r.f != nil {
		_ = r.closeSegment()
	}
}

// checkDisk looks at the free space (and, at a new segment, makes room under MaxBytes).
func (r *Recorder) checkDisk(segBytes int64) error {
	r.diskAt = r.total
	if r.cfg.MaxBytes > 0 {
		r.prune(segBytes)
	}
	if r.cfg.MinFreeBytes > 0 {
		if free, ok := FreeBytes(r.cfg.Dir); ok && free-segBytes < r.cfg.MinFreeBytes {
			return fmt.Errorf("recording stopped: only %.1f GB free on the disk (the limit is %.1f GB)", float64(free)/1e9, float64(r.cfg.MinFreeBytes)/1e9)
		}
	}
	return nil
}

// prune deletes the oldest segments of this channel until the total, with one more segment, fits MaxBytes.
func (r *Recorder) prune(segBytes int64) {
	files, _ := filepath.Glob(filepath.Join(r.cfg.Dir, fmt.Sprintf("rec_*_ch%d_%.0fHz.wav", r.cfg.Channel, r.cfg.ChannelHz)))
	sort.Strings(files) // the names sort by time
	sizes := make([]int64, len(files))
	var sum int64
	for i, f := range files {
		if st, err := os.Stat(f); err == nil {
			sizes[i] = st.Size()
			sum += sizes[i]
		}
	}
	for i := 0; i < len(files)-1 && sum+segBytes > r.cfg.MaxBytes; i++ { // the newest file stays
		if f := files[i]; f != r.file {
			if os.Remove(f) == nil {
				_ = os.Remove(strings.TrimSuffix(f, ".wav") + ".json")
				sum -= sizes[i]
			}
		}
	}
}

func (r *Recorder) openSegment(start time.Time) error {
	segBytes := r.segMax*frameBytes + headerBytes
	if err := r.checkDisk(segBytes); err != nil {
		return err
	}
	base := Name(start, r.cfg.Channel, r.cfg.ChannelHz)
	path := filepath.Join(r.cfg.Dir, base+".wav")
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	r.f, r.file = f, path
	r.w = bufio.NewWriterSize(f, 256<<10)
	r.frames, r.hdrAt = 0, 0
	r.meta = clip.Meta{
		StartUTC: start.UTC().Format(clip.TimeFormat), SampleRate: r.cfg.Rate, Kind: "iq",
		CentreHz: r.cfg.ChannelHz, ChannelHz: r.cfg.ChannelHz, Autotune: true, Software: r.cfg.Software,
		Channel: r.cfg.Channel, Settings: r.cfg.Settings,
		Note: "continuous recording of the signal after the down-converter (window centred on the channel frequency)",
	}
	if r.cfg.Name != "" {
		r.meta.Note += ": " + r.cfg.Name
	}
	if r.cfg.SettingsFn != nil {
		r.meta.Settings = r.cfg.SettingsFn()
	}
	if _, err := r.w.Write(wavHeader(0, uint32(r.cfg.Rate+0.5))); err != nil {
		return err
	}
	return r.writeMeta()
}

func (r *Recorder) writeMeta() error {
	r.meta.Frames = int(r.frames)
	r.meta.Seconds = math.Round(float64(r.frames)/r.cfg.Rate*10) / 10
	js, _ := json.MarshalIndent(r.meta, "", "  ")
	return atomicfile.Write(strings.TrimSuffix(r.file, ".wav")+".json", append(js, '\n'), 0o644) // (rewritten while recording: a crash leaves the last whole one)
}

func wavHeader(dataBytes uint32, rate uint32) []byte {
	hdr := make([]byte, headerBytes)
	copy(hdr[0:], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:], 36+dataBytes)
	copy(hdr[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(hdr[16:], 16)
	binary.LittleEndian.PutUint16(hdr[20:], 3) // IEEE float
	binary.LittleEndian.PutUint16(hdr[22:], 2)
	binary.LittleEndian.PutUint32(hdr[24:], rate)
	binary.LittleEndian.PutUint32(hdr[28:], rate*frameBytes)
	binary.LittleEndian.PutUint16(hdr[32:], frameBytes)
	binary.LittleEndian.PutUint16(hdr[34:], 32)
	copy(hdr[36:], "data")
	binary.LittleEndian.PutUint32(hdr[40:], dataBytes)
	return hdr
}

func (r *Recorder) put(x []complex128) error {
	if need := len(x) * frameBytes; cap(r.buf) < need {
		r.buf = make([]byte, need)
	}
	b := r.buf[:len(x)*frameBytes]
	for i, v := range x {
		binary.LittleEndian.PutUint32(b[8*i:], math.Float32bits(float32(real(v))))
		binary.LittleEndian.PutUint32(b[8*i+4:], math.Float32bits(float32(imag(v))))
	}
	if _, err := r.w.Write(b); err != nil {
		return err
	}
	r.frames += int64(len(x))
	r.total += int64(len(x))
	return nil
}

// updateHeader makes the file valid up to the frames written so far (a crash then loses at most the buffered tail).
func (r *Recorder) updateHeader() error {
	if err := r.w.Flush(); err != nil {
		return err
	}
	if _, err := r.f.WriteAt(wavHeader(uint32(r.frames*frameBytes), uint32(r.cfg.Rate+0.5)), 0); err != nil {
		return err
	}
	r.hdrAt = r.frames
	return nil
}

func (r *Recorder) closeSegment() error {
	err := r.updateHeader()
	if cerr := r.f.Close(); err == nil {
		err = cerr
	}
	r.f, r.w = nil, nil
	if merr := r.writeMeta(); err == nil {
		err = merr
	}
	return err
}

// Close finishes the open segment.
func (r *Recorder) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	return r.closeSegment()
}

// Status reports what has been recorded.
func (r *Recorder) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := Status{On: r.err == nil, Seconds: float64(r.total) / r.cfg.Rate, Bytes: r.total * frameBytes}
	if r.file != "" {
		s.File = filepath.Base(r.file)
	}
	if r.err != nil {
		s.Err = r.err.Error()
	}
	return s
}
