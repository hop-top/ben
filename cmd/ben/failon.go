package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/viper"
	"hop.top/ben/internal/clierr"
	"hop.top/ben/internal/run"
	"hop.top/ben/internal/storage"
	"hop.top/kit/go/console/output"
)

// failOnPlan is the parsed --fail-on/--baseline/--direction flag set of
// `ben run`. A nil plan means no gate.
type failOnPlan struct {
	exprs      []string
	rules      []run.FailOn
	baselineID string
	// rel is the baseline-relative part, nil when there is none.
	rel *run.GateSpec
}

// newFailOnPlan validates flag syntax. Returns nil, nil when no gate flag
// was given. Every problem is a usage error raised before any run starts.
func newFailOnPlan(exprs []string, baselineID string, directionKV map[string]string) (*failOnPlan, error) {
	if len(exprs) == 0 {
		if baselineID != "" {
			return nil, output.UsageError("--baseline requires at least one baseline-relative --fail-on metric:slack")
		}
		if len(directionKV) > 0 {
			return nil, output.UsageError("--direction requires a baseline-relative --fail-on metric:slack")
		}
		return nil, nil
	}
	rules, err := run.ParseFailOnAll(exprs)
	if err != nil {
		return nil, output.UsageError(err.Error())
	}
	dirs, err := parseDirections(directionKV)
	if err != nil {
		return nil, err
	}
	rel, err := run.BaselineSpec(rules, dirs)
	if err != nil {
		return nil, output.UsageError(err.Error())
	}
	if rel != nil && baselineID == "" {
		return nil, output.UsageError("baseline-relative --fail-on (metric:slack) requires --baseline <run-id>")
	}
	if rel == nil {
		if baselineID != "" {
			return nil, output.UsageError("--baseline requires at least one baseline-relative --fail-on metric:slack")
		}
		if len(directionKV) > 0 {
			return nil, output.UsageError("--direction requires a baseline-relative --fail-on metric:slack")
		}
	}
	return &failOnPlan{exprs: exprs, rules: rules, baselineID: baselineID, rel: rel}, nil
}

// checkMetrics rejects expressions naming a metric the run will not collect.
func (p *failOnPlan) checkMetrics(collected []string) error {
	if p == nil {
		return nil
	}
	have := map[string]bool{}
	for _, m := range collected {
		have[m] = true
	}
	for _, m := range run.FailOnMetrics(p.rules) {
		if !have[m] {
			return output.UsageError(fmt.Sprintf("--fail-on: metric %q is not collected by this run (collected: %s)",
				m, strings.Join(sortedCopy(collected), ", ")))
		}
	}
	return nil
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// loadBaseline fetches the baseline run; nil when the plan has none.
func (p *failOnPlan) loadBaseline(ctx context.Context) (*run.Run, error) {
	if p == nil || p.baselineID == "" {
		return nil, nil
	}
	dataDir, err := resolveDataDir()
	if err != nil {
		return nil, fmt.Errorf("resolve data dir: %w", err)
	}
	store, err := storage.Open(dataDir)
	if err != nil {
		return nil, fmt.Errorf("open storage: %w", err)
	}
	defer func() { _ = store.Close() }()
	b, err := store.Get(ctx, p.baselineID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, clierr.NoRun(p.baselineID)
		}
		return nil, fmt.Errorf("load baseline %s: %w", p.baselineID, err)
	}
	return b, nil
}

// evaluate gates the fresh run r. Absolute rules apply to every
// candidate; relative rules to the candidates shared with the baseline
// (compare's default). A baseline sharing no candidate is an error.
func (p *failOnPlan) evaluate(r, baseline *run.Run) (run.GateResult, error) {
	res := run.GateAbsolute(r, p.rules)
	if p.rel != nil {
		_, common := splitCandidates(baseline, r)
		if len(common) == 0 {
			d, _ := splitCandidates(baseline, r)
			return res, clierr.NoCommonCandidates(baseline.RunID, r.RunID, d.OnlyInA, d.OnlyInB)
		}
		rel := run.Gate(restrictRun(baseline, common), restrictRun(r, common), *p.rel)
		res = run.MergeGates(res, rel)
	}
	return res, nil
}

// enforce prints the verdict to stderr (unless quiet) and returns
// BEN_REGRESSION naming the first offender when the gate failed.
func (p *failOnPlan) enforce(v *viper.Viper, res run.GateResult) error {
	if !v.GetBool("quiet") {
		verdict := "PASS"
		if !res.Pass {
			verdict = "FAIL"
		}
		_, _ = fmt.Fprintf(os.Stderr, "fail-on gate: %s (%d checks)\n", verdict, len(res.Checks))
		for _, c := range res.Checks {
			if c.Regression {
				_, _ = fmt.Fprintf(os.Stderr, "  [REGRESSION] %s/%s %s\n", c.Candidate, c.Metric, c.Reason)
			}
		}
	}
	if res.Pass {
		return nil
	}
	for _, c := range res.Checks {
		if c.Regression {
			detail := c.Reason
			if detail == "" {
				detail = fmt.Sprintf("%s/%s delta %+.4g", c.Candidate, c.Metric, c.Delta)
			}
			return clierr.Regression(fmt.Sprintf("%s (candidate %q)", detail, c.Candidate))
		}
	}
	return nil
}
