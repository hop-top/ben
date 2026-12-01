// Package scorer ranks benchmark candidates by their collected metrics.
package scorer

import (
	"fmt"
	"sort"
	"strings"

	"hop.top/ben/internal/metrics"
)

// CandidateResult holds raw metric values for one candidate.
type CandidateResult struct {
	Name      string
	Metrics   map[string]float64
	RawOutput string
	Err       error
}

// ScoredResult extends CandidateResult with a computed score and rank.
// Rank 1 is best. Rank 0 means scoring was not applied (raw mode).
type ScoredResult struct {
	CandidateResult
	Score float64
	Rank  int
	// MissingMetrics lists scored metrics the candidate did not report
	// (sorted). Non-empty means the candidate is incomplete: it ranks after
	// all complete ones and its Score is a placeholder 0, not a real score.
	MissingMetrics []string
}

// Scorer ranks a slice of CandidateResult values.
//
// Contract for Score:
//   - Must return a slice of the same length as the input; one ScoredResult
//     per input CandidateResult in any order.
//   - Ordering is stable: ties preserve the original input order.
//   - Rank 1 is best; ranks are contiguous starting at 1 (no gaps).
//   - Rank 0 means no ranking was applied (raw mode); Score is also 0.
//   - Must not mutate the input slice or any CandidateResult it contains.
type Scorer interface {
	Score(candidates []CandidateResult) []ScoredResult
}

// Parse returns a Scorer for the given strategy string and weights map.
//
// Supported strategies:
//   - "single:<metric>"       — rank best first by one metric: ascending for
//     lower-is-better metrics (latency, cpu, memory, cost), descending otherwise
//   - "single:<metric>:asc"   — explicit ascending, overriding the metric's direction
//   - "single:<metric>:desc"  — explicit descending, overriding the metric's direction
//   - "weighted"              — min-max normalise each metric (inverted for
//     lower-is-better ones so 1 is always best), weighted sum, rank descending.
//     A candidate missing any weighted metric ranks after all complete ones
//     (input order among them) and is left out of normalisation
//   - "raw"                   — no ranking; all ranks 0, all scores 0
//
// Direction comes from metrics.DirectionOf; undeclared metrics are
// higher-is-better.
func Parse(strategy string, weights map[string]float64) (Scorer, error) {
	if strategy == "raw" {
		return &rawScorer{}, nil
	}
	if metric, ok := strings.CutPrefix(strategy, "single:"); ok {
		explicit := dirAuto
		if m, dir, hasDir := strings.Cut(metric, ":"); hasDir {
			switch dir {
			case "asc":
				explicit = dirAsc
			case "desc":
				explicit = dirDesc
			default:
				return nil, fmt.Errorf("scorer: unknown direction %q (valid: asc, desc)", dir)
			}
			metric = m
		}
		if metric == "" {
			return nil, fmt.Errorf("scorer: single strategy requires a metric name")
		}
		return &singleScorer{metric: metric, dir: explicit}, nil
	}
	if strategy == "weighted" {
		if len(weights) == 0 {
			return nil, fmt.Errorf("scorer: weighted strategy requires at least one weight")
		}
		return &weightedScorer{weights: weights}, nil
	}
	return nil, fmt.Errorf("scorer: unknown strategy %q (valid: single:<metric>, weighted, raw)", strategy)
}

// rawScorer assigns rank 0 and score 0 to all candidates.
type rawScorer struct{}

func (s *rawScorer) Score(candidates []CandidateResult) []ScoredResult {
	out := make([]ScoredResult, len(candidates))
	for i, c := range candidates {
		out[i] = ScoredResult{CandidateResult: c, Score: 0, Rank: 0}
	}
	return out
}

// singleScorer ranks candidates by one metric, best first. dir overrides the
// metric's registered direction when the strategy carries :asc or :desc.
type singleScorer struct {
	metric string
	dir    explicitDir
}

type explicitDir int

const (
	dirAuto explicitDir = iota // follow metrics.DirectionOf
	dirAsc
	dirDesc
)

func (s *singleScorer) Score(candidates []CandidateResult) []ScoredResult {
	out := make([]ScoredResult, len(candidates))
	for i, c := range candidates {
		out[i] = ScoredResult{CandidateResult: c, Score: c.Metrics[s.metric]}
		if _, ok := c.Metrics[s.metric]; !ok {
			out[i].MissingMetrics = []string{s.metric}
		}
	}
	// Stable sort best first. A candidate that did not
	// report the metric (e.g. max_rss_kb unavailable) ranks after all that did.
	lower := metrics.DirectionOf(s.metric) == metrics.LowerIsBetter
	switch s.dir {
	case dirAsc:
		lower = true
	case dirDesc:
		lower = false
	}
	has := func(r ScoredResult) bool { _, ok := r.Metrics[s.metric]; return ok }
	sort.SliceStable(out, func(i, j int) bool {
		hi, hj := has(out[i]), has(out[j])
		if hi != hj {
			return hi
		}
		if lower {
			return out[i].Score < out[j].Score
		}
		return out[i].Score > out[j].Score
	})
	// Assign ranks 1..N.
	for i := range out {
		out[i].Rank = i + 1
	}
	return out
}

// weightedScorer min-max normalises each metric and computes a weighted sum.
// Higher score = better for every metric (lower-is-better ones are inverted);
// rank 1 = highest score.
type weightedScorer struct {
	weights map[string]float64
}

func (s *weightedScorer) Score(candidates []CandidateResult) []ScoredResult {
	if len(candidates) == 0 {
		return nil
	}

	names := make([]string, 0, len(s.weights))
	totalWeight := 0.0
	for name, w := range s.weights {
		names = append(names, name)
		totalWeight += w
	}
	sort.Strings(names)

	// A candidate missing any weighted metric is incomplete: it cannot be
	// compared fairly, so it is excluded from normalisation and ranks after
	// every complete candidate (mirrors single's missing-metric handling).
	out := make([]ScoredResult, len(candidates))
	var complete []int
	for i, c := range candidates {
		out[i] = ScoredResult{CandidateResult: c}
		for _, name := range names {
			if _, ok := c.Metrics[name]; !ok {
				out[i].MissingMetrics = append(out[i].MissingMetrics, name)
			}
		}
		if len(out[i].MissingMetrics) == 0 {
			complete = append(complete, i)
		}
	}

	// Min/max per metric across complete candidates only.
	type minmax struct{ min, max float64 }
	ranges := map[string]minmax{}
	for _, name := range names {
		var r minmax
		for k, i := range complete {
			v := candidates[i].Metrics[name]
			if k == 0 || v < r.min {
				r.min = v
			}
			if k == 0 || v > r.max {
				r.max = v
			}
		}
		ranges[name] = r
	}

	for _, i := range complete {
		var score float64
		for _, name := range names {
			r := ranges[name]
			var norm float64
			if r.max == r.min {
				// All complete candidates tied on this metric: neutral 0.5.
				norm = 0.5
			} else {
				norm = (candidates[i].Metrics[name] - r.min) / (r.max - r.min)
				if metrics.DirectionOf(name) == metrics.LowerIsBetter {
					norm = 1 - norm
				}
			}
			score += (s.weights[name] / totalWeight) * norm
		}
		out[i].Score = score
	}

	// Stable sort: complete before incomplete; complete by score descending;
	// incomplete keep input order, score 0 (like single's missing candidates).
	sort.SliceStable(out, func(i, j int) bool {
		ci, cj := len(out[i].MissingMetrics) == 0, len(out[j].MissingMetrics) == 0
		if ci != cj {
			return ci
		}
		if !ci {
			return false
		}
		return out[i].Score > out[j].Score
	})

	for i := range out {
		out[i].Rank = i + 1
	}
	return out
}

// SingleMetric extracts the metric name from a "single:<metric>[:dir]"
// strategy string. ok is false for every other strategy shape. Callers
// use it to validate the scored metric against collected metrics before
// scoring (a bogus metric must be an error, not a silent all-zero score).
func SingleMetric(strategy string) (string, bool) {
	rest, ok := strings.CutPrefix(strategy, "single:")
	if !ok {
		return "", false
	}
	if m, _, hasDir := strings.Cut(rest, ":"); hasDir {
		return m, true
	}
	return rest, true
}
