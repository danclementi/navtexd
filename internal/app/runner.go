// Package app runs the decoder for the daemon: it owns the sample source and the engine, stores finished records, keeps
// the system log and quality history, applies live controls and settings changes, and reports everything to hooks (the
// web server, the console).
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"navtex/internal/autocorr"
	"navtex/internal/clip"
	"navtex/internal/compare"
	"navtex/internal/config"
	"navtex/internal/engine"
	"navtex/internal/hpsdr"
	"navtex/internal/ident"
	"navtex/internal/iq"
	"navtex/internal/segment"
	"navtex/internal/sitor"
	"navtex/internal/source"
	"navtex/internal/store"
	"navtex/internal/sysinfo"
)

// SettingsFile is the name of the saved configuration inside the data directory.
const SettingsFile = "settings.json"

// Frame is one periodic report for displays.
type Frame struct {
	engine.Meters
	Time time.Time // wall-clock (UTC) time of the frame
	CPU  float64   // this program's CPU use, percent of the machine (all cores)
	Sys  float64   // CPU use of the whole machine, percent (-1 = not available)
	Rcv  int       // the decoding channel (0 or 1)
}

// Hooks receive the runner's output. They are called from the decoding goroutine and must not block. Any may be nil.
type Hooks struct {
	Frame  func(Frame)
	Text   func(rcv int, text string, t time.Time)
	Line   func(rcv int, text string, quality float64, t time.Time) // a completed line of text
	Record func(store.Record)
	Log    func(store.SyslogEntry)
	State  func(State)
}

// State describes one decoding channel.
type State struct {
	Rcv     int       `json:"rcv"` // decoding channel: 0 = the first
	Running bool      `json:"running"`
	Info    string    `json:"info"`  // what is being decoded
	Error   string    `json:"error"` // why it is not running, if it failed
	Since   time.Time `json:"since"`
	Live    bool      `json:"live"`
	Format  string    `json:"format"` // what the input delivers, e.g. "I/Q 48 kHz, LO 517.000 kHz" (empty while not running)
}

// chain is the running part of one decoding channel: its source, engine and the things the server asks of them.
type chain struct {
	idx      int
	scope    atomic.Pointer[engine.Scope]
	ring     atomic.Pointer[clip.Ring]
	carr     atomic.Uint64              // last carrier position (audio Hz, float64 bits), for the clip description
	rate     atomic.Uint64              // sample rate of the running source (float64 bits; 0 = not running)
	shift    atomic.Uint64              // center of the running engine's receiver window (float64 bits)
	isIQ     atomic.Bool                // the running source delivers I/Q (not real audio)
	tap      atomic.Pointer[source.Tap] // set while other channels take this channel's input
	up       atomic.Bool                // the engine is running and takes commands (see Do)
	stored   atomic.Int64               // records of this run stored (for the log line when it stops)
	restarts atomic.Int64               // how many times the channel started again by itself: an internal error, or its input reopened (see ownerRestarted)
	reopen   atomic.Bool                // the run ended because the watchdog reopens the input (or a reopened input could not be opened yet)
	reopens  atomic.Int32               // reopenings in a row that brought no samples (0 once samples flow again)
	reopened atomic.Bool                // the next run opens the input again after the watchdog closed it (logged as such)

	// guarded by Runner.mu
	state State
	cmds  chan func(*engine.Engine)
	stop  context.CancelFunc
	done  chan struct{}
}

// Runner owns the decoding channels (up to config.Channels of them; all but the first are optional), the configuration they share and
// what they produce.
type Runner struct {
	dir string
	st  *store.Store
	h   Hooks

	// Enrich, if set, completes a new record (station identification) before it is stored.
	Enrich func(*store.Record)
	// Radios, if set, is the list of radios used successfully (most recent first).
	Radios *hpsdr.MRU
	// Keep, if set, decides after identification whether a record is stored (selective logging).
	Keep func(store.Record) bool

	corr *autocorr.Corrector
	in   intake // stores the finished records of all channels (records.go)

	cmpMu  sync.Mutex
	cmp    *compare.Comparer
	cmpCfg config.Compare

	clipMu   sync.Mutex
	clipUsed int64 // bytes held by the clip buffers of all channels

	mu     sync.Mutex
	saveMu sync.Mutex // serializes Save
	life   sync.Mutex // serializes Start, Stop and Restart, so that a channel is never stopped and started by two callers at once
	cfg    config.Config
	chains [config.Channels]*chain
	hist   map[int][]histEntry   // earlier settings per channel (history.go)
	need   [config.Channels]bool // channels whose settings changed in a way that needs their restart
}

// openSource opens the input of a channel (a variable so that a test can make it slow).
var openSource = source.Open

// New creates a runner; call Start to begin decoding.
func New(dataDir string, cfg config.Config, st *store.Store, h Hooks) *Runner {
	r := &Runner{dir: dataDir, cfg: cfg, st: st, h: h, corr: autocorr.New()}
	ident.SetStrictness(cfg.Identify.Strictness)
	for i := range r.chains {
		r.chains[i] = &chain{idx: i}
	}
	r.in.process = func(rec store.Record) {
		if r.storeRecord(rec) {
			r.chains[rec.Rcv].stored.Add(1)
		}
	}
	r.in.onPanic = func(v any, stack []byte) {
		r.log("error", fmt.Sprintf("internal error while storing a record (it was skipped): %v\n%s", v, stack))
	}
	return r
}

// AutocorrConfig converts the options for the autocorrection package.
func AutocorrConfig(a config.Autocorrect) autocorr.Config {
	return autocorr.Config{Enabled: a.Enabled, MinLen: a.MinLen, MaxLen: a.MaxLen, MaxMarkedPct: a.MaxUnreadable, MaxCandidates: a.MaxCandidates}
}

// Corrector returns the vocabulary, brought up to date with the user's extra words file.
func (r *Runner) Corrector() (*autocorr.Corrector, autocorr.Config) {
	a := r.Config().Autocorrect
	path := a.WordsFile
	if path != "" && !filepath.IsAbs(path) {
		path = filepath.Join(r.dir, path)
	}
	if changed, err := r.corr.Refresh(path); err != nil {
		r.log("warn", "vocabulary file: "+err.Error())
	} else if changed && path != "" {
		r.log("info", fmt.Sprintf("autocorrect: vocabulary now has %d words", r.corr.Size()))
	}
	return r.corr, AutocorrConfig(a)
}

// Config returns a copy of the current configuration.
func (r *Runner) Config() config.Config { r.mu.Lock(); defer r.mu.Unlock(); return r.cfg }

// ChanConfig returns the configuration of one decoding channel as a single-channel configuration (config.ForChannel).
func (r *Runner) ChanConfig(ch int) config.Config { return r.Config().ForChannel(ch) }

// State returns the state of one decoding channel.
func (r *Runner) State(ch int) State {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.chains[ch].state
	s.Rcv = ch
	return s
}

// log writes to the system log. Once more than one channel is on, lines from a channel carry its label ("[Channel 1] ...").
func (r *Runner) log(level, text string) {
	e := r.st.Log(level, text)
	if r.h.Log != nil {
		r.h.Log(e)
	}
}

func (r *Runner) logc(ch int, level, text string) {
	if c := r.Config(); c.ActiveChannels() > 1 {
		text = "[" + c.Label(ch) + "] " + text
	}
	r.log(level, text)
}

func (r *Runner) setState(ch int, s State) {
	s.Rcv = ch
	r.mu.Lock()
	r.chains[ch].state = s
	r.mu.Unlock()
	if r.h.State != nil {
		r.h.State(s)
	}
}

// Start begins decoding with the current configuration: the first channel, and the others that are enabled.
// Failures (no such file, no such audio device) are reported in the state and the system log, not returned, so that
// the server can still be used to fix the settings.
func (r *Runner) Start() {
	r.life.Lock()
	defer r.life.Unlock()
	go r.compareLoop()
	for i := range r.chains {
		if r.Config().ChannelEnabled(i) {
			r.startChain(i)
		}
	}
}

func (r *Runner) startChain(i int) {
	c := r.chains[i]
	r.mu.Lock()
	if c.stop != nil {
		r.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmds := make(chan func(*engine.Engine), 32)
	done := make(chan struct{})
	c.stop, c.cmds, c.done = cancel, cmds, done
	r.mu.Unlock()
	go func() {
		defer close(done)
		for {
			cfg := r.ChanConfig(i)
			owner, seen := cfg.Input.SharedFrom-1, int64(0) // a channel that takes the input of another one (owner >= 0)
			if owner >= 0 {
				seen = r.chains[owner].restarts.Load()
			}
			if !r.runGuarded(ctx, c, cfg, cmds) {
				if c.reopen.Swap(false) && ctx.Err() == nil { // the watchdog reopens the stalled input (input.watchdog_reopen)
					wait := reopenDelay(int(c.reopens.Load()))
					r.setState(i, State{Info: fmt.Sprintf("the input stalled: opening it again in %.0f s", wait.Seconds()), Since: time.Now().UTC()})
					select {
					case <-ctx.Done():
						return
					case <-time.After(wait):
					}
					c.reopened.Store(true)
					continue
				}
				if owner < 0 || !r.ownerRestarted(ctx, owner, seen) {
					return
				}
				// the channel that owns the input stopped (an internal error, or its stalled input is being reopened) and starts
				// again by itself: so do we, once it has its input again, or we would stay stopped for good
				if !r.waitOwnerInput(ctx, owner) {
					return
				}
				r.logc(i, "warn", fmt.Sprintf("restarting the channel: channel %d, whose input it uses, started again", owner+1))
				continue
			}
			// the decoder hit an internal error: it was logged; start the channel again after a pause
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			r.logc(i, "warn", "restarting the channel after an internal error")
		}
	}()
}

// runGuarded runs the channel and turns a panic into a system-log entry instead of ending the program.
// It reports whether a panic happened.
func (r *Runner) runGuarded(ctx context.Context, c *chain, cfg config.Config, cmds chan func(*engine.Engine)) (panicked bool) {
	defer func() {
		if v := recover(); v != nil {
			panicked = true
			c.restarts.Add(1)
			stack := string(debug.Stack())
			if lines := strings.Split(stack, "\n"); len(lines) > 14 {
				stack = strings.Join(lines[5:14], " | ")
			}
			msg := fmt.Sprintf("internal error: %v (%s)", v, stack)
			r.logc(c.idx, "error", msg)
			r.setState(c.idx, State{Error: fmt.Sprintf("internal error: %v", v), Since: time.Now().UTC()})
		}
	}()
	r.run(ctx, c, cfg, cmds)
	return false
}

// canRetry tells whether this channel opens its input again by itself when it fails to open or stops: a live input of
// its own (not a file, not standard input, which cannot be opened again), with input.watchdog_reopen on.
func canRetry(cfg config.Config) bool {
	return cfg.Input.WatchdogReopen && cfg.Input.SharedFrom == 0 && cfg.Input.Source != "file" && cfg.Input.Source != "stdin"
}

// reopenDelay is the pause before the n-th reopening in a row of a stalled input (n >= 1): short the first time, then
// longer, so that a radio that is switched off is not called every few seconds all night.
func reopenDelay(n int) time.Duration {
	steps := []time.Duration{2 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute}
	return steps[min(max(n, 1), len(steps))-1] * time.Duration(reopenScale.Load()) / 1000
}

// reopenScale shortens the pauses in tests (per mille).
var reopenScale = func() *atomic.Int64 { var a atomic.Int64; a.Store(1000); return &a }()

// waitOwnerInput waits until the channel owner offers its input to share again (it may be retrying for minutes).
func (r *Runner) waitOwnerInput(ctx context.Context, owner int) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(3 * time.Second):
	}
	for r.chains[owner].tap.Load() == nil {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(200 * time.Millisecond):
		}
	}
	return true
}

// ownerRestarted tells whether the channel that owns a shared input stopped on an internal error (it then starts again by itself)
// just before; seen is the owner's count of such errors when the run of the channel that shares the input began. The owner's
// input ends while it is still unwinding from the error, so the count may rise a moment after we noticed the end: wait a little.
func (r *Runner) ownerRestarted(ctx context.Context, owner int, seen int64) bool {
	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		if r.chains[owner].restarts.Load() != seen {
			return true
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Stop ends all decoding and waits for it to finish.
func (r *Runner) Stop() {
	r.life.Lock()
	defer r.life.Unlock()
	for i := range r.chains {
		r.stopChain(i)
	}
}

func (r *Runner) stopChain(i int) {
	c := r.chains[i]
	r.mu.Lock()
	stop, done := c.stop, c.done
	c.stop, c.done, c.cmds = nil, nil, nil
	r.mu.Unlock()
	if stop != nil {
		stop()
		select {
		case <-done:
		case <-time.After(stopWait):
			// Every input stops reading when its channel is stopped, except one that cannot be interrupted (standard input
			// waiting on a silent pipe). Rather than hang every later start, stop and restart (and the program's exit), the
			// channel is given up: its goroutine ends by itself when the read returns.
			r.logc(i, "warn", fmt.Sprintf("the channel did not stop within %v (its input does not answer); going on without waiting for it", stopWait))
		}
	}
}

// stopWait is how long stopping a channel waits for it to end.
var stopWait = 10 * time.Second

// Restart applies the current configuration to the channels whose settings need it (see Modify), by stopping and
// starting them; with no such channel marked it restarts all. A channel that has been switched off stays stopped.
func (r *Runner) Restart() {
	r.life.Lock()
	defer r.life.Unlock()
	r.mu.Lock()
	need := r.need
	r.need = [config.Channels]bool{}
	r.mu.Unlock()
	any := false
	for _, n := range need {
		any = any || n
	}
	if any { // channels that share an input restart together with the channel that owns it
		cfg := r.Config()
		for i, n := range need {
			if n {
				if o := cfg.ForChannel(i).Input.SharedFrom; o > 0 {
					need[o-1] = true
				}
			}
		}
		for i, n := range need {
			if n {
				for _, d := range cfg.SharedWith(i) {
					need[d] = true
				}
			}
		}
	}
	for i := range r.chains {
		if any && !need[i] {
			continue
		}
		r.stopChain(i)
		if r.Config().ChannelEnabled(i) {
			r.startChain(i)
		} else {
			r.setState(i, State{})
		}
	}
}

// RestartChannel stops and starts channel ch again with its present settings, together with the channels that share its
// input (or the one that owns it), so that an input that could not be opened (a server that was not running yet) is tried
// again without changing any setting. It reports false for a channel that is switched off.
func (r *Runner) RestartChannel(ch int) bool {
	if ch < 0 || ch >= config.Channels || !r.Config().ChannelEnabled(ch) {
		return false
	}
	r.mu.Lock()
	r.need[ch] = true
	r.mu.Unlock()
	r.Restart()
	return true
}

// Do runs fn in the decoding goroutine of channel ch with its engine and waits for it (at most 2 s). It reports whether
// fn ran: false when the channel is not running, was stopped before the command came to the front, or is stuck.
func (r *Runner) Do(ch int, fn func(*engine.Engine)) bool {
	ran := make(chan bool, 1)
	if !r.post(ch, func(e *engine.Engine) {
		ok := false
		defer func() { ran <- ok }()
		if e != nil {
			fn(e)
			ok = true
		}
	}) {
		return false
	}
	select {
	case ok := <-ran:
		return ok
	case <-time.After(2 * time.Second):
		return false
	}
}

// post queues fn for the decoding goroutine of channel ch and reports whether the channel was running and had room. It
// does not wait. When the channel stops first, fn is called with a nil engine (a command must check for that).
func (r *Runner) post(ch int, fn func(*engine.Engine)) bool {
	r.mu.Lock()
	c := r.chains[ch]
	cmds := c.cmds
	r.mu.Unlock()
	if cmds == nil || !c.up.Load() {
		return false
	}
	select {
	case cmds <- fn:
		return true
	default:
		return false
	}
}

// Save writes the configuration to the settings file in the data directory.
func (r *Runner) Save() error {
	// One save at a time, each with the configuration as it is when it writes: the last write to finish holds the latest
	// settings (two saves at once could otherwise leave the older ones on disk).
	r.saveMu.Lock()
	defer r.saveMu.Unlock()
	cfg := r.Config()
	return cfg.Save(filepath.Join(r.dir, SettingsFile))
}

// Modify changes the configuration under the lock, validates and saves it. restart says that at least one channel needs
// restarting to take effect (see config.RestartNeededFor); call Restart then, which restarts just those channels.
// Changes a running channel can take are applied to it at once.
func (r *Runner) Modify(change func(*config.Config) error) (restart bool, err error) {
	r.mu.Lock()
	next := r.cfg
	if err = change(&next); err == nil {
		config.SyncSharedCarriers(r.cfg, &next) // (a manual carrier follows its channel's nominal position in a shared stream)
		err = next.Validate()
	}
	if err != nil {
		r.mu.Unlock()
		return false, err
	}
	old := r.cfg
	var live [config.Channels]bool
	for i := range live {
		if config.RestartNeededFor(old, next, i) {
			restart = true
			r.need[i] = true
		} else if next.ChannelEnabled(i) && old.ForChannel(i) != next.ForChannel(i) {
			live[i] = true
		}
	}
	r.cfg = next
	r.mu.Unlock()
	ident.SetStrictness(next.Identify.Strictness)
	for i, l := range live {
		if l { // whatever can change while running is applied to the engine (the latest configuration, whenever it runs)
			i := i
			r.post(i, func(e *engine.Engine) {
				if e != nil {
					e.Reconfigure(r.ChanConfig(i))
				}
			})
		}
	}
	return restart, r.Save()
}

// Controls used by the header: they act on the running engine at once and are saved as settings.

func (r *Runner) Resync(ch int) bool { return r.Do(ch, func(e *engine.Engine) { e.Resync() }) }

func (r *Runner) SetPolarity(ch int, p sitor.Polarity) error {
	_, err := r.Modify(func(c *config.Config) error {
		c.EditChannel(ch, func(d *config.Config) { d.Decoder.Polarity = p })
		return nil
	})
	return err
}

func (r *Runner) SetUnshiftOnSpace(ch int, on bool) error {
	_, err := r.Modify(func(c *config.Config) error {
		c.EditChannel(ch, func(d *config.Config) { d.Decoder.UnshiftOnSpace = on })
		return nil
	})
	return err
}

func (r *Runner) SetAutotune(ch int, on bool) error {
	var held float64 // switching to manual keeps the carrier where it is now, not where an old manual setting was
	haveHeld := !on && r.Do(ch, func(e *engine.Engine) { held = e.CarrierAudioHz() })
	_, err := r.Modify(func(c *config.Config) error {
		c.EditChannel(ch, func(d *config.Config) {
			t := d.Tuning()
			t.Autotune = on
			if haveHeld {
				t.ManualCarrierHz = math.Round(held*10) / 10
			}
			d.SetTuning(t)
		})
		return nil
	})
	return err
}

// Scope returns the oscilloscope recorder of the running engine of channel ch (nil before the first start).
func (r *Runner) Scope(ch int) *engine.Scope { return r.chains[ch].scope.Load() }

// SetCarrier fixes the carrier of channel ch at an audio frequency (autotune off).
func (r *Runner) SetCarrier(ch int, hz float64) error {
	_, err := r.Modify(func(c *config.Config) error {
		c.EditChannel(ch, func(d *config.Config) {
			t := d.Tuning()
			t.Autotune, t.ManualCarrierHz = false, hz
			d.SetTuning(t)
		})
		return nil
	})
	return err
}

// SetNotch sets the notch filter of channel ch: hz is its frequency on the spectrum's axis, width its stop-band width
// (0 = off). The values are applied to the running channel at once.
func (r *Runner) SetNotch(ch int, hz, width float64) error {
	_, err := r.Modify(func(c *config.Config) error {
		c.EditChannel(ch, func(d *config.Config) {
			t := d.Tuning()
			t.NotchHz, t.NotchWidthHz = math.Round(hz*10)/10, width
			d.SetTuning(t)
		})
		return nil
	})
	return err
}

// CarrierRange is the range of carrier positions (Hz on the spectrum's axis) that a channel accepts, from its running
// input: real audio 300 Hz to 300 Hz below Nyquist; I/Q the same margin from the band edges as the channel itself.
func (r *Runner) CarrierRange(ch int) (lo, hi float64) {
	c := r.chains[ch]
	fs := math.Float64frombits(c.rate.Load())
	if fs <= 0 {
		fs = 48000
	}
	nyq := fs / 2
	if c.isIQ.Load() {
		return -nyq + 1500, nyq - 1500
	}
	return 300, nyq - 300
}

// WindowCenter is the frequency the running channel's receiver window (carrier search, DDC) is centered on (Hz on the
// spectrum's axis): the channel frequency minus the LO.
func (r *Runner) WindowCenter(ch int) (float64, bool) {
	c := r.chains[ch]
	if c.rate.Load() == 0 {
		return 0, false
	}
	return math.Float64frombits(c.shift.Load()), true
}

// MoveView centers the displayed spectrum slice of channel ch on hz (axis Hz), or back on the receiver window (reset).
// It only changes what is displayed and takes effect at once.
func (r *Runner) MoveView(ch int, hz float64, reset bool) error {
	win, ok := r.WindowCenter(ch)
	if !ok && !reset {
		return fmt.Errorf("the channel is not running")
	}
	_, err := r.Modify(func(c *config.Config) error {
		c.EditChannel(ch, func(d *config.Config) {
			if reset {
				d.Channel.ViewOffset = 0
			} else {
				d.Channel.ViewOffset = math.Round(hz - win) // whole Hz
			}
		})
		return nil
	})
	return err
}

// SetComment changes the operational comment stored with new records (all channels).
func (r *Runner) SetComment(s string) error {
	_, err := r.Modify(func(c *config.Config) error { c.Operator.Comment = s; return nil })
	return err
}

func (r *Runner) run(ctx context.Context, c *chain, cfg config.Config, cmds chan func(*engine.Engine)) {
	log := func(level, text string) { r.logc(c.idx, level, text) }
	fail := func(err error) {
		log("error", err.Error())
		r.setState(c.idx, State{Error: err.Error(), Since: time.Now().UTC()})
	}
	// The input is opened with a context of its own: cancelling it unblocks a waiting read, which is how the watchdog
	// reopens a stalled input without stopping the channel.
	sctx, scancel := context.WithCancel(ctx)
	defer scancel()
	var src *source.Opened
	var err error
	if from := cfg.Input.SharedFrom; from > 0 {
		src, err = r.openShared(sctx, from-1, cfg.Channel.FrequencyHz)
	} else {
		src, err = openSource(sctx, cfg, source.WithRadios(r.Radios))
	}
	if err != nil {
		// A live input that cannot be opened (the radio or its server is off or restarting, the device is busy) is tried
		// again by itself, with growing pauses; so is a channel that shares an input whose owner is trying again.
		retry := ctx.Err() == nil && (canRetry(cfg) || cfg.Input.SharedFrom > 0 && r.chains[cfg.Input.SharedFrom-1].reopens.Load() > 0)
		if retry {
			c.reopens.Add(1)
			c.reopen.Store(true)
			err = fmt.Errorf("%w (trying again in %.0f s)", err, reopenDelay(int(c.reopens.Load())).Seconds())
		}
		fail(err)
		return
	}
	defer src.Close()
	if others := r.Config().SharedWith(c.idx); len(others) > 0 && cfg.Input.SharedFrom == 0 {
		tap := source.NewTap(src)
		c.tap.Store(tap)
		defer func() { c.tap.CompareAndSwap(tap, nil); tap.Close() }()
		tap.WaitSubscribers(ctx, len(others), 5*time.Second)
		log("info", fmt.Sprintf("input shared with %d other channel(s)", len(others)))
	}
	if c.reopened.Swap(false) {
		log("info", "input reopened: "+src.Info)
	} else {
		log("info", "start: "+src.Info)
	}
	if src.Notices != nil {
		go func() {
			for {
				select {
				case m := <-src.Notices:
					log(m.Level, m.Text)
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	var eng *engine.Engine
	wallAt := func(streamS float64) time.Time {
		if src.Start.IsZero() {
			return time.Now().UTC().Add(-time.Duration((eng.Now() - streamS) * float64(time.Second)))
		}
		return src.Start.UTC().Add(time.Duration(streamS * float64(time.Second)))
	}
	var cpu sysinfo.CPUMeter
	var sysCPU sysinfo.SystemMeter
	sysVal := -1.0
	var cpuVal float64
	var cpuAt time.Time
	c.stored.Store(0)
	var recSetup engine.RecordSetup
	if src.Start.IsZero() { // only a live input is recorded; a file is already a recording
		recSetup = engine.RecordSetup{Dir: r.dir, Channel: c.idx + 1, Software: "navtexd", Settings: func() json.RawMessage { return r.decodeSettings(c.idx) }}
	}
	eng, err = engine.New(src.SampleRate(), src.CentreHz(), src.Kind(), cfg, engine.Handlers{
		Rec:    recSetup,
		Status: func(text string) { log("info", text) },
		Text: func(text string, streamS float64) {
			if r.h.Text != nil {
				r.h.Text(c.idx, text, wallAt(streamS))
			}
		},
		Line: func(l segment.Line) {
			if r.h.Line != nil {
				r.h.Line(c.idx, l.Text, l.Quality, wallAt(l.StreamS))
			}
		},
		Record: func(sr segment.Record) {
			// converted here (the wall times need the engine's clock, the comment is the one of now), stored by the queue
			rec := toStore(sr, r.ChanConfig(c.idx), wallAt)
			rec.Rcv = c.idx
			r.queueRecord(c, rec)
		},
		Meters: func(m engine.Meters) {
			if m.Carrier.Have {
				c.carr.Store(math.Float64bits(m.Carrier.AudioHz))
			}
			now := wallAt(m.StreamS)
			if c.idx == 0 && (m.Sync != engine.SyncLost || m.Quality > 0) { // (the quality history is the first channel's)
				r.st.AddQuality(now, m.Quality)
			}
			if time.Since(cpuAt) >= time.Second {
				cpuVal, cpuAt = cpu.Percent(), time.Now()
				if p, ok := sysCPU.Percent(); ok {
					sysVal = p
				}
			}
			if r.h.Frame != nil {
				r.h.Frame(Frame{Meters: m, Time: now, CPU: cpuVal, Sys: sysVal, Rcv: c.idx})
			}
		},
	})
	if err != nil {
		fail(err)
		return
	}
	c.scope.Store(eng.Scope())
	c.rate.Store(math.Float64bits(src.SampleRate()))
	c.up.Store(true)
	// A setting changed while the input was being opened (seconds for a network receiver, longer while it cannot be reached)
	// could not be sent to the engine: post only reaches a running channel. Apply the latest settings now, unless they need a
	// restart (that one is pending then).
	if latest := r.ChanConfig(c.idx); latest != cfg && !config.RestartNeededFor(cfg, latest, 0) {
		eng.Reconfigure(latest)
	}
	defer func() { // commands still waiting will never run: tell their senders
		c.up.Store(false)
		for {
			select {
			case fn := <-cmds:
				fn(nil)
			default:
				return
			}
		}
	}()
	c.isIQ.Store(src.Kind() != iq.Real)
	c.shift.Store(math.Float64bits(eng.ShiftHz()))
	form := "audio"
	if src.Kind() != iq.Real {
		form = "I/Q"
	}
	r.setState(c.idx, State{Running: true, Info: src.Info, Since: time.Now().UTC(), Live: src.Live,
		Format: fmt.Sprintf("%s %.4g kHz, LO %.3f kHz", form, src.SampleRate()/1000, src.CentreHz()/1000)})

	drain := func() {
		for {
			select {
			case fn := <-cmds:
				fn(eng)
			default:
				return
			}
		}
	}
	block := cfg.Input.BlockSize
	if src.Live || cfg.Input.File.Realtime { // small blocks: about 50 ms, so meters and the display stay current
		block = max(256, int(src.SampleRate()/20))
	}
	buf := make([]complex64, block)
	var ring *clip.Ring
	if cl := cfg.Clips; cl.BeforeS+cl.AfterS > 0 && cfg.Input.SharedFrom == 0 { // a channel that shares an input uses the owner's buffer
		want := clip.BytesFor(src.SampleRate(), src.Kind(), cl.BeforeS, cl.AfterS)
		grant := r.clipGrant(want, int64(cl.MaxMemoryMB)<<20, log)
		if need := clip.BytesFor(src.SampleRate(), src.Kind(), 1, 0); grant < need {
			r.clipRelease(grant)
			log("warn", fmt.Sprintf("audio clips are off for this input: clips.max_memory_mb (%d MB, all channels together) is used up", cl.MaxMemoryMB))
		} else {
			var got float64
			ring, got = clip.New(src.SampleRate(), src.Kind(), cl.BeforeS, cl.AfterS, grant)
			r.clipRelease(grant - ring.Bytes()) // normally nothing
			defer r.clipRelease(ring.Bytes())
			if got < cl.BeforeS+cl.AfterS {
				log("warn", fmt.Sprintf("audio clips: memory limit (clips.max_memory_mb = %d MB), the clip will be %.0f s long instead of %.0f s", cl.MaxMemoryMB, got, cl.BeforeS+cl.AfterS))
			}
			c.ring.Store(ring)
			defer c.ring.CompareAndSwap(ring, nil)
		}
	}
	inWall := func(frames int64) time.Time {
		if src.Live || src.Start.IsZero() {
			return time.Now().UTC()
		}
		return src.Start.UTC().Add(time.Duration(float64(frames) / src.SampleRate() * float64(time.Second)))
	}
	t0 := time.Now()
	var samples int64
	endErr := error(nil)
	var wd *inputWatch
	if src.Live && cfg.Input.WatchdogS > 0 {
		wd = newInputWatch(time.Duration(cfg.Input.WatchdogS*float64(time.Second)), log)
		wd.flowing = func() {
			if c.reopens.Swap(0) > 0 {
				log("info", "input: samples are arriving again after reopening it")
			}
		}
		if canRetry(cfg) { // (a channel that shares an input follows its owner; a file or standard input cannot be reopened)
			wd.reopen = func() {
				c.reopens.Add(1)
				c.reopen.Store(true)
				c.restarts.Add(1) // (the channels that share this input start again after it)
				scancel()
			}
		}
		wctx, wcancel := context.WithCancel(ctx) // (the watchdog ends with this run: a reopened input gets a watchdog of its own)
		defer wcancel()
		go wd.run(wctx)
	}
loop:
	for ctx.Err() == nil {
		drain()
		n, err := src.Read(buf)
		if n > 0 {
			if tap := c.tap.Load(); tap != nil {
				tap.Publish(ctx, buf[:n], !src.Live)
			}
			if wd != nil {
				wd.block(buf[:n])
			}
			eng.Process(buf[:n])
			samples += int64(n)
			if ring != nil && ring.Write(buf[:n], inWall(samples)) {
				r.finishClip(c, ring, src)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			if ctx.Err() == nil {
				endErr = err
			}
			break
		}
		if cfg.Input.File.Realtime && !src.Live && !src.Shared {
			target := t0.Add(time.Duration(float64(samples) / src.SampleRate() * float64(time.Second)))
			for {
				d := time.Until(target)
				if d <= 0 {
					break
				}
				if ctx.Err() != nil {
					break loop
				}
				drain()
				time.Sleep(min(d, 20*time.Millisecond))
			}
		}
	}
	if ring != nil && ring.Pending() { // the input ended before the post-roll was over: save what there is
		r.finishClip(c, ring, src)
	}
	eng.Flush()
	r.in.flush() // the records of this channel are in the database before it says it has stopped
	sum := eng.Summary()
	// A live input that stopped by itself (the radio stopped sending, its server was restarted, the device went away) is
	// opened again, as the watchdog does with a stalled one: the channel does not stay stopped.
	stalled := c.reopen.Load() // (the watchdog closed it)
	if endErr != nil && !stalled {
		log("error", "read: "+endErr.Error())
	}
	if !stalled && src.Live && ctx.Err() == nil && canRetry(cfg) {
		if endErr == nil {
			log("warn", "input: the input ended by itself")
		}
		c.reopens.Add(1)
		c.reopen.Store(true)
		c.restarts.Add(1) // (the channels that share this input start again after it)
	}
	if c.reopen.Load() && ctx.Err() == nil { // (the channel goes on with the input reopened)
		log("info", "auto stop/restart initiated")
	} else {
		log("info", fmt.Sprintf("stop: %.1f s, %d records stored, %d locked symbols, carrier %+.1f Hz, bit order %v", sum.Seconds, c.stored.Load(), sum.SymbolsLocked, sum.FinalF0, sum.Order))
	}
	st := State{Info: src.Info, Since: time.Now().UTC()}
	switch {
	case c.reopen.Load() && ctx.Err() == nil:
		st.Info = "the input stopped: opening it again"
	case endErr != nil:
		st.Error = "read: " + endErr.Error()
	case ctx.Err() == nil:
		st.Info = "end of input: " + src.Info
	}
	r.setState(c.idx, st)
}

// openShared takes the input of channel owner (0-based): it waits for that channel to open it and subscribes.
func (r *Runner) openShared(ctx context.Context, owner int, chHz float64) (*source.Opened, error) {
	name := fmt.Sprintf("channel %d", owner+1)
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	for {
		if tap := r.chains[owner].tap.Load(); tap != nil {
			if o, err := source.Shared(tap, name, chHz); err == nil {
				return o, nil
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, fmt.Errorf("%s has no input to share (it is not running, or it failed to start: see its error)", name)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Log writes a line to the system log (and the hooks).
func (r *Runner) Log(level, text string) { r.log(level, text) }

// ringOwner returns the channel that owns the input channel ch decodes (ch itself unless it shares another's input).
func (r *Runner) ringOwner(cfg config.Config, ch int) int {
	if o := cfg.ForChannel(ch).Input.SharedFrom; o > 0 {
		return o - 1
	}
	return ch
}

// clipOwners lists the channels whose input buffers a clip request covers: the owners of the inputs of the given
// channels, or of every active channel when the option clips.all_channels is on. Each input appears once.
func (r *Runner) clipOwners(cfg config.Config, chans ...int) []int {
	if cfg.Clips.AllChannels {
		chans = chans[:0]
		for i := 0; i < config.Channels; i++ {
			if cfg.ChannelEnabled(i) {
				chans = append(chans, i)
			}
		}
	}
	var out []int
	for _, ch := range chans {
		o := r.ringOwner(cfg, ch)
		if !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	return out
}

// served lists the channels (1 = first) that decode the input of owner channel o.
func served(cfg config.Config, o int) []int {
	out := []int{o + 1}
	for _, d := range cfg.SharedWith(o) {
		out = append(out, d+1)
	}
	return out
}

// requestClips asks the input buffers of the owners for a clip each, all with the same group, note and detail. It
// returns the seconds until they are complete and how many requests were accepted.
func (r *Runner) requestClips(owners []int, note, detail string) (wait float64, n int, err error) {
	cfg := r.Config()
	group := time.Now().UTC().Format("20060102T150405Z")
	for _, o := range owners {
		ring := r.chains[o].ring.Load()
		if ring == nil {
			err = fmt.Errorf("the clip function is off or nothing is running (options: clips)")
			continue
		}
		w, e := ring.RequestWith(clip.Meta{Note: note, Detail: detail, Group: group, Channel: o + 1, Served: served(cfg, o)})
		if e != nil {
			err = e
			continue
		}
		wait = max(wait, w)
		n++
	}
	return wait, n, err
}

// SaveClip asks for the last seconds of input (plus the configured time after now) to be saved as a WAV file, for
// the input of channel ch, or of every active channel when clips.all_channels is on. It returns the number of
// seconds until the clip is complete.
func (r *Runner) SaveClip(ch int) (float64, error) {
	cfg := r.Config()
	wait, n, err := r.requestClips(r.clipOwners(cfg, ch), "", "")
	if n == 0 {
		if err == nil {
			err = fmt.Errorf("the clip function is off or nothing is running (options: clips)")
		}
		return 0, err
	}
	what := "the input of this channel"
	if cfg.Clips.AllChannels {
		what = fmt.Sprintf("%d input(s) of all channels", n)
	}
	r.logc(ch, "info", fmt.Sprintf("audio clip requested: %s, the last %.0f s are kept, saving in %.0f s", what, cfg.Clips.BeforeS, wait))
	return wait, nil
}

// availableMemory tells how much memory is free (a variable so that tests can change it).
var availableMemory = clip.Available

// clipFreeShare: a clip buffer may take 1/clipFreeShare of the free memory. Saving a clip copies the buffer once, and
// the rest of the program and the computer need room too.
const clipFreeShare = 4

// clipGrant reserves the memory for a clip buffer of want bytes: within limit (shared by all channels) and within a share
// of the memory that is free now.
func (r *Runner) clipGrant(want, limit int64, log func(level, msg string)) int64 {
	grant := r.clipReserve(want, limit)
	if av, ok := availableMemory(); ok && grant > av/clipFreeShare {
		r.clipRelease(grant - av/clipFreeShare)
		grant = av / clipFreeShare
		log("warn", fmt.Sprintf("audio clips: only %d MB of memory are free, the clip buffer is limited to %d MB", av>>20, grant>>20))
	}
	return grant
}

// clipReserve takes up to want bytes from what is left of limit for a clip buffer and reports how much it got.
func (r *Runner) clipReserve(want, limit int64) int64 {
	r.clipMu.Lock()
	defer r.clipMu.Unlock()
	got := max(0, min(want, limit-r.clipUsed))
	r.clipUsed += got
	return got
}

// clipRelease gives bytes back.
func (r *Runner) clipRelease(n int64) {
	r.clipMu.Lock()
	r.clipUsed = max(0, r.clipUsed-n)
	r.clipMu.Unlock()
}

// ClipDir is the folder of saved clips.
func (r *Runner) ClipDir() string {
	d := r.Config().Clips.Dir
	if d == "" {
		d = "clips"
	}
	if !filepath.IsAbs(d) {
		d = filepath.Join(r.dir, d)
	}
	return d
}

// allChannelSettings describes every active channel for a clip's .json: name, frequency, input and the settings that
// matter for decoding (the same selection as the clip's own "settings").
func (r *Runner) allChannelSettings() json.RawMessage {
	type entry struct {
		Channel   int             `json:"channel"`
		Name      string          `json:"name"`
		Frequency float64         `json:"frequency_hz"`
		SharedOf  int             `json:"shared_from,omitempty"`
		Settings  json.RawMessage `json:"settings"`
	}
	full := r.Config()
	var out []entry
	for i := 0; i < config.Channels; i++ {
		if !full.ChannelEnabled(i) {
			continue
		}
		cfg := full.ForChannel(i)
		var all map[string]json.RawMessage
		var st json.RawMessage
		if json.Unmarshal(cfg.JSON(), &all) == nil {
			for _, k := range []string{"server", "operator", "logging", "output", "meters", "clips", "compare", "extra"} {
				delete(all, k)
			}
			st, _ = json.Marshal(all)
		}
		out = append(out, entry{i + 1, full.Label(i), cfg.Channel.FrequencyHz, cfg.Input.SharedFrom, st})
	}
	b, _ := json.Marshal(out)
	return b
}

func (r *Runner) finishClip(c *chain, ring *clip.Ring, src *source.Opened) {
	frames, m := ring.Take()
	cfg := r.ChanConfig(c.idx)
	m.CentreHz, m.ChannelHz, m.Autotune, m.Software = src.CentreHz(), cfg.Channel.FrequencyHz, cfg.Autotune(), "navtexd"
	m.CarrierHz = math.Float64frombits(c.carr.Load())
	m.Settings = r.decodeSettings(c.idx)
	m.Channels = r.allChannelSettings()
	if m.Group != "" && r.Config().Clips.AllChannels {
		m.Suffix = fmt.Sprintf("_ch%d", m.Channel)
	}
	dir := r.ClipDir()
	go func() {
		name, err := clip.Write(dir, frames, m)
		if err != nil {
			r.logc(c.idx, "error", "audio clip: "+err.Error())
			return
		}
		r.logc(c.idx, "info", fmt.Sprintf("audio clip saved: %s (%.0f s, %d kB)", name, m.Seconds, len(frames)*4/1024))
	}()
}

// decodeSettings is the part of channel ch's settings that matters for decoding (for the .json beside a clip or a
// recording); the network and personal options stay out.
func (r *Runner) decodeSettings(ch int) json.RawMessage {
	var all map[string]json.RawMessage
	if json.Unmarshal(r.ChanConfig(ch).JSON(), &all) != nil {
		return nil
	}
	for _, k := range []string{"server", "operator", "logging", "output", "meters", "clips", "record", "compare", "extra"} {
		delete(all, k)
	}
	b, _ := json.Marshal(all)
	return b
}

// SetRecording switches the recording of the signal after the down-converter on or off for every running channel.
func (r *Runner) SetRecording(on bool) error {
	_, err := r.Modify(func(c *config.Config) error {
		c.Record.Enabled = on
		return nil
	})
	return err
}

// DataDir is the data folder.
func (r *Runner) DataDir() string { return r.dir }
