package app

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

func TestInputWatch(t *testing.T) {
	var logs []string
	w := newInputWatch(10*time.Second, func(l, s string) { logs = append(logs, l+": "+s) })
	base := time.Unix(0, w.lastNew.Load())
	w.check(base.Add(9 * time.Second))
	if len(logs) != 0 {
		t.Fatalf("early warning: %v", logs)
	}
	// blocks keep arriving, but constant: "not changed"
	w.lastAny.Store(base.Add(11 * time.Second).UnixNano())
	w.check(base.Add(11 * time.Second))
	w.check(base.Add(12 * time.Second)) // reported once only
	if len(logs) != 1 || !strings.Contains(logs[0], "has been silent") {
		t.Fatalf("logs %v", logs)
	}
	w.lastNew.Store(base.Add(13 * time.Second).UnixNano())
	w.check(base.Add(14 * time.Second))
	if len(logs) != 2 || !strings.Contains(logs[1], "arriving again") {
		t.Fatalf("logs %v", logs)
	}
	// nothing at all
	w.check(base.Add(30 * time.Second))
	if len(logs) != 3 || !strings.Contains(logs[2], "no new samples") {
		t.Fatalf("logs %v", logs)
	}
}

func TestDeadAudio(t *testing.T) {
	lsb := float32(1.0 / 32768)
	rng := rand.New(rand.NewPCG(1, 2))
	block := func(f func(i int) complex64) []complex64 {
		b := make([]complex64, 16384)
		for i := range b {
			b[i] = f(i)
		}
		return b
	}
	for _, c := range []struct {
		name string
		b    []complex64
		dead bool
	}{
		{"zeros", block(func(int) complex64 { return 0 }), true},
		{"a constant", block(func(int) complex64 { return 0.25 }), true},
		// Muzychenko's VAC after its feeding program stopped: 0 and one 16-bit step either side
		{"lowest bit flickering", block(func(int) complex64 { return complex(lsb*float32(rng.IntN(3)-1), 0) }), true},
		// the weakest real noise from a 16-bit path still takes many values
		{"16-bit noise at -78 dBFS", block(func(int) complex64 { return complex(float32(math.Round(rng.NormFloat64()*4))*lsb, 0) }), false},
		// a quiet 24-bit radio: I/Q far below one 16-bit step
		{"24-bit I/Q at -110 dBFS", block(func(int) complex64 {
			return complex(float32(rng.NormFloat64()*3e-6), float32(rng.NormFloat64()*3e-6))
		}), false},
	} {
		if got := dead(c.b); got != c.dead {
			t.Errorf("%s: dead = %v, want %v", c.name, got, c.dead)
		}
	}
}
