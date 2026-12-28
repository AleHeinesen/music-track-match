// Command evaluate reports retrieval, fixed-pool ranking and decision quality
// separately. All timings exclude network I/O and use synthetic provider pages.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"slices"
	"time"

	tm "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/AleHeinesen/music-track-match/reference/go/internal/replay"
)

type decisions struct {
	Accepted, Wrong, Rejected, FalseAcceptsWithoutMatch                      int
	Coverage, ErrorAmongAccepted, RejectionRate, FalseAcceptRateWithoutMatch *float64
}

func ratio(n, d int) *float64 {
	if d == 0 {
		return nil
	}
	v := float64(n) / float64(d)
	return &v
}
func (d *decisions) add(id string, correct []string) {
	if id == "" {
		d.Rejected++
		return
	}
	d.Accepted++
	if !slices.Contains(correct, id) {
		d.Wrong++
		if len(correct) == 0 {
			d.FalseAcceptsWithoutMatch++
		}
	}
}
func (d *decisions) finish(n, absent int) {
	d.Coverage = ratio(d.Accepted, n)
	d.ErrorAmongAccepted = ratio(d.Wrong, d.Accepted)
	d.RejectionRate = ratio(d.Rejected, n)
	d.FalseAcceptRateWithoutMatch = ratio(d.FalseAcceptsWithoutMatch, absent)
}

func main() {
	file := flag.String("file", "../../testdata/recording_decisions.json", "offline JSON suite")
	repeat := flag.Int("repeat", 1, "timing repetitions per case")
	flag.Parse()
	data, err := os.ReadFile(*file)
	if err != nil {
		log.Fatal(err)
	}
	var suite replay.Suite
	if err = json.Unmarshal(data, &suite); err != nil {
		log.Fatal(err)
	}
	report, err := evaluate(suite, *repeat)
	if err != nil {
		log.Fatal(err)
	}
	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(b))
}

type totals struct {
	playback, write                                    decisions
	times                                              []time.Duration
	n, positive, rankable, top, ties, wrong, abstained int
	calls, writes                                      int
	first, rank, recall                                map[int]int
}

func newTotals() *totals {
	return &totals{
		first: map[int]int{}, rank: map[int]int{},
		recall: map[int]int{1: 0, 3: 0, 10: 0},
	}
}

func (t *totals) add(tc replay.Case, result replay.Outcome, firstRun bool) {
	if result.Auto != "" && slices.Contains(tc.Correct, result.Auto) {
		t.times = append(t.times, result.Elapsed)
	}
	if !firstRun {
		return
	}
	t.n++
	t.calls += result.Calls
	t.writes += result.WriteCalls
	if !result.HasTop {
		t.abstained++
	} else if result.Rank != 1 {
		t.wrong++
	}
	if len(tc.Correct) > 0 {
		t.positive++
		t.first[result.FirstCall]++
		t.rank[result.Rank]++
		if slices.ContainsFunc(tc.Candidates, func(row tm.Track) bool { return slices.Contains(tc.Correct, row.ID) }) {
			t.rankable++
		}
		if result.Rank == 1 {
			t.top++
		}
		for k := range t.recall {
			if result.Retrieved > 0 && result.Retrieved <= k {
				t.recall[k]++
			}
		}
	}
	if result.Tied {
		t.ties++
	}
	t.playback.add(result.Auto, tc.Correct)
	t.write.add(result.Write, tc.Correct)
}

func (t *totals) report() map[string]any {
	t.playback.finish(t.n, t.n-t.positive)
	t.write.finish(t.n, t.n-t.positive)
	slices.Sort(t.times)
	percentile := func(p float64) any {
		if len(t.times) == 0 {
			return nil
		}
		return float64(t.times[int(math.Ceil(p*float64(len(t.times))))-1]) / 1e3
	}
	return map[string]any{
		"cases": t.n, "matchable": t.positive, "absent": t.n - t.positive,
		"rawRecallAt1": ratio(t.recall[1], t.positive), "rawRecallAt3": ratio(t.recall[3], t.positive), "rawRecallAt10": ratio(t.recall[10], t.positive),
		"firstCorrectQueryCounts_0Miss": t.first, "fixedRankCounts_0Miss": t.rank,
		"fixedTop1WhenPresent": ratio(t.top, t.rankable), "fixedTieRate": ratio(t.ties, t.n),
		"fixedAbstained": t.abstained, "fixedWrongTop1": t.wrong,
		"fixedWrongAmongReturned": ratio(t.wrong, t.n-t.abstained),
		"playback":                t.playback, "write": t.write,
		"meanSearchCallsPlayback": ratio(t.calls, t.n), "meanSearchCallsWrite": ratio(t.writes, t.n),
		"correctPlayableLocalMicroseconds": map[string]any{"samples": len(t.times), "p50": percentile(.50), "p95": percentile(.95)},
	}
}

// A case can contribute to multiple diagnostic slices, but only once per
// slice and once in the full report. Repetitions only supply timing samples.
func evaluate(suite replay.Suite, repeat int) (map[string]any, error) {
	if len(suite.Cases) == 0 || repeat < 1 {
		return nil, fmt.Errorf("expected cases and positive repeat count")
	}
	all := newTotals()
	groups := map[string]*totals{}
	m := tm.Default()
	for _, tc := range suite.Cases {
		buckets := []*totals{all}
		for _, name := range tc.Groups {
			if name == "" {
				continue
			}
			if groups[name] == nil {
				groups[name] = newTotals()
			}
			if !slices.Contains(buckets, groups[name]) {
				buckets = append(buckets, groups[name])
			}
		}
		for i := range repeat {
			result, err := replay.Run(m, tc)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", tc.Name, err)
			}
			for _, bucket := range buckets {
				bucket.add(tc, result, i == 0)
			}
		}
	}
	report := all.report()
	if len(groups) > 0 {
		breakdown := map[string]any{}
		for name, bucket := range groups {
			breakdown[name] = bucket.report()
		}
		report["groups"] = breakdown
	}
	return report, nil
}
