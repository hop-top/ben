// Package run defines the Run result type shared across storage, reporter, and scorer.
package run

import "time"

// ScorerConfig holds the scoring strategy and optional per-metric weights.
type ScorerConfig struct {
	Strategy string             `json:"strategy"`
	Weights  map[string]float64 `json:"weights,omitempty"`
}

// CandidateResult holds per-candidate metrics, score, rank, and raw output.
// Score and Rank are nil when no scoring was applied (raw mode).
//
// Metrics holds the per-metric aggregate across trials: the MEAN by default,
// or the median/p95 when the run's aggregate says so (identical to the single
// observation when --repeat is 1). Trials preserves the raw per-trial
// values and MetricStats summarises them; both are additive fields — a
// pre-repetition run JSON without them still decodes.
type CandidateResult struct {
	Name        string                `json:"name"`
	Metrics     map[string]float64    `json:"metrics"`
	Score       *float64              `json:"score"`
	Rank        *int                  `json:"rank"`
	RawOutput   string                `json:"raw_output"`
	Error       string                `json:"error,omitempty"`
	Trials      []map[string]float64  `json:"trials,omitempty"`
	MetricStats map[string]MetricStat `json:"metric_stats,omitempty"`

	// StoppedEarly marks a candidate whose run the adapter stopped before
	// every case ran (eva preflight gate or target-error breaker). Its
	// figures cover only the cases that ran, so no accuracy-style metric
	// is recorded for it: it ranks last and fails any gate on them.
	// StopReason and NotRun (cases not run) accompany it.
	// MissingMetrics lists weighted metrics the candidate did not report;
	// such a candidate ranks after every complete one.
	MissingMetrics []string `json:"missing_metrics,omitempty"`

	StoppedEarly bool   `json:"stopped_early,omitempty"`
	StopReason   string `json:"stop_reason,omitempty"`
	NotRun       int    `json:"not_run,omitempty"`

	// SkippedCategories names categories the adapter skipped that ben did
	// not ask to skip (eva preflight gate). The run is still scored on the
	// categories that ran.
	SkippedCategories []string `json:"skipped_categories,omitempty"`
}

// MetricStat summarises one metric across N trials. Stddev is the sample
// standard deviation (n-1 denominator); 0 when N == 1.
type MetricStat struct {
	Median float64 `json:"median"`
	P95    float64 `json:"p95"`
	Mean   float64 `json:"mean"`
	Stddev float64 `json:"stddev"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
	N      int     `json:"n"`
}

// Metadata captures environment info at run time. Host is opt-in
// (ben run --record-host) and omitted when empty.
type Metadata struct {
	Host       string `json:"host,omitempty"`
	BenVersion string `json:"ben_version"`
	// CandidatesFilter lists the candidates selected via --candidate, in
	// suite order. Omitted for full runs so a partial run is identifiable.
	CandidatesFilter []string `json:"candidates_filter,omitempty"`
}

// Run is a single execution of a suite against all candidates.
// It is the canonical result type stored, reported, and scored.
type Run struct {
	RunID        string       `json:"run_id"`
	Suite        string       `json:"suite"`
	SuiteVersion int          `json:"suite_version"`
	Timestamp    time.Time    `json:"timestamp"`
	Scorer       ScorerConfig `json:"scorer"`
	// Warmup and Repeat are the effective settings, always emitted (0 is a
	// real value). Results stored before Repeat existed decode to 0.
	Warmup     int               `json:"warmup"`              // discarded runs per candidate before measuring
	Repeat     int               `json:"repeat"`              // measured runs per candidate (>= 1)
	Aggregate  string            `json:"aggregate,omitempty"` // value kept in Metrics: mean (default) | median | p95
	Candidates []CandidateResult `json:"candidates"`
	Winner     *string           `json:"winner"` // nil = raw mode / no winner
	Metadata   Metadata          `json:"metadata"`
}
