// Package eval runs the decoder over a directory of saved clips and compares what comes out with a stored baseline.
// It is the safety net for changes to the signal chain: a change that helps one clip and hurts another shows up here.
package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"navtex/internal/autocorr"
	"navtex/internal/config"
	"navtex/internal/pipeline"
	"navtex/internal/source"
	"navtex/internal/textmark"
)

// Case is one run of the decoder: a clip, how to tune to it and which options differ from the defaults. A clip can
// appear in several cases (the same clip with a notch of 10, 20 and 40 Hz, say).
type Case struct {
	Name       string   `json:"name"`                  // unique; the key in the baseline
	Clip       string   `json:"clip,omitempty"`        // WAV file in the clips directory (default: Name + ".wav")
	ChannelKHz float64  `json:"channel_khz,omitempty"` // 0 = from the clip's .json file, else 424 near that centre frequency, else 518
	CentreHz   float64  `json:"centre_hz,omitempty"`   // I/Q centre or real-audio LO; 0 = from the .json file or the file name
	Sets       []string `json:"sets,omitempty"`        // option=value, as for navtex -set
	Tags       []string `json:"tags,omitempty"`        // "noise": a recording without a signal (nothing should be decoded)
	Note       string   `json:"note,omitempty"`
}

// Has reports whether the case carries the tag.
func (c Case) Has(tag string) bool {
	for _, t := range c.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// Manifest lists the cases that need more than the automatic treatment (a clip without any case gets one of its own).
type Manifest struct {
	Cases []Case   `json:"cases"`
	Skip  []string `json:"skip,omitempty"` // clip file names to leave out
}

// LoadManifest reads a manifest file; a missing file is an empty manifest.
func LoadManifest(path string) (Manifest, error) {
	var m Manifest
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

var centreInName = regexp.MustCompile(`_(\d+)Hz\.wav$`)

// Discover returns the cases to run: those of the manifest, then one automatic case for every clip in dir that no
// manifest case is named after. Cases are ordered by name.
func Discover(dir string, m Manifest) ([]Case, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.wav"))
	if err != nil {
		return nil, err
	}
	skip := map[string]bool{}
	for _, s := range m.Skip {
		skip[s] = true
	}
	var cases []Case
	named := map[string]bool{}
	for _, c := range m.Cases {
		if c.Name == "" {
			return nil, fmt.Errorf("manifest: a case without a name")
		}
		if named[c.Name] {
			return nil, fmt.Errorf("manifest: case %q twice", c.Name)
		}
		named[c.Name] = true
		if c.Clip == "" {
			c.Clip = c.Name + ".wav"
		}
		if !skip[c.Clip] {
			cases = append(cases, c)
		}
	}
	for _, f := range files {
		clip := filepath.Base(f)
		name := strings.TrimSuffix(clip, ".wav")
		if skip[clip] || named[name] {
			continue
		}
		cases = append(cases, Case{Name: name, Clip: clip})
	}
	sort.SliceStable(cases, func(i, j int) bool { return cases[i].Name < cases[j].Name })
	return cases, nil
}

// sidecar is what the program writes beside a clip it saved.
type sidecar struct {
	Settings  json.RawMessage `json:"settings"`
	ChannelHz float64         `json:"channel_hz"`
	CentreHz  float64         `json:"centre_hz"`
	Kind      string          `json:"kind"`
}

// tuning works out the channel (kHz) and centre frequency (Hz, 0 = leave to the file name) of a case.
func tuning(dir string, c Case) (khz, centre float64) {
	khz, centre = c.ChannelKHz, c.CentreHz
	var sc sidecar
	if b, err := os.ReadFile(filepath.Join(dir, strings.TrimSuffix(c.Clip, ".wav")+".json")); err == nil {
		_ = json.Unmarshal(b, &sc)
	}
	if khz == 0 && sc.ChannelHz > 0 {
		khz = sc.ChannelHz / 1e3
	}
	if centre == 0 && sc.Kind == "iq" && sc.CentreHz > 0 {
		centre = sc.CentreHz
	}
	if khz == 0 { // 424 kHz (Japan) when the centre frequency is near it, else 518 kHz; the others need a manifest entry
		hz := centre
		if m := centreInName.FindStringSubmatch(c.Clip); hz == 0 && m != nil {
			hz, _ = strconv.ParseFloat(m[1], 64)
		}
		khz = 518
		if math.Abs(hz-424e3) < 60e3 {
			khz = 424
		}
	}
	return khz, centre
}

// Result is what one case produced. Everything in it is a count or a time, so two runs can be compared.
type Result struct {
	Seconds    float64 `json:"seconds"`
	Chars      int     `json:"chars"`      // decoded characters, white space not counted
	Unreadable int     `json:"unreadable"` // of them unreadable ('~', or a figure mark: textmark.IsUnreadable)
	Messages   int     `json:"messages"`   // complete messages (ZCZC .. NNNN)
	Words      int     `json:"words"`      // letter-only words of 5..16 letters that are in the maritime vocabulary (autocorr)
	MessageIDs string  `json:"message_ids,omitempty"`
	Locked     int64   `json:"locked_symbols"`
	CarrierS   float64 `json:"carrier_found_s"` // stream time of the first carrier found, -1 = never
	FirstLockS float64 `json:"first_lock_s"`    // stream time of the first framing lock, -1 = never
	Locks      int     `json:"locks"`
	Unlocks    int     `json:"unlocks"`
	BlankedPct float64 `json:"blanked_pct"`
	TextHash   string  `json:"text_hash"`
	TextRunes  int     `json:"text_runes"`
}

// Run decodes one case and returns its result and the decoded text. base holds the options every case starts from
// (usually config.Default()); extra are further option=value settings applied after those of the case.
func Run(ctx context.Context, dir string, c Case, base config.Config, extra []string) (Result, string, error) {
	return RunWith(ctx, dir, c, base, extra, false)
}

// RunWith is Run that can also apply the receiver and decoder settings saved in the clip's .json (saved), so that a
// recording replays as the live decoder ran it. They come before the case's own sets and the extra ones.
func RunWith(ctx context.Context, dir string, c Case, base config.Config, extra []string, saved bool) (Result, string, error) {
	return RunAt(ctx, dir, c, base, extra, saved, 0)
}

// RunAt is RunWith with the first skip of the recording left out (the decoder starts that much later into the clip, and
// the clip's start time moves on by as much). Decoding the same clip from a few different starts shows how much of a
// difference between two runs is the change being measured and how much is where the blocks of the signal chain fall.
func RunAt(ctx context.Context, dir string, c Case, base config.Config, extra []string, saved bool, skip time.Duration) (Result, string, error) {
	cfg := base
	khz, centre := tuning(dir, c)
	cfg.Input.Source = "file"
	set := func(path, val string) error { return config.Set(&cfg, path, val) }
	if err := set("input.file.path", filepath.Join(dir, c.Clip)); err != nil {
		return Result{}, "", err
	}
	if err := set("channel.frequency_hz", fmt.Sprint(khz*1e3)); err != nil {
		return Result{}, "", err
	}
	if err := set("decoder.unreadable", "tilde"); err != nil {
		return Result{}, "", err
	}
	if centre != 0 {
		cfg.SetCentre(centre)
	}
	if saved {
		var sc sidecar
		if b, err := os.ReadFile(filepath.Join(dir, strings.TrimSuffix(c.Clip, ".wav")+".json")); err == nil {
			_ = json.Unmarshal(b, &sc)
		}
		if err := config.ApplySaved(&cfg, sc.Settings); err != nil {
			return Result{}, "", fmt.Errorf("%s: %w", c.Name, err)
		}
	}
	for _, kv := range append(append([]string(nil), c.Sets...), extra...) {
		p, v, ok := strings.Cut(kv, "=")
		if !ok {
			return Result{}, "", fmt.Errorf("%s: option %q: want option=value", c.Name, kv)
		}
		if err := set(strings.TrimSpace(p), v); err != nil {
			return Result{}, "", fmt.Errorf("%s: %w", c.Name, err)
		}
	}
	if err := cfg.Validate(); err != nil {
		return Result{}, "", fmt.Errorf("%s: %w", c.Name, err)
	}
	src, err := source.Open(ctx, cfg)
	if err != nil {
		return Result{}, "", fmt.Errorf("%s: %w", c.Name, err)
	}
	defer src.Close()

	start := src.Start
	if skip > 0 {
		n := int(skip.Seconds()*src.Source.SampleRate() + 0.5)
		buf := make([]complex64, 4096)
		for n > 0 {
			k, err := src.Source.Read(buf[:min(n, len(buf))])
			if err != nil {
				return Result{}, "", fmt.Errorf("%s: skipping %v: %w", c.Name, skip, err)
			}
			n -= k
		}
		if !start.IsZero() {
			start = start.Add(skip)
		}
	}
	r := Result{CarrierS: -1, FirstLockS: -1}
	var text strings.Builder
	var ids []string
	sum, err := pipeline.Run(ctx, src.Source, cfg, start, func(e pipeline.Event) {
		switch e.Kind {
		case pipeline.EvText:
			text.WriteString(e.Text)
		case pipeline.EvMessage:
			if e.Message.Complete {
				r.Messages++
				ids = append(ids, e.Message.ID())
			}
		case pipeline.EvStatus:
			switch s := e.Text; {
			case strings.HasPrefix(s, "carrier found") && r.CarrierS < 0:
				r.CarrierS = round1(e.Time)
			case strings.HasPrefix(s, "lock "):
				r.Locks++
				if r.FirstLockS < 0 {
					r.FirstLockS = round1(e.Time)
				}
			case strings.HasPrefix(s, "unlock"):
				r.Unlocks++
			}
		}
	})
	if err != nil && ctx.Err() == nil {
		return Result{}, "", fmt.Errorf("%s: %w", c.Name, err)
	}
	t := text.String()
	for _, ch := range t {
		if unicode.IsSpace(ch) {
			continue
		}
		r.Chars++
		if textmark.IsUnreadable(ch) { // ('~', and the figure marks, printed as '~' before they named the letter)
			r.Unreadable++
		}
	}
	r.Words = CountWords(t)
	h := sha256.Sum256([]byte(t))
	r.TextHash = hex.EncodeToString(h[:6])
	r.TextRunes = len([]rune(t))
	r.Seconds = round1(sum.Seconds)
	r.Locked = sum.SymbolsLocked
	r.BlankedPct = math.Round(10000*sum.BlankedFrac) / 100
	r.MessageIDs = strings.Join(ids, " ")
	return r, t, nil
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }

// Tolerance says how much a result may differ from the baseline before it counts as better or worse.
type Tolerance struct {
	Unreadable int     // unreadable characters
	LockS      float64 // seconds to the first lock
	Unlocks    int
}

// DefaultTolerance is what the command line uses.
var DefaultTolerance = Tolerance{Unreadable: 2, LockS: 1.0, Unlocks: 1}

// Verdicts of Compare.
const (
	Same    = "same"    // identical text
	Changed = "changed" // the text differs but no figure moved beyond the tolerance
	Better  = "better"
	Worse   = "worse"
	Mixed   = "mixed" // some figures better, some worse
	New     = "new"   // no baseline for the case
)

// Compare judges cur against base. notes say which figures moved.
func Compare(c Case, base, cur Result, tol Tolerance) (verdict string, notes []string) {
	if base.TextHash == cur.TextHash {
		return Same, nil
	}
	better, worse := 0, 0
	note := func(dir int, format string, a ...any) {
		notes = append(notes, fmt.Sprintf(format, a...))
		if dir > 0 {
			better++
		} else if dir < 0 {
			worse++
		}
	}
	if d := cur.Unreadable - base.Unreadable; d > tol.Unreadable {
		note(-1, "unreadable %d -> %d", base.Unreadable, cur.Unreadable)
	} else if d < -tol.Unreadable {
		note(1, "unreadable %d -> %d", base.Unreadable, cur.Unreadable)
	}
	if c.Has("noise") {
		if cur.Chars > base.Chars+tol.Unreadable {
			note(-1, "text from noise: %d -> %d characters", base.Chars, cur.Chars)
		}
	}
	if cur.Messages != base.Messages {
		d := 1
		if cur.Messages < base.Messages {
			d = -1
		}
		if c.Has("noise") {
			d = -1
		}
		note(d, "messages %d -> %d", base.Messages, cur.Messages)
	}
	switch {
	case base.FirstLockS >= 0 && cur.FirstLockS < 0:
		note(-1, "no lock any more (first lock was %.1f s)", base.FirstLockS)
	case base.FirstLockS < 0 && cur.FirstLockS >= 0:
		d := 1
		if c.Has("noise") {
			d = -1
		}
		note(d, "lock at %.1f s where there was none", cur.FirstLockS)
	case cur.FirstLockS > base.FirstLockS+tol.LockS:
		note(-1, "first lock %.1f s -> %.1f s", base.FirstLockS, cur.FirstLockS)
	case cur.FirstLockS < base.FirstLockS-tol.LockS:
		note(1, "first lock %.1f s -> %.1f s", base.FirstLockS, cur.FirstLockS)
	}
	if d := cur.Unlocks - base.Unlocks; d > tol.Unlocks {
		note(-1, "unlocks %d -> %d", base.Unlocks, cur.Unlocks)
	} else if d < -tol.Unlocks {
		note(1, "unlocks %d -> %d", base.Unlocks, cur.Unlocks)
	}
	switch {
	case better > 0 && worse > 0:
		return Mixed, notes
	case worse > 0:
		return Worse, notes
	case better > 0:
		return Better, notes
	}
	return Changed, notes
}

// FirstDifference describes where two decoded texts first differ (line number and the two lines), for the report.
func FirstDifference(a, b string) string {
	la, lb := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < len(la) || i < len(lb); i++ {
		var x, y string
		if i < len(la) {
			x = la[i]
		}
		if i < len(lb) {
			y = lb[i]
		}
		if x != y {
			return fmt.Sprintf("line %d:\n    baseline: %s\n    now:      %s", i+1, clip(x), clip(y))
		}
	}
	return ""
}

func clip(s string) string {
	if r := []rune(s); len(r) > 110 {
		return string(r[:110]) + "…"
	}
	return s
}

// Baseline is the stored result of every case.
type Baseline struct {
	Version int               `json:"version"`
	Cases   map[string]Result `json:"cases"`
}

// LoadBaseline reads a baseline file; a missing file is an empty baseline.
func LoadBaseline(path string) (Baseline, error) {
	b := Baseline{Version: 1, Cases: map[string]Result{}}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return b, nil
	}
	if err != nil {
		return b, err
	}
	if err := json.Unmarshal(data, &b); err != nil {
		return b, fmt.Errorf("%s: %w", path, err)
	}
	if b.Cases == nil {
		b.Cases = map[string]Result{}
	}
	return b, nil
}

// Save writes the baseline with the cases in a fixed order (so the file diffs well).
func (b Baseline) Save(path string) error {
	data, err := json.MarshalIndent(b, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

var known = autocorr.New() // the maritime vocabulary (the built-in word list; no learned words)

// CountWords counts the letter-only words of 5 to 16 letters in t that are in the maritime vocabulary: a measure of
// readable text that does not need a reference transcript (the same count as the JNX / YaND comparison).
func CountWords(t string) int {
	n := 0
	for _, w := range strings.FieldsFunc(strings.ToUpper(t), func(r rune) bool { return r < 'A' || r > 'Z' }) {
		if len(w) >= 5 && len(w) <= 16 && known.Known(w) {
			n++
		}
	}
	return n
}
