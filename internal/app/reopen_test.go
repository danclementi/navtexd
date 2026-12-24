package app

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"navtex/internal/config"
	"navtex/internal/iq"
	"navtex/internal/source"
	"navtex/internal/store"
)

// stalling is a live input that delivers noise for a while and then stops delivering (a radio that stopped sending): its
// Read waits until the context of Open is cancelled, as a real network or device input does.
type stalling struct {
	ctx   context.Context
	left  int // samples still delivered
	phase float64
}

func (s *stalling) SampleRate() float64 { return 8000 }
func (s *stalling) CentreHz() float64   { return 516000 }
func (s *stalling) Kind() iq.Kind       { return iq.IQ }
func (s *stalling) Read(dst []complex64) (int, error) {
	if s.left <= 0 {
		<-s.ctx.Done()
		return 0, s.ctx.Err()
	}
	time.Sleep(5 * time.Millisecond)
	n := min(len(dst), s.left, 40)
	for i := range n {
		s.phase += 0.3
		dst[i] = complex(float32(math.Cos(s.phase)), float32(math.Sin(s.phase)))
	}
	s.left -= n
	return n, nil
}

func TestWatchdogReopensAStalledInput(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var opens atomic.Int32
	orig := openSource
	openSource = func(ctx context.Context, c config.Config, o ...source.Option) (*source.Opened, error) {
		n := opens.Add(1)
		if n == 2 { // the radio is still off at the first reopening
			return nil, context.DeadlineExceeded
		}
		left := 400
		if n >= 4 {
			left = 1 << 30 // it works again
		}
		return &source.Opened{Source: &stalling{ctx: ctx, left: left}, Info: "test radio", Close: func() error { return nil }, Live: true}, nil
	}
	reopenScale.Store(20) // 2 s -> 40 ms, 15 s -> 300 ms
	stuckAfter = 1500 * time.Millisecond
	defer func() { openSource = orig; reopenScale.Store(1000); stuckAfter = 10 * time.Second }()

	var mu sync.Mutex
	var logs []string
	cfg := config.Default()
	cfg.Input.Source = "device"
	cfg.Input.WatchdogS = 1
	r := New(dir, cfg, st, Hooks{Log: func(e store.SyslogEntry) { mu.Lock(); logs = append(logs, e.Text); mu.Unlock() }})
	r.Start()
	defer r.Stop()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) && opens.Load() < 4 {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(2500 * time.Millisecond) // the fourth input delivers: the watchdog says so
	mu.Lock()
	all := strings.Join(logs, "\n")
	mu.Unlock()
	if opens.Load() != 4 {
		t.Fatalf("opened %d times, want 4\n%s", opens.Load(), all)
	}
	for _, want := range []string{"closing it to open it again", "auto stop/restart initiated", "input reopened: test radio", "samples are arriving again after reopening"} {
		if !strings.Contains(all, want) {
			t.Errorf("log lacks %q:\n%s", want, all)
		}
	}
	if st := r.State(0); !st.Running {
		t.Errorf("not running at the end: %+v", st)
	}
	if strings.Contains(all, "cannot be reopened") { // (the watchdog of an input that was reopened fine must not go on)
		t.Errorf("a reopened input was reported as stuck:\n%s", all)
	}
	if strings.Contains(all, "context canceled") {
		t.Errorf("a reopening was logged as a read error:\n%s", all)
	}
}

// Off: only a warning, the input is not touched.
func TestWatchdogReopenOff(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var opens atomic.Int32
	orig := openSource
	openSource = func(ctx context.Context, c config.Config, o ...source.Option) (*source.Opened, error) {
		opens.Add(1)
		return &source.Opened{Source: &stalling{ctx: ctx, left: 400}, Info: "test radio", Close: func() error { return nil }, Live: true}, nil
	}
	defer func() { openSource = orig }()
	cfg := config.Default()
	cfg.Input.Source = "device"
	cfg.Input.WatchdogS = 1
	cfg.Input.WatchdogReopen = false
	r := New(dir, cfg, st, Hooks{})
	r.Start()
	defer r.Stop()
	time.Sleep(3 * time.Second)
	if opens.Load() != 1 {
		t.Errorf("opened %d times with watchdog_reopen off", opens.Load())
	}
}

// A channel that shares the stalled input starts again after its owner has reopened it.
func TestWatchdogReopenWithSharedInput(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var opens atomic.Int32
	orig := openSource
	openSource = func(ctx context.Context, c config.Config, o ...source.Option) (*source.Opened, error) {
		left := 1 << 30
		if opens.Add(1) == 1 {
			left = 400
		}
		return &source.Opened{Source: &stalling{ctx: ctx, left: left}, Info: "test radio", Close: func() error { return nil }, Live: true}, nil
	}
	reopenScale.Store(20)
	defer func() { openSource = orig; reopenScale.Store(1000) }()
	var mu sync.Mutex
	var logs []string
	cfg := config.Default()
	cfg.Input.Source = "device"
	cfg.Input.WatchdogS = 1
	cfg.Extra[0].Enabled = true
	cfg.EditChannel(1, func(c *config.Config) {
		c.Input.Source = "stdin"
		c.Input.SharedFrom = 1
		c.Channel.FrequencyHz = 518000
	})
	if err := cfg.Validate(); err != nil {
		t.Skip("config not accepted:", err)
	}
	r := New(dir, cfg, st, Hooks{Log: func(e store.SyslogEntry) { mu.Lock(); logs = append(logs, e.Text); mu.Unlock() }})
	r.Start()
	defer r.Stop()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := strings.Contains(strings.Join(logs, "\n"), "whose input it uses, started again")
		mu.Unlock()
		if done && r.State(1).Running {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	all := strings.Join(logs, "\n")
	mu.Unlock()
	if opens.Load() != 2 || !r.State(1).Running || !r.State(0).Running {
		t.Fatalf("opens %d, channel 1 %+v, channel 2 %+v\n%s", opens.Load(), r.State(0), r.State(1), all)
	}
}

// failing is a live input that delivers noise for a while and then fails, as a radio does whose server is restarted.
type failing struct{ stalling }

func (s *failing) Read(dst []complex64) (int, error) {
	if s.left <= 0 {
		return 0, errors.New("the radio (10.0.0.1) has stopped sending data")
	}
	return s.stalling.Read(dst)
}

// A live input that fails by itself (or cannot be opened at first) is opened again, and a channel sharing it follows.
func TestFailedInputIsOpenedAgain(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var opens atomic.Int32
	orig := openSource
	openSource = func(ctx context.Context, c config.Config, o ...source.Option) (*source.Opened, error) {
		switch opens.Add(1) {
		case 1: // the server is not up yet when the program starts
			return nil, errors.New("no answer from the radio")
		case 2:
			return &source.Opened{Source: &failing{stalling{ctx: ctx, left: 800}}, Info: "test radio", Close: func() error { return nil }, Live: true}, nil
		case 3: // being restarted
			return nil, errors.New("no answer from the radio")
		}
		return &source.Opened{Source: &stalling{ctx: ctx, left: 1 << 30}, Info: "test radio", Close: func() error { return nil }, Live: true}, nil
	}
	reopenScale.Store(20)
	defer func() { openSource = orig; reopenScale.Store(1000) }()
	var mu sync.Mutex
	var logs []string
	cfg := config.Default()
	cfg.Input.Source = "device"
	cfg.Input.WatchdogS = 1
	cfg.Extra[0].Enabled = true
	cfg.EditChannel(1, func(c *config.Config) {
		c.Input.Source = "stdin"
		c.Input.SharedFrom = 1
		c.Channel.FrequencyHz = 518000
	})
	if err := cfg.Validate(); err != nil {
		t.Skip("config not accepted:", err)
	}
	r := New(dir, cfg, st, Hooks{Log: func(e store.SyslogEntry) { mu.Lock(); logs = append(logs, e.Text); mu.Unlock() }})
	r.Start()
	defer r.Stop()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && !(opens.Load() >= 4 && r.State(0).Running && r.State(1).Running) {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	all := strings.Join(logs, "\n")
	mu.Unlock()
	if opens.Load() != 4 || !r.State(0).Running || !r.State(1).Running {
		t.Fatalf("opens %d, channel 1 %+v, channel 2 %+v\n%s", opens.Load(), r.State(0), r.State(1), all)
	}
	for _, want := range []string{"no answer from the radio (trying again in", "read: the radio (10.0.0.1) has stopped sending data", "auto stop/restart initiated", "input reopened: test radio"} {
		if !strings.Contains(all, want) {
			t.Errorf("log lacks %q:\n%s", want, all)
		}
	}
}
