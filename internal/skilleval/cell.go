// Package skilleval runs a kind: skill-eval suite cell: one (model,
// skill-state) candidate against every eval case, scoring each assertion with
// eva's prose-assertion evaluator, and reports/locks the results.
package skilleval

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/run"
	"hop.top/ben/internal/spec"
)

// Assertion verdicts.
const (
	VerdictPass = "pass"
	VerdictFail = "fail"
	VerdictSkip = "skip" // eva could not evaluate it; excluded from accuracy, reported separately
	VerdictNA   = "na"   // judged not applicable; excluded from accuracy
	// VerdictFlaky is an aggregate over repeats only: passed in some scored
	// repeats and failed in others.
	VerdictFlaky = "flaky"
)

// AssertionResult is the verdict on one assertion.
type AssertionResult struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason,omitempty"`
}

// CaseResult is one eval case run in one cell: the model's response and a
// verdict per assertion. Error is set when the model call itself failed (all
// assertions then fail).
type CaseResult struct {
	EvalID     string            `json:"eval_id"`
	Response   string            `json:"response"`
	Error      string            `json:"error,omitempty"`
	Assertions []AssertionResult `json:"assertions"`
}

// Cell is the full result of one candidate: a (model, skill-state) pair. It
// is serialised as the candidate's raw output in the run record.
type Cell struct {
	Candidate string       `json:"candidate"`
	Model     string       `json:"model,omitempty"`
	State     string       `json:"skill_state"`
	Cases     []CaseResult `json:"cases"`
	// Runs holds every measured repeat (warmups excluded) when there is more
	// than one; Cases then mirrors the last of them. Omitted for a single
	// measured run, so single-run output is unchanged.
	Runs []Cell `json:"runs,omitempty"`
}

// Totals counts passed and scored (passed + failed) assertions. Skipped and
// not-applicable assertions are not scored.
func (c *Cell) Totals() (passed, total int) {
	for _, cs := range c.Cases {
		p, t := cs.Totals()
		passed += p
		total += t
	}
	return
}

// Totals counts passed and scored assertions of one case.
func (cs CaseResult) Totals() (passed, total int) {
	for _, a := range cs.Assertions {
		switch a.Verdict {
		case VerdictPass:
			passed++
			total++
		case VerdictFail:
			total++
		}
	}
	return
}

// Skipped counts assertions eva could not evaluate.
func (c *Cell) Skipped() int {
	n := 0
	for _, cs := range c.Cases {
		n += cs.Skipped()
	}
	return n
}

// Skipped counts skipped assertions of one case.
func (cs CaseResult) Skipped() int {
	n := 0
	for _, a := range cs.Assertions {
		if a.Verdict == VerdictSkip {
			n++
		}
	}
	return n
}

// Accuracy is passed/(passed+failed). ok is false when nothing was scored
// (every assertion skipped or not applicable): accuracy is then undefined,
// never 0 or 1.
func (c *Cell) Accuracy() (acc float64, ok bool) {
	p, t := c.Totals()
	if t == 0 {
		return 0, false
	}
	return float64(p) / float64(t), true
}

// measured returns the cell's measured runs: Runs when repeated, else the
// cell itself.
func (c *Cell) measured() []*Cell {
	if len(c.Runs) == 0 {
		return []*Cell{c}
	}
	out := make([]*Cell, len(c.Runs))
	for i := range c.Runs {
		out[i] = &c.Runs[i]
	}
	return out
}

// Repeats is the number of measured runs behind the cell (1 when not
// repeated).
func (c *Cell) Repeats() int { return len(c.measured()) }

// AggregateAccuracy is the cell accuracy across measured runs: each run's
// accuracy as Accuracy defines it, aggregated with kind ("mean" default,
// "median", "p95") exactly as ben aggregates the accuracy metric. Runs with
// undefined accuracy are excluded; ok is false when none is defined.
func (c *Cell) AggregateAccuracy(kind string) (acc float64, ok bool) {
	var trials []map[string]float64
	for _, m := range c.measured() {
		if a, ok := m.Accuracy(); ok {
			trials = append(trials, map[string]float64{"accuracy": a})
		}
	}
	if len(trials) == 0 {
		return 0, false
	}
	return run.ComputeStats(trials)["accuracy"].Pick(kind), true
}

// SumTotals sums Totals and Skipped over the measured runs.
func (c *Cell) SumTotals() (passed, total, skipped int) {
	for _, m := range c.measured() {
		p, t := m.Totals()
		passed += p
		total += t
		skipped += m.Skipped()
	}
	return
}

// Tally counts one assertion's verdicts across the measured runs.
type Tally struct {
	Pass, Fail, Skip, NA int
	Runs                 int // measured runs that scored the case at all
}

// Verdict names the tally's verdict: pass in every scored run, fail in every
// scored run, flaky when mixed, skip when only skipped, na when only
// not-applicable, and missing when no run has it.
func (t Tally) Verdict() string {
	switch {
	case t.Pass > 0 && t.Fail > 0:
		return VerdictFlaky
	case t.Pass > 0:
		return VerdictPass
	case t.Fail > 0:
		return VerdictFail
	case t.Skip > 0:
		return VerdictSkip
	case t.NA > 0:
		return VerdictNA
	}
	return VerdictMissing
}

// Tally counts assertion assertID of eval evalID over the measured runs.
func (c *Cell) Tally(evalID, assertID string) Tally {
	var t Tally
	for _, m := range c.measured() {
		for _, cs := range m.Cases {
			if cs.EvalID != evalID {
				continue
			}
			for _, a := range cs.Assertions {
				if a.ID != assertID {
					continue
				}
				t.Runs++
				switch a.Verdict {
				case VerdictPass:
					t.Pass++
				case VerdictFail:
					t.Fail++
				case VerdictSkip:
					t.Skip++
				case VerdictNA:
					t.NA++
				}
			}
		}
	}
	return t
}

// Flaky counts assertions whose verdict is flaky across the measured runs.
func (c *Cell) Flaky() int {
	n := 0
	for _, cs := range c.Cases {
		for _, a := range cs.Assertions {
			if c.Tally(cs.EvalID, a.ID).Verdict() == VerdictFlaky {
				n++
			}
		}
	}
	return n
}

// DecodeCell parses a candidate's raw output back into a Cell.
func DecodeCell(raw string) (*Cell, error) {
	var c Cell
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return nil, fmt.Errorf("skill-eval cell: %w", err)
	}
	return &c, nil
}

// ProseEvaluator checks assertions against a response. *adapter.EvaAdapter
// implements it.
type ProseEvaluator interface {
	EvaluateProse(ctx context.Context, prompt, response string, assertions []adapter.ProseAssertion) ([]adapter.ProseVerdict, error)
}

// Runner is the adapter for candidates of a skill-eval suite. Model produces
// each response (skill-prompt around the inner model adapter); Eval scores it.
type Runner struct {
	Spec  *spec.Spec
	Model adapter.Adapter
	Eval  ProseEvaluator

	// Warmup and Repeat mirror the suite's settings: the first Warmup calls
	// per candidate are discarded, the next Repeat are measured. The
	// Runner keeps the measured cells so the last call's output carries all
	// of them in Cell.Runs. Zero values mean a single measured run.
	Warmup, Repeat int

	mu    sync.Mutex
	state map[string]*repeatState
}

// repeatState tracks one candidate's calls across warmup and measured runs.
type repeatState struct {
	calls int
	runs  []Cell
}

// Run executes every eval case for candidate c (one cell) and returns a
// Result whose Output is the JSON-encoded Cell and whose "accuracy" plugin
// metric is the cell's pass rate. A failed model call fails that case's
// assertions without aborting the cell; an eva failure aborts it (infra).
func (r *Runner) Run(ctx context.Context, c spec.Candidate, input map[string]string) (*adapter.Result, error) {
	start := time.Now()
	cell := Cell{Candidate: c.Name, Model: c.Model, State: c.SkillState}
	var inTok, outTok int
	var model string

	finish := func(err error) (*adapter.Result, error) {
		final := r.record(c.Name, &cell, err == nil)
		raw, _ := json.Marshal(cell)
		elapsed := time.Since(start)
		pm := map[string]float64{"assertions_skipped": float64(cell.Skipped())}
		if final && len(cell.Runs) > 1 {
			pm["assertions_flaky"] = float64(cell.Flaky())
		}
		meta := map[string]any{
			"plugin_metrics": pm,
			"input_tokens":   inTok,
			"output_tokens":  outTok,
		}
		// Undefined accuracy (nothing scored) is omitted, so the scorer
		// sees a missing metric rather than a fake 0 or 1.
		if acc, ok := cell.Accuracy(); ok {
			pm["accuracy"] = acc
			meta["accuracy"] = acc
			meta["plugin_metric_accuracy"] = acc
		}
		if model != "" {
			meta["model"] = model
		}
		return &adapter.Result{
			Output:     string(raw),
			DurationMs: elapsed.Milliseconds(),
			Duration:   elapsed,
			Metadata:   meta,
		}, err
	}

	for _, e := range r.Spec.Evals {
		in := make(map[string]string, len(input)+2)
		for k, v := range input {
			in[k] = v
		}
		in["prompt"] = e.FullPrompt()
		in["eval_id"] = e.ID

		cs := CaseResult{EvalID: e.ID}
		res, mErr := r.Model.Run(ctx, c, in)
		if ctx.Err() != nil {
			return finish(ctx.Err())
		}
		if res != nil {
			cs.Response = res.Output
			inTok += metaInt(res.Metadata, "input_tokens")
			outTok += metaInt(res.Metadata, "output_tokens")
			if m, ok := res.Metadata["model"].(string); ok && m != "" {
				model = m
			}
		}
		if mErr != nil {
			cs.Error = mErr.Error()
			for _, a := range e.Assertions {
				cs.Assertions = append(cs.Assertions, AssertionResult{
					ID: a.ID, Text: a.Text, Verdict: VerdictFail,
					Reason: "model call failed: " + mErr.Error(),
				})
			}
			cell.Cases = append(cell.Cases, cs)
			continue
		}

		as := make([]adapter.ProseAssertion, len(e.Assertions))
		for i, a := range e.Assertions {
			as[i] = adapter.ProseAssertion{ID: a.ID, Text: a.Text}
		}
		vs, err := r.Eval.EvaluateProse(ctx, e.Prompt, cs.Response, as)
		if err != nil {
			cell.Cases = append(cell.Cases, cs)
			return finish(fmt.Errorf("eval %s: %w", e.ID, err))
		}
		for _, v := range vs {
			cs.Assertions = append(cs.Assertions, AssertionResult{
				ID: v.ID, Text: v.Text, Verdict: verdictOf(v), Reason: strings.TrimSpace(v.Reason),
			})
		}
		cell.Cases = append(cell.Cases, cs)
	}
	return finish(nil)
}

// record does the repeat bookkeeping for one finished call. Warmup calls are
// dropped; measured ones accumulate and, once more than one exists, are
// attached to cell.Runs. A call that failed on infra is not accumulated (its
// cell is partial). It reports whether this was the last measured call.
func (r *Runner) record(name string, cell *Cell, ok bool) (final bool) {
	if r.Repeat <= 1 {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == nil {
		r.state = map[string]*repeatState{}
	}
	st := r.state[name]
	if st == nil {
		st = &repeatState{}
		r.state[name] = st
	}
	idx := st.calls
	st.calls++
	if idx < r.Warmup {
		return false
	}
	if ok {
		st.runs = append(st.runs, Cell{Candidate: cell.Candidate, Model: cell.Model, State: cell.State, Cases: cell.Cases})
	}
	if len(st.runs) > 1 {
		cell.Runs = append([]Cell(nil), st.runs...)
	}
	if idx == r.Warmup+r.Repeat-1 {
		delete(r.state, name)
		return ok
	}
	return false
}

func verdictOf(v adapter.ProseVerdict) string {
	switch {
	case v.Skipped:
		return VerdictSkip
	case !v.Applicable:
		return VerdictNA
	case v.Passed:
		return VerdictPass
	}
	return VerdictFail
}

func metaInt(m map[string]any, key string) int {
	switch n := m[key].(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}
