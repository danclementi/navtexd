package app

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"navtex/internal/config"
	"navtex/internal/store"
)

func queueRunner(t *testing.T) (*Runner, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(dir, config.Default(), st, Hooks{}), st
}

func msg(i int) store.Record {
	return store.Record{Channel: 518000, Received: time.Date(2026, 12, 1, 0, 0, i, 0, time.UTC), Kind: "message", B1: "A", B2: "A",
		Serial: fmt.Sprintf("%02d", i), Lines: []store.Line{{Text: fmt.Sprintf("ZCZC AA%02d", i)}, {Text: "SOME TEXT"}, {Text: "NNNN"}}}
}

// While storing is held up (a long database task), queueing a record does not wait; once storing goes on, the records are
// stored in the order they were finished, and flush returns only after them.
func TestQueueDoesNotWaitAndKeepsOrder(t *testing.T) {
	r, st := queueRunner(t)
	hold := make(chan struct{})
	var held atomic.Bool
	r.Enrich = func(rec *store.Record) {
		if held.CompareAndSwap(false, true) {
			<-hold
		}
	}
	var order []string
	r.h.Record = func(rec store.Record) { order = append(order, rec.Serial) }
	c := r.chains[0]
	start := time.Now()
	for i := 0; i < 50; i++ {
		r.queueRecord(c, msg(i))
	}
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("queueing 50 records while storing is held up took %v", d)
	}
	flushed := make(chan struct{})
	go func() { r.in.flush(); close(flushed) }()
	select {
	case <-flushed:
		t.Fatal("flush returned while the records were not stored")
	case <-time.After(100 * time.Millisecond):
	}
	close(hold)
	select {
	case <-flushed:
	case <-time.After(10 * time.Second):
		t.Fatal("flush did not return")
	}
	if len(order) != 50 || c.stored.Load() != 50 {
		t.Fatalf("%d records handed on, %d counted stored", len(order), c.stored.Load())
	}
	for i, s := range order {
		if s != fmt.Sprintf("%02d", i) {
			t.Fatalf("order: %v", order)
		}
	}
	if n := st.Count(); n != 50 {
		t.Errorf("%d records in the database", n)
	}
}

// A record whose processing panics is skipped and logged; the records after it are still stored.
func TestQueueSurvivesAPanic(t *testing.T) {
	r, _ := queueRunner(t)
	var logged atomic.Value
	r.h.Log = func(e store.SyslogEntry) {
		if strings.Contains(e.Text, "internal error while storing") {
			logged.Store(e.Text)
		}
	}
	r.Enrich = func(rec *store.Record) {
		if rec.Serial == "01" {
			panic("boom")
		}
	}
	c := r.chains[0]
	for i := 0; i < 3; i++ {
		r.queueRecord(c, msg(i))
	}
	r.in.flush()
	if c.stored.Load() != 2 {
		t.Errorf("%d stored, want 2 (the one that panicked is skipped)", c.stored.Load())
	}
	if logged.Load() == nil {
		t.Error("the panic was not logged")
	}
}

// The queue's goroutine ends when there is nothing to do.
func TestQueueLeavesNoGoroutine(t *testing.T) {
	r, _ := queueRunner(t)
	r.queueRecord(r.chains[0], msg(1))
	r.in.flush()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r.in.mu.Lock()
		busy := r.in.busy
		r.in.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("the queue's goroutine is still running with nothing to do")
}
