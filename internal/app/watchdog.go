package app

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"
)

// inputWatch notices a live input that has gone quiet in the wrong way: no samples arriving at all (a frozen USB or
// virtual audio path, a radio that stopped sending), or audio that is dead (a muted or disconnected device, or a virtual
// cable whose feeding program has stopped: it goes on delivering silence, often with the lowest bit flickering).
// Either looks like an empty band otherwise. It reports both; when no samples arrive at all and reopen is set
// (input.watchdog_reopen), it also has the input closed and opened again (the runner does that, see Runner.run).
type inputWatch struct {
	after   time.Duration
	log     func(level, text string)
	lastNew atomic.Int64 // unix nanoseconds of the last block with live audio (not dead)
	lastAny atomic.Int64 // unix nanoseconds of the last block of any kind
	gotNew  atomic.Bool  // a block with changing samples has arrived
	warned  bool

	reopen   func()    // if set: called once when no samples at all have arrived for after
	flowing  func()    // if set: called once when changing samples arrive
	reopened time.Time // when reopen was called
	flowed   bool
	stuck    bool // the read did not return after reopen (reported once)
}

func newInputWatch(after time.Duration, log func(level, text string)) *inputWatch {
	w := &inputWatch{after: after, log: log}
	now := time.Now().UnixNano()
	w.lastNew.Store(now)
	w.lastAny.Store(now)
	return w
}

// dead reports whether the block holds no audio: at most deadValues different sample values. Silence from a sound
// card or a virtual cable is one value, or the lowest bit flickering (0 and one step either side: Muzychenko's VAC after
// SDR Console stopped feeding it gave 0 and +-1/32768 only, at -97 dBFS). Any real receiver noise, however weak, takes
// many values, even from a 16-bit path; a quiet 24-bit radio has thousands. (A level threshold would not do: a good
// 24-bit radio on a quiet band can be that faint.)
func dead(b []complex64) bool {
	var seen [deadValues]complex64
	n := 0
	for _, v := range b {
		known := false
		for _, s := range seen[:n] {
			if s == v {
				known = true
				break
			}
		}
		if known {
			continue
		}
		if n == deadValues {
			return false
		}
		seen[n] = v
		n++
	}
	return true
}

const deadValues = 4

// block is called for every block read from the input.
func (w *inputWatch) block(b []complex64) {
	now := time.Now().UnixNano()
	w.lastAny.Store(now)
	if len(b) > 1 && !dead(b) {
		w.lastNew.Store(now)
		w.gotNew.Store(true)
	}
}

// stuckAfter is how long a read may take to return after the watchdog closed a stalled input (shorter in tests).
var stuckAfter = 10 * time.Second

func (w *inputWatch) run(ctx context.Context) {
	tk := time.NewTicker(time.Second)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tk.C:
			w.check(now)
		}
	}
}

func (w *inputWatch) check(now time.Time) {
	if !w.reopened.IsZero() { // the input is being reopened: the read should have returned at once
		if !w.stuck && now.Sub(w.reopened) > stuckAfter {
			w.stuck = true
			w.log("error", "input: the stalled input does not answer and cannot be reopened; restart the program")
		}
		return
	}
	if !w.flowed && w.gotNew.Load() && w.flowing != nil {
		w.flowed = true
		w.flowing()
	}
	quiet := now.Sub(time.Unix(0, w.lastNew.Load()))
	if quiet < w.after {
		if w.warned {
			w.warned = false
			w.log("info", "input: audio is arriving again")
		}
		return
	}
	if w.warned {
		return
	}
	w.warned = true
	if now.Sub(time.Unix(0, w.lastAny.Load())) >= w.after {
		if w.reopen != nil {
			w.log("warn", fmt.Sprintf("input: no new samples for %.0f s (the input has stopped delivering): closing it to open it again", quiet.Seconds()))
			w.reopened = now
			w.reopen()
			return
		}
		w.log("warn", fmt.Sprintf("input: no new samples for %.0f s (the input has stopped delivering; check the device or the radio, and restart the channel if needed)", quiet.Seconds()))
	} else {
		w.log("warn", fmt.Sprintf("input: the audio has been silent for %.0f s (nothing but the lowest bit changes): the program or receiver feeding this input may have stopped, or the input is muted or disconnected", quiet.Seconds()))
	}
}
