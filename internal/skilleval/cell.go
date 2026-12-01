// Package skilleval runs a kind: skill-eval suite cell: one (model,
// skill-state) candidate against every eval case, scoring each assertion with
// eva's prose-assertion evaluator, and reports/locks the results.
package skilleval

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/spec"
)

// Assertion verdicts.
const (
	VerdictPass = "pass"
	VerdictFail = "fail"
	VerdictSkip = "skip" // eva could not evaluate it; excluded from accuracy, reported separately
	VerdictNA   = "na"   // judged not applicable; excluded from accuracy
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
		raw, _ := json.Marshal(cell)
		elapsed := time.Since(start)
		pm := map[string]float64{"assertions_skipped": float64(cell.Skipped())}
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
