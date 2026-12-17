package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"navtex/internal/config"
	"navtex/internal/eval"
)

// Decoding every case from a few different starts (-offsets) and comparing two such runs (-against) separates the effect
// of a change from where the blocks of the signal chain happen to fall: a clip cut 25 ms later already decodes
// differently. The figures of a case are totals over its starts; the JSON has one entry per case and start
// ("name@25ms"), so a later run can be compared with it.

func offsetKey(name string, off time.Duration) string {
	return fmt.Sprintf("%s@%gms", name, float64(off)/float64(time.Millisecond))
}

// total is a case's figures summed over its starts.
type total struct {
	bad, words, msgs, runs int
	hashes                 []string
}

func sumOf(rs map[string]eval.Result, name string, offs []time.Duration) (total, bool) {
	var t total
	for _, o := range offs {
		r, ok := rs[offsetKey(name, o)]
		if !ok && o == 0 {
			r, ok = rs[name] // (a plain -json run, from the start only)
		}
		if !ok {
			return t, false
		}
		t.bad += r.Unreadable
		t.words += r.Words
		t.msgs += r.Messages
		t.runs++
		t.hashes = append(t.hashes, r.TextHash)
	}
	return t, true
}

func runOffsets(cases []eval.Case, offs []time.Duration, clips string, jobs int, sets []string, saved bool, against, jsonOut, textDir string, tolBad, tolWords int) int {
	var ref map[string]eval.Result
	if against != "" {
		b, err := os.ReadFile(against)
		if err != nil {
			fatal(err)
		}
		if err := json.Unmarshal(b, &ref); err != nil {
			fatal(fmt.Errorf("%s: %v", against, err))
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	type job struct {
		c   eval.Case
		off time.Duration
	}
	var jobsList []job
	for _, c := range cases {
		for _, o := range offs {
			jobsList = append(jobsList, job{c, o})
		}
	}
	res := make(map[string]eval.Result, len(jobsList))
	var mu sync.Mutex
	var wg sync.WaitGroup
	var firstErr error
	sem := make(chan struct{}, jobs)
	for _, j := range jobsList {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r, t, err := eval.RunAt(ctx, clips, j.c, config.Default(), sets, saved, j.off)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			k := offsetKey(j.c.Name, j.off)
			res[k] = r
			if textDir != "" {
				writeText(filepath.Join(textDir, k+".txt"), t)
			}
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		fatal(fmt.Errorf("interrupted"))
	}
	if firstErr != nil {
		fatal(firstErr)
	}

	n := len(offs)
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	if ref != nil {
		fmt.Fprintln(tw, "case\twords\tbad\tmsgs\t\u0394words\t\u0394bad\t\u0394msgs\tresult\t")
	} else {
		fmt.Fprintln(tw, "case\twords\tbad\tmsgs\t")
	}
	counts := map[string]int{}
	var all, allRef total
	compared := 0
	for _, c := range cases {
		t, _ := sumOf(res, c.Name, offs)
		if !c.Has("noise") {
			all.words, all.bad, all.msgs = all.words+t.words, all.bad+t.bad, all.msgs+t.msgs
		}
		if ref == nil {
			fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t\n", c.Name, t.words, t.bad, t.msgs)
			continue
		}
		r, ok := sumOf(ref, c.Name, offs)
		if !ok {
			counts["new"]++
			fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t\t\t\tnot in %s\t\n", c.Name, t.words, t.bad, t.msgs, filepath.Base(against))
			continue
		}
		compared++
		if !c.Has("noise") {
			allRef.words, allRef.bad, allRef.msgs = allRef.words+r.words, allRef.bad+r.bad, allRef.msgs+r.msgs
		}
		dw, db, dm := t.words-r.words, t.bad-r.bad, t.msgs-r.msgs
		up := dw > tolWords*n || db < -tolBad*n || dm > 0
		down := dw < -tolWords*n || db > tolBad*n || dm < 0
		if c.Has("noise") { // a recording without a signal: any text is worse
			up, down = false, t.words > r.words || t.msgs > r.msgs
		}
		v := "same"
		switch {
		case up && down:
			v = "mixed"
		case up:
			v = "better"
		case down:
			v = "worse"
		case strings.Join(t.hashes, ",") != strings.Join(r.hashes, ","):
			v = "changed"
		}
		counts[v]++
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%+d\t%+d\t%+d\t%s\t\n", c.Name, t.words, t.bad, t.msgs, dw, db, dm, v)
	}
	tw.Flush()
	ms := make([]string, n)
	for i, o := range offs {
		ms[i] = fmt.Sprintf("%g", float64(o)/float64(time.Millisecond))
	}
	fmt.Printf("\n%d cases, each from %d start(s): %s ms\n", len(cases), n, strings.Join(ms, ", "))
	if ref != nil {
		var vs []string
		for _, v := range []string{"same", "changed", "better", "worse", "mixed", "new"} {
			if counts[v] > 0 {
				vs = append(vs, fmt.Sprintf("%d %s", counts[v], v))
			}
		}
		fmt.Printf("against %s: %s\n", against, strings.Join(vs, ", "))
		fmt.Printf("clips with a signal, totals over the starts: vocabulary words %d (was %d), unreadable characters %d (was %d), complete messages %d (was %d)\n",
			all.words, allRef.words, all.bad, allRef.bad, all.msgs, allRef.msgs)
	} else {
		fmt.Printf("clips with a signal, totals over the starts: vocabulary words %d, unreadable characters %d, complete messages %d\n", all.words, all.bad, all.msgs)
	}
	if len(sets) > 0 {
		fmt.Printf("with -set %s\n", strings.Join(sets, " -set "))
	}
	if jsonOut != "" {
		b, _ := json.MarshalIndent(res, "", " ")
		if err := os.WriteFile(jsonOut, append(b, '\n'), 0o644); err != nil {
			fatal(err)
		}
	}
	if counts["worse"]+counts["mixed"] > 0 {
		return 1
	}
	return 0
}
