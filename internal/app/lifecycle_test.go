package app

import (
	"context"
	"io"
	"testing"
	"time"

	"navtex/internal/config"
	"navtex/internal/engine"
	"navtex/internal/iq"
	"navtex/internal/source"
	"navtex/internal/store"
)

// A setting that a running channel can take, changed while the channel's input is still being opened, reaches the engine
// once it runs (it used to be lost until the next restart: there was no running channel to send it to).
func TestSettingChangedWhileOpeningReachesTheEngine(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	opening := make(chan struct{})
	release := make(chan struct{})
	orig := openSource
	openSource = func(ctx context.Context, c config.Config, o ...source.Option) (*source.Opened, error) {
		close(opening)
		<-release
		return orig(ctx, c, o...)
	}
	defer func() { openSource = orig }()

	cfg := config.Default()
	cfg.Input.Source = "file"
	cfg.Input.File.Path = reviewWAV(t, dir, 20)
	cfg.Input.File.Realtime = true
	r := New(dir, cfg, st, Hooks{})
	r.Start()
	defer r.Stop()
	<-opening
	notch := 0.0
	restart, err := r.Modify(func(c *config.Config) error {
		tu := c.Tuning()
		tu.NotchHz, tu.NotchWidthHz = 2000, 40 // (the receiver window of a 516 kHz recording of 518 kHz is centred at 2000 Hz)
		c.SetTuning(tu)
		return nil
	})
	if err != nil || restart {
		t.Fatalf("modify: restart %v, err %v", restart, err)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if r.Do(0, func(e *engine.Engine) { notch = e.NotchDelayS() }) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if notch <= 0 {
		t.Errorf("the notch set while the input was opening is not in the engine (delay %v s)", notch)
	}
}

// stuck is an input whose Read cannot be interrupted (standard input on a silent pipe): it returns only when released.
type stuck struct{ release chan struct{} }

func (s *stuck) SampleRate() float64 { return 48000 }
func (s *stuck) CentreHz() float64   { return 516000 }
func (s *stuck) Kind() iq.Kind       { return iq.IQ }
func (s *stuck) Read(dst []complex64) (int, error) {
	<-s.release
	return 0, io.EOF
}

// Stopping a channel whose input does not return gives up after stopWait instead of hanging Stop (and every later
// start, stop and restart) for good.
func TestStopDoesNotHangOnAStuckInput(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	in := &stuck{release: make(chan struct{})}
	defer close(in.release)
	read := make(chan struct{})
	orig, origWait := openSource, stopWait
	openSource = func(ctx context.Context, c config.Config, o ...source.Option) (*source.Opened, error) {
		close(read)
		return &source.Opened{Source: in, Info: "stuck", Close: func() error { return nil }, Live: true}, nil
	}
	stopWait = 300 * time.Millisecond
	defer func() { openSource, stopWait = orig, origWait }()

	cfg := config.Default()
	cfg.Input.Source = "file"
	cfg.Input.File.Path = "unused.wav"
	r := New(dir, cfg, st, Hooks{})
	r.Start()
	<-read
	time.Sleep(50 * time.Millisecond)
	stopped := make(chan struct{})
	go func() { r.Stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop hangs on an input that does not return")
	}
}
