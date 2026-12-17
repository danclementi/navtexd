// Command navtexeval decodes every saved clip and compares the result with a stored baseline. Run it from the
// repository root before and after a change to the signal chain:
//
//	go run ./cmd/navtexeval                       compare with eval/baseline.json (exit 1 if a clip got worse)
//	go run ./cmd/navtexeval -update               accept the present results as the new baseline
//	go run ./cmd/navtexeval -set receiver.blanker_threshold=0     the same corpus with an option changed (ablation)
//	go run ./cmd/navtexeval -only 518 -v          only cases whose name contains "518", with the first difference of each
//
// The clips are the WAV files (and their .json sidecars) in navtex-data/clips; eval/manifest.json adds cases (the same
// clip with other options) and tags (noise: a recording without a signal). See eval/README.md.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"navtex/internal/config"
	"navtex/internal/eval"
)

type setFlags []string

func (s *setFlags) String() string     { return strings.Join(*s, ",") }
func (s *setFlags) Set(v string) error { *s = append(*s, v); return nil }

func main() {
	var (
		clips   = flag.String("clips", filepath.Join("navtex-data", "clips"), "directory of saved clips")
		dir     = flag.String("dir", "eval", "directory with manifest.json, baseline.json and baseline/ (the decoded texts)")
		update  = flag.Bool("update", false, "write the results of this run into the baseline (cases not run keep their entries)")
		prune   = flag.Bool("prune", false, "with -update on a full run: drop the baseline entries of cases that were not run")
		only    = flag.String("only", "", "run only the cases whose name contains this text")
		jobs    = flag.Int("j", max(1, runtime.NumCPU()/2), "cases decoded at the same time")
		textDir = flag.String("text", "", "also write the decoded text of every case into this directory")
		jsonOut = flag.String("json", "", "also write the results as JSON to this file")
		verbose = flag.Bool("v", false, "show where the text first differs for every case that changed")
		list    = flag.Bool("list", false, "list the cases and exit")
		strict  = flag.Bool("strict", false, "exit 1 for any change of the text, not only for a worse result")
		tolBad  = flag.Int("tol-unreadable", eval.DefaultTolerance.Unreadable, "unreadable characters a result may differ by before it counts as better or worse")
		tolLock = flag.Float64("tol-lock", eval.DefaultTolerance.LockS, "seconds the first lock may differ by")
		tolUnl  = flag.Int("tol-unlocks", eval.DefaultTolerance.Unlocks, "unlocks a result may differ by")
		saved   = flag.Bool("saved", false, "apply the receiver and decoder settings saved in each clip's .json, as the live decoder ran (not with -update)")
		offsets = flag.String("offsets", "0", "decode every case from these starts, in milliseconds into the clip (e.g. 0,25,50); with more than one, or with -against, the figures are totals over the starts")
		against = flag.String("against", "", "compare with the -json file of an earlier run (with the same -offsets) instead of the baseline")
		tolW    = flag.Int("tol-words", 2, "vocabulary words a case may differ by, per start, before it counts as better or worse (with -offsets / -against)")
		sets    setFlags
	)
	flag.Var(&sets, "set", "option=value applied to every case (repeatable), as for navtex -set")
	flag.Parse()
	if *prune && (!*update || *only != "") {
		fatal(fmt.Errorf("-prune goes with -update on a full run (no -only)"))
	}
	if *update && len(sets) > 0 {
		fatal(fmt.Errorf("-update with -set would store a baseline that is not the program's own settings"))
	}

	if *update && *saved {
		fatal(fmt.Errorf("-update with -saved would store a baseline that is not the program's own settings"))
	}

	var offs []time.Duration
	for _, f := range strings.Split(*offsets, ",") {
		ms, err := strconv.ParseFloat(strings.TrimSpace(f), 64)
		if err != nil || ms < 0 {
			fatal(fmt.Errorf("-offsets: %q is not a number of milliseconds", f))
		}
		offs = append(offs, time.Duration(ms*float64(time.Millisecond)))
	}
	multi := len(offs) > 1 || offs[0] != 0 || *against != ""
	if multi && *update {
		fatal(fmt.Errorf("-update stores the baseline, which is decoded from the start of each clip: not with -offsets or -against"))
	}

	man, err := eval.LoadManifest(filepath.Join(*dir, "manifest.json"))
	if err != nil {
		fatal(err)
	}
	all, err := eval.Discover(*clips, man)
	if err != nil {
		fatal(err)
	}
	var cases []eval.Case
	for _, c := range all {
		if *only == "" || strings.Contains(c.Name, *only) {
			cases = append(cases, c)
		}
	}
	// a case whose clip is not on this machine is not run (the baseline keeps its entry for a machine that has it)
	var missing []string
	present := cases[:0:0]
	for _, c := range cases {
		if _, err := os.Stat(filepath.Join(*clips, c.Clip)); err != nil {
			missing = append(missing, c.Name)
			continue
		}
		present = append(present, c)
	}
	cases = present
	if len(cases) == 0 {
		fatal(fmt.Errorf("no cases (clips in %s)", *clips))
	}
	if *list {
		for _, c := range cases {
			fmt.Printf("%-40s %s %v %v\n", c.Name, c.Clip, c.Sets, c.Tags)
		}
		return
	}
	if multi {
		os.Exit(runOffsets(cases, offs, *clips, *jobs, sets, *saved, *against, *jsonOut, *textDir, *tolBad, *tolW))
	}
	base, err := eval.LoadBaseline(filepath.Join(*dir, "baseline.json"))
	if err != nil {
		fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	type outcome struct {
		res  eval.Result
		text string
		err  error
	}
	out := make([]outcome, len(cases))
	var wg sync.WaitGroup
	sem := make(chan struct{}, *jobs)
	for i := range cases {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r, t, err := eval.RunWith(ctx, *clips, cases[i], config.Default(), sets, *saved)
			out[i] = outcome{r, t, err}
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		fatal(fmt.Errorf("interrupted"))
	}

	tol := eval.Tolerance{Unreadable: *tolBad, LockS: *tolLock, Unlocks: *tolUnl}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "case\tsec\tchars\tbad\tmsgs\t1st lock\tunlocks\tresult\t")
	counts := map[string]int{}
	var sumBad, sumBadBase, sumMsg, sumMsgBase int
	var details []string
	failed := false
	for i, c := range cases {
		o := out[i]
		if o.err != nil {
			fmt.Fprintf(tw, "%s\t\t\t\t\t\t\tERROR: %v\t\n", c.Name, o.err)
			failed = true
			continue
		}
		verdict, notes := eval.New, []string{"no baseline"}
		b, have := base.Cases[c.Name]
		if have {
			verdict, notes = eval.Compare(c, b, o.res, tol)
		}
		counts[verdict]++
		if !c.Has("noise") {
			sumBad += o.res.Unreadable
			sumMsg += o.res.Messages
			if have {
				sumBadBase += b.Unreadable
				sumMsgBase += b.Messages
			}
		}
		lock := "-"
		if o.res.FirstLockS >= 0 {
			lock = fmt.Sprintf("%.1f s", o.res.FirstLockS)
		}
		fmt.Fprintf(tw, "%s\t%.0f\t%d\t%d\t%d\t%s\t%d\t%s\t%s\n", c.Name, o.res.Seconds, o.res.Chars, o.res.Unreadable, o.res.Messages,
			lock, o.res.Unlocks, verdict, strings.Join(notes, "; "))
		if verdict == eval.Worse || verdict == eval.Mixed || *strict && verdict == eval.Changed {
			failed = true
		}
		if have && verdict != eval.Same && (*verbose || verdict == eval.Worse || verdict == eval.Mixed) {
			if old, err := os.ReadFile(filepath.Join(*dir, "baseline", c.Name+".txt")); err == nil {
				details = append(details, fmt.Sprintf("%s, first difference at %s", c.Name, eval.FirstDifference(string(old), o.text)))
			}
		}
		if *textDir != "" {
			writeText(filepath.Join(*textDir, c.Name+".txt"), o.text)
		}
	}
	tw.Flush()
	fmt.Printf("\n%d cases:", len(cases))
	for _, v := range []string{eval.Same, eval.Changed, eval.Better, eval.Worse, eval.Mixed, eval.New} {
		if counts[v] > 0 {
			fmt.Printf(" %d %s", counts[v], v)
		}
	}
	fmt.Printf("\nclips with a signal: unreadable characters %d (baseline %d), complete messages %d (baseline %d)\n", sumBad, sumBadBase, sumMsg, sumMsgBase)
	if len(sets) > 0 {
		fmt.Printf("with -set %s\n", strings.Join(sets, " -set "))
	}
	known := map[string]bool{}
	for _, c := range all {
		known[c.Name] = true
	}
	var gone []string // baseline cases with no clip here and no manifest entry
	for name := range base.Cases {
		if !known[name] {
			gone = append(gone, name)
		}
	}
	sort.Strings(gone)
	if n := len(missing) + len(gone); n > 0 && *only == "" {
		fmt.Printf("%d baseline cases not run, their clips are not in %s:", n, *clips)
		for _, m := range append(missing, gone...) {
			fmt.Printf("\n    %s", m)
		}
		fmt.Println()
	}
	for _, d := range details {
		fmt.Println("\n" + d)
	}

	if *jsonOut != "" {
		m := map[string]eval.Result{}
		for i, c := range cases {
			m[c.Name] = out[i].res
		}
		b, _ := json.MarshalIndent(m, "", " ")
		if err := os.WriteFile(*jsonOut, append(b, '\n'), 0o644); err != nil {
			fatal(err)
		}
	}
	if *update {
		for _, o := range out {
			if o.err != nil {
				fatal(fmt.Errorf("not updating the baseline: %v", o.err))
			}
		}
		if *prune { // only a full run may drop entries; without -prune every entry stays
			base.Cases = map[string]eval.Result{}
		}
		for i, c := range cases {
			base.Cases[c.Name] = out[i].res
			writeText(filepath.Join(*dir, "baseline", c.Name+".txt"), out[i].text)
		}
		base.Version = 1
		if err := os.MkdirAll(*dir, 0o755); err != nil {
			fatal(err)
		}
		if err := base.Save(filepath.Join(*dir, "baseline.json")); err != nil {
			fatal(err)
		}
		fmt.Printf("baseline updated: %s\n", filepath.Join(*dir, "baseline.json"))
		return
	}
	if failed {
		os.Exit(1)
	}
}

func writeText(path, text string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "navtexeval:", err)
	os.Exit(2)
}
