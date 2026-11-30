// Package bench runs one candidate repeatedly and aggregates its metrics.
package bench

import (
	"context"
	"math"
	"slices"

	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/metrics"
	"hop.top/ben/internal/run"
	"hop.top/ben/internal/spec"
)

// Options controls repetition. Zero value = one measured run, no warmup,
// mean (single-shot behaviour).
type Options struct {
	Repeat    int    // measured runs; <1 means 1
	Warmup    int    // discarded runs before measuring
	Aggregate string // mean (default) | median | p95
}

// Outcome is the result of measuring one candidate.
type Outcome struct {
	Output  string // output of the last run
	Metrics map[string]float64
	Trials  []map[string]float64 // one map per measured run
	Stats   map[string]run.MetricStat
	Err     error // first infrastructure error; stops further runs

	// Stop is non-nil when any measured trial was stopped early by the
	// adapter (see adapter eva). Metrics then omit every metric the stopped
	// trial could not report, rather than averaging partial and full runs.
	Stop *StopInfo

	// Skipped lists categories the adapter skipped without being asked to
	// (eva preflight gate), merged across measured trials in first-seen
	// order. Unlike Stop, the run is still scored.
	Skipped []string
}

// StopInfo describes an early-stopped candidate run.
type StopInfo struct {
	Reason string
	NotRun int
}

// Measure runs a Warmup times (discarded) then Repeat times, strictly
// sequentially, collecting names from each measured result. Metrics holds
// the configured aggregate of the trials; Trials and Stats keep the spread.
func Measure(ctx context.Context, a adapter.Adapter, c spec.Candidate,
	input map[string]string, names []string, opt Options) *Outcome {
	repeat := max(opt.Repeat, 1)
	out := &Outcome{}

	for i := 0; i < opt.Warmup+repeat; i++ {
		res, err := a.Run(ctx, c, input)
		if res != nil {
			out.Output = res.Output
		}
		if res != nil && i >= opt.Warmup {
			out.Trials = append(out.Trials, collect(res, names))
			if stop, ok := stopOf(res); ok && out.Stop == nil {
				out.Stop = &stop
			}
		}
		if res != nil && i >= opt.Warmup {
			out.Skipped = mergeNames(out.Skipped, res.Metadata["skipped_categories"])
		}
		if err != nil {
			out.Err = err
			break
		}
	}

	if out.Stop != nil {
		dropPartialMetrics(out.Trials)
	}
	out.Metrics = run.AggregateMetrics(out.Trials, opt.Aggregate)
	out.Stats = run.ComputeStats(out.Trials)
	return out
}

// mergeNames appends the names in v (a []string) missing from dst.
func mergeNames(dst []string, v any) []string {
	names, _ := v.([]string)
	for _, n := range names {
		if !slices.Contains(dst, n) {
			dst = append(dst, n)
		}
	}
	return dst
}

// collect gathers the named metrics from one result: plugin-reported values
// first, then registered builtins. NaN (unmeasured) values are omitted.
func collect(res *adapter.Result, names []string) map[string]float64 {
	got := map[string]float64{}
	if pd, ok := res.Metadata["plugin_directions"].(map[string]string); ok {
		for k, d := range pd {
			if dir, ok := metrics.ParseDirection(d); ok {
				metrics.SetDirection(k, dir)
			}
		}
	}
	if pm, ok := res.Metadata["plugin_metrics"].(map[string]float64); ok {
		for k, v := range pm {
			got[k] = v
		}
	}
	for _, n := range names {
		if _, ok := got[n]; ok {
			continue
		}
		if m, ok := metrics.Get(n); ok {
			if v := m.Collect(res); !math.IsNaN(v) {
				got[n] = v
			}
		}
	}
	return got
}

// stopOf reads the stop marker an adapter leaves in result metadata.
func stopOf(res *adapter.Result) (StopInfo, bool) {
	if stopped, _ := res.Metadata["stopped_early"].(bool); !stopped {
		return StopInfo{}, false
	}
	info := StopInfo{}
	info.Reason, _ = res.Metadata["stop_reason"].(string)
	info.NotRun, _ = res.Metadata["not_run"].(int)
	return info, true
}

// dropPartialMetrics keeps only the metrics present in every trial, so a
// candidate with a stopped trial is not scored on the trials that finished.
func dropPartialMetrics(trials []map[string]float64) {
	for _, t := range trials {
		for k := range t {
			for _, o := range trials {
				if _, ok := o[k]; !ok {
					delete(t, k)
					break
				}
			}
		}
	}
}
