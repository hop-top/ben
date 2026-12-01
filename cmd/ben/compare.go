package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"hop.top/ben/internal/clierr"
	"hop.top/ben/internal/run"
	"hop.top/ben/internal/storage"
	"hop.top/kit/go/console/output"
)

// metricDiff holds a per-metric comparison between two runs for one candidate.
// A nil RunA/RunB means the metric is absent on that side (not zero); Delta
// is nil unless the metric is present on both sides.
type metricDiff struct {
	Metric string   `table:"Metric" json:"metric" yaml:"metric"`
	RunA   *float64 `table:"Run-A"  json:"run_a"  yaml:"run_a"`
	RunB   *float64 `table:"Run-B"  json:"run_b"  yaml:"run_b"`
	Delta  *float64 `table:"Delta"  json:"delta"  yaml:"delta"`
}

// metricRow is the table rendering of a metricDiff: absent values show "-".
type metricRow struct {
	Metric string `table:"Metric"`
	RunA   string `table:"Run-A"`
	RunB   string `table:"Run-B"`
	Delta  string `table:"Delta"`
}

func fmtCell(v *float64) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprintf("%.4g", *v)
}

func toMetricRows(ms []metricDiff) []metricRow {
	rows := make([]metricRow, 0, len(ms))
	for _, m := range ms {
		rows = append(rows, metricRow{m.Metric, fmtCell(m.RunA), fmtCell(m.RunB), fmtCell(m.Delta)})
	}
	return rows
}

// candidateDiff compares one candidate across two runs.
type candidateDiff struct {
	Candidate string       `json:"candidate" yaml:"candidate"`
	WinnerA   bool         `json:"winner_a"  yaml:"winner_a"`
	WinnerB   bool         `json:"winner_b"  yaml:"winner_b"`
	Metrics   []metricDiff `json:"metrics"   yaml:"metrics"`
}

// compareDiff is the structured result of a compare operation. Gate is
// present only when --fail-on-regression requested a gate evaluation.
type compareDiff struct {
	RunIDA     string          `json:"run_id_a" yaml:"run_id_a"`
	RunIDB     string          `json:"run_id_b" yaml:"run_id_b"`
	WinnerA    string          `json:"winner_a" yaml:"winner_a"`
	WinnerB    string          `json:"winner_b" yaml:"winner_b"`
	Candidates []candidateDiff `json:"candidates" yaml:"candidates"`
	Gate       *run.GateResult `json:"gate,omitempty" yaml:"gate,omitempty"`
	// FiltersDiffer is true when the runs' metadata.candidates_filter
	// differ; omitted otherwise.
	FiltersDiffer bool `json:"filters_differ,omitempty" yaml:"filters_differ,omitempty"`
	// Dropped lists candidates excluded from the comparison because they
	// exist in only one run; omitted when none were dropped.
	Dropped *droppedCandidates `json:"dropped_candidates,omitempty" yaml:"dropped_candidates,omitempty"`
}

// droppedCandidates names candidates present in only one of the two runs.
type droppedCandidates struct {
	OnlyInA []string `json:"only_in_a" yaml:"only_in_a"`
	OnlyInB []string `json:"only_in_b" yaml:"only_in_b"`
}

func compareCmd(v *viper.Viper) *cobra.Command {
	var (
		failOnRegression bool
		thresholdKV      map[string]string
		directionKV      map[string]string
		strictCandidates bool
		baseline         string
	)
	cmd := &cobra.Command{
		Use:   "compare <run-a> <run-b> | compare --baseline <run-a> <run-b>",
		Short: "Compare two runs side-by-side",
		Long: `Compare two benchmark runs and surface per-candidate score
deltas. Useful for spotting regressions between iterations.

--baseline <run-a> names run-a explicitly: "compare --baseline X Y" is
"compare X Y". Give exactly one positional (run-b) with it; two
positionals alongside --baseline is a usage error.

A metric present in one run only has a null run_a/run_b for the absent side
and a null delta (table: "-"), never 0.

Regression gate: with --fail-on-regression, run-a is treated as the
baseline and run-b as the candidate. Each --threshold metric is checked
per candidate; movement in the WORSE direction beyond the threshold is a
regression and the command exits 4 (BEN_REGRESSION). Directions default
to lower-is-better for latency_ms and cost_usd, higher-is-better for
everything else; override per metric with --direction. A metric or
metric missing on either side also fails the gate — a gate that
cannot see a metric must not pass it.

Partial runs: only candidates present in BOTH runs are compared and
gated. Candidates on one side only (e.g. a full run vs. one filtered with
ben run --candidate) are dropped with a stderr warning (suppressed by
--quiet) and reported as dropped_candidates / filters_differ under
--format json|yaml. No shared candidate is an error (BEN_NO_COMMON_CANDIDATES,
exit 2). --strict-candidates compares run-a's candidates as-is, so one
absent from run-b fails the gate.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("baseline") {
				if len(args) != 1 {
					return output.UsageError(fmt.Sprintf("--baseline takes the place of <run-a>: give exactly one positional <run-b>, got %d", len(args)))
				}
				if strings.TrimSpace(baseline) == "" {
					return output.UsageError("--baseline requires a run id")
				}
				return nil
			}
			if len(args) != 2 {
				return output.UsageError(fmt.Sprintf("accepts 2 arg(s) <run-a> <run-b> (or --baseline <run-a> <run-b>), received %d", len(args)))
			}
			return nil
		},
		Annotations: map[string]string{
			"kit/side-effect":    "read",
			"kit/idempotent":     "yes",
			"kit/top-level-verb": "true",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			var gs *run.GateSpec
			if failOnRegression {
				spec, err := parseGateSpec(thresholdKV, directionKV)
				if err != nil {
					return err
				}
				gs = spec
			} else if len(thresholdKV) > 0 || len(directionKV) > 0 {
				return output.UsageError("--threshold/--direction require --fail-on-regression")
			}
			idA, idB := "", ""
			if cmd.Flags().Changed("baseline") {
				idA, idB = baseline, args[0]
			} else {
				idA, idB = args[0], args[1]
			}
			return compareRuns(cmd.Context(), v, idA, idB, gs, strictCandidates)
		},
	}
	f := cmd.Flags()
	f.BoolVar(&failOnRegression, "fail-on-regression", false, "Exit 4 when run-b regresses vs run-a on any --threshold metric")
	f.StringToStringVar(&thresholdKV, "threshold", nil, "Per-metric allowed slack: metric=delta (repeatable, comma-separated)")
	f.StringToStringVar(&directionKV, "direction", nil, "Per-metric improvement direction: metric=min|max (default: min for latency_ms/cost_usd, max otherwise)")
	f.BoolVar(&strictCandidates, "strict-candidates", false, "Compare run-a's candidates as-is: one absent from run-b fails the gate (default: compare the intersection only)")
	f.StringVar(&baseline, "baseline", "", "Run id to use as run-a (baseline); then give only <run-b> as positional")
	return cmd
}

// parseGateSpec converts the flag maps into a run.GateSpec.
// --fail-on-regression without at least one --threshold entry is a usage
// error: an empty gate would pass vacuously and hide regressions.
func parseGateSpec(thresholds, directions map[string]string) (*run.GateSpec, error) {
	if len(thresholds) == 0 {
		return nil, output.UsageError("--fail-on-regression requires at least one --threshold metric=delta")
	}
	spec := &run.GateSpec{
		Thresholds: map[string]float64{},
		Directions: map[string]run.Direction{},
	}
	for m, raw := range thresholds {
		var f float64
		if _, err := fmt.Sscanf(raw, "%g", &f); err != nil || f < 0 {
			return nil, output.UsageError(fmt.Sprintf("--threshold %s=%s: delta must be a non-negative number", m, raw))
		}
		spec.Thresholds[m] = f
	}
	dirs, err := parseDirections(directions)
	if err != nil {
		return nil, err
	}
	spec.Directions = dirs
	return spec, nil
}

// parseDirections converts --direction metric=min|max pairs.
func parseDirections(directions map[string]string) (map[string]run.Direction, error) {
	out := map[string]run.Direction{}
	for m, raw := range directions {
		switch raw {
		case "min":
			out[m] = run.DirectionMin
		case "max":
			out[m] = run.DirectionMax
		default:
			return nil, output.UsageError(fmt.Sprintf("--direction %s=%s: direction must be min or max", m, raw))
		}
	}
	return out, nil
}

func compareRuns(ctx context.Context, v *viper.Viper, idA, idB string, gs *run.GateSpec, strict bool) error {
	dataDir, err := resolveDataDir()
	if err != nil {
		return fmt.Errorf("resolve data dir: %w", err)
	}
	store, err := storage.Open(dataDir)
	if err != nil {
		return fmt.Errorf("open storage: %w", err)
	}
	defer func() { _ = store.Close() }()

	runA, err := store.Get(ctx, idA)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return clierr.NoRun(idA)
		}
		return fmt.Errorf("load run %s: %w", idA, err)
	}
	runB, err := store.Get(ctx, idB)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return clierr.NoRun(idB)
		}
		return fmt.Errorf("load run %s: %w", idB, err)
	}

	var (
		dropped  *droppedCandidates
		differ   bool
		gateA    = runA
		gateB    = runB
		warnText string
	)
	if !strict {
		var common []string
		dropped, common = splitCandidates(runA, runB)
		differ = !sameNameSet(runA.Metadata.CandidatesFilter, runB.Metadata.CandidatesFilter)
		if len(common) == 0 {
			return clierr.NoCommonCandidates(idA, idB, dropped.OnlyInA, dropped.OnlyInB)
		}
		gateA, gateB = restrictRun(runA, common), restrictRun(runB, common)
		warnText = partialWarning(dropped, differ, runA, runB)
		if dropped.empty() {
			dropped = nil
		}
	}

	diff := buildDiff(gateA, gateB)
	diff.FiltersDiffer = differ
	diff.Dropped = dropped
	if gs != nil {
		gr := run.Gate(gateA, gateB, *gs)
		diff.Gate = &gr
	}
	if warnText != "" && !v.GetBool("quiet") {
		_, _ = fmt.Fprintln(os.Stderr, warnText)
	}
	format := v.GetString("format")

	var renderErr error
	if format == "table" {
		renderErr = renderCompareTable(os.Stdout, diff)
	} else {
		renderErr = output.Render(os.Stdout, format, diff)
	}
	if renderErr != nil {
		return renderErr
	}
	if diff.Gate != nil && !diff.Gate.Pass {
		for _, c := range diff.Gate.Checks {
			if c.Regression {
				detail := c.Reason
				if detail == "" {
					detail = fmt.Sprintf("%s/%s delta %+.4g", c.Candidate, c.Metric, c.Delta)
				}
				return clierr.Regression(fmt.Sprintf("%s (candidate %q)", detail, c.Candidate))
			}
		}
	}
	return nil
}

func buildDiff(a, b *run.Run) compareDiff {
	// Index b candidates by name for O(1) lookup.
	bByName := map[string]run.CandidateResult{}
	for _, c := range b.Candidates {
		bByName[c.Name] = c
	}

	var diffs []candidateDiff
	for _, ca := range a.Candidates {
		cb, ok := bByName[ca.Name]
		if !ok {
			cb = run.CandidateResult{Name: ca.Name, Metrics: map[string]float64{}}
		}
		// Collect union of metric keys.
		keys := map[string]struct{}{}
		for k := range ca.Metrics {
			keys[k] = struct{}{}
		}
		for k := range cb.Metrics {
			keys[k] = struct{}{}
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)

		mds := make([]metricDiff, 0, len(sorted))
		for _, k := range sorted {
			md := metricDiff{Metric: k}
			va, okA := ca.Metrics[k]
			vb, okB := cb.Metrics[k]
			if okA {
				md.RunA = &va
			}
			if okB {
				md.RunB = &vb
			}
			if okA && okB {
				d := vb - va
				md.Delta = &d
			}
			mds = append(mds, md)
		}
		diffs = append(diffs, candidateDiff{
			Candidate: ca.Name,
			WinnerA:   a.Winner != nil && *a.Winner == ca.Name,
			WinnerB:   b.Winner != nil && *b.Winner == ca.Name,
			Metrics:   mds,
		})
	}

	winnerA := ""
	if a.Winner != nil {
		winnerA = *a.Winner
	}
	winnerB := ""
	if b.Winner != nil {
		winnerB = *b.Winner
	}
	return compareDiff{
		RunIDA:     a.RunID,
		RunIDB:     b.RunID,
		WinnerA:    winnerA,
		WinnerB:    winnerB,
		Candidates: diffs,
	}
}

func renderCompareTable(w *os.File, diff compareDiff) error {
	_, _ = fmt.Fprintf(w, "Run A: %s  winner=%s\n", diff.RunIDA, diff.WinnerA)
	_, _ = fmt.Fprintf(w, "Run B: %s  winner=%s\n\n", diff.RunIDB, diff.WinnerB)
	for _, cd := range diff.Candidates {
		_, _ = fmt.Fprintf(w, "Candidate: %s", cd.Candidate)
		if cd.WinnerA {
			_, _ = fmt.Fprintf(w, " [winner in A]")
		}
		if cd.WinnerB {
			_, _ = fmt.Fprintf(w, " [winner in B]")
		}
		_, _ = fmt.Fprintln(w)
		if len(cd.Metrics) > 0 {
			if err := output.Render(w, output.Table, toMetricRows(cd.Metrics)); err != nil {
				return err
			}
		}
		_, _ = fmt.Fprintln(w)
	}
	if diff.Gate != nil {
		verdict := "PASS"
		if !diff.Gate.Pass {
			verdict = "FAIL"
		}
		_, _ = fmt.Fprintf(w, "Gate: %s\n", verdict)
		for _, c := range diff.Gate.Checks {
			mark := "ok"
			if c.Regression {
				mark = "REGRESSION"
			}
			_, _ = fmt.Fprintf(w, "  [%s] %s/%s dir=%s threshold=%.4g baseline=%.4g value=%.4g delta=%+.4g %s\n",
				mark, c.Candidate, c.Metric, c.Direction, c.Threshold, c.Baseline, c.Value, c.Delta, c.Reason)
		}
	}
	return nil
}

func (d *droppedCandidates) empty() bool {
	return len(d.OnlyInA) == 0 && len(d.OnlyInB) == 0
}

// splitCandidates returns candidates present on one side only, plus the
// shared names in run-a order.
func splitCandidates(a, b *run.Run) (*droppedCandidates, []string) {
	inA := map[string]bool{}
	inB := map[string]bool{}
	for _, c := range a.Candidates {
		inA[c.Name] = true
	}
	for _, c := range b.Candidates {
		inB[c.Name] = true
	}
	d := &droppedCandidates{OnlyInA: []string{}, OnlyInB: []string{}}
	var common []string
	for _, c := range a.Candidates {
		if inB[c.Name] {
			common = append(common, c.Name)
		} else {
			d.OnlyInA = append(d.OnlyInA, c.Name)
		}
	}
	for _, c := range b.Candidates {
		if !inA[c.Name] {
			d.OnlyInB = append(d.OnlyInB, c.Name)
		}
	}
	return d, common
}

// restrictRun returns a shallow copy of r holding only the named candidates.
func restrictRun(r *run.Run, names []string) *run.Run {
	keep := map[string]bool{}
	for _, n := range names {
		keep[n] = true
	}
	cp := *r
	cp.Candidates = nil
	for _, c := range r.Candidates {
		if keep[c.Name] {
			cp.Candidates = append(cp.Candidates, c)
		}
	}
	return &cp
}

func sameNameSet(x, y []string) bool {
	if len(x) != len(y) {
		return false
	}
	xs := append([]string(nil), x...)
	ys := append([]string(nil), y...)
	sort.Strings(xs)
	sort.Strings(ys)
	for i := range xs {
		if xs[i] != ys[i] {
			return false
		}
	}
	return true
}

// partialWarning renders the human stderr warning; empty when the runs
// cover identical candidate sets and filters.
func partialWarning(d *droppedCandidates, differ bool, a, b *run.Run) string {
	if !differ && d.empty() {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("warning: comparing partial runs; only shared candidates compared")
	if differ {
		fmt.Fprintf(&sb, "\n  candidate filters differ: %s=%s %s=%s",
			a.RunID, filterLabel(a), b.RunID, filterLabel(b))
	}
	if len(d.OnlyInA) > 0 {
		fmt.Fprintf(&sb, "\n  only in %s (dropped): %s", a.RunID, strings.Join(d.OnlyInA, ", "))
	}
	if len(d.OnlyInB) > 0 {
		fmt.Fprintf(&sb, "\n  only in %s (dropped): %s", b.RunID, strings.Join(d.OnlyInB, ", "))
	}
	return sb.String()
}

func filterLabel(r *run.Run) string {
	if len(r.Metadata.CandidatesFilter) == 0 {
		return "[all]"
	}
	return "[" + strings.Join(r.Metadata.CandidatesFilter, ",") + "]"
}
