package unit_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/skilleval"
	"hop.top/ben/internal/spec"
)

// echoModel answers every prompt with a canned response keyed by eval id.
type echoModel struct {
	byEval map[string]string
	fail   map[string]error
	seen   []map[string]string
}

func (m *echoModel) Run(_ context.Context, c spec.Candidate, in map[string]string) (*adapter.Result, error) {
	cp := map[string]string{}
	for k, v := range in {
		cp[k] = v
	}
	m.seen = append(m.seen, cp)
	if err := m.fail[in["eval_id"]]; err != nil {
		return &adapter.Result{}, err
	}
	return &adapter.Result{Output: m.byEval[in["eval_id"]],
		Metadata: map[string]any{"model": c.Model, "input_tokens": 10, "output_tokens": 5}}, nil
}

// containsEval passes an assertion iff the response contains the text between
// the first pair of single quotes in the assertion (or the whole text).
type containsEval struct{ err error }

func (e containsEval) EvaluateProse(_ context.Context, _ string, resp string, as []adapter.ProseAssertion) ([]adapter.ProseVerdict, error) {
	if e.err != nil {
		return nil, e.err
	}
	var out []adapter.ProseVerdict
	for _, a := range as {
		needle := a.Text
		if i := strings.Index(a.Text, "'"); i >= 0 {
			if j := strings.Index(a.Text[i+1:], "'"); j >= 0 {
				needle = a.Text[i+1 : i+1+j]
			}
		}
		switch {
		case strings.Contains(a.Text, "NA:"):
			out = append(out, adapter.ProseVerdict{ID: a.ID, Text: a.Text, Applicable: false, Passed: true})
		case strings.Contains(a.Text, "SKIP:"):
			out = append(out, adapter.ProseVerdict{ID: a.ID, Text: a.Text, Skipped: true, Applicable: true, Reason: "no judge"})
		default:
			ok := strings.Contains(resp, needle)
			v := adapter.ProseVerdict{ID: a.ID, Text: a.Text, Passed: ok, Applicable: true}
			if !ok {
				v.Reason = "missing " + needle
			}
			out = append(out, v)
		}
	}
	return out, nil
}

func cellSpec() *spec.Spec {
	return &spec.Spec{Evals: []spec.EvalCase{
		{ID: "1", Prompt: "p1", Assertions: []spec.Assertion{{ID: "1.1", Text: "has 'aa'"}, {ID: "1.2", Text: "has 'bb'"}}},
		{ID: "2", Prompt: "p2", Assertions: []spec.Assertion{{ID: "2.1", Text: "has 'cc'"}, {ID: "2.2", Text: "NA: x"}, {ID: "2.3", Text: "SKIP: y"}}},
	}}
}

func TestSkillEvalRunner_ScoresCellAsAccuracy(t *testing.T) {
	m := &echoModel{byEval: map[string]string{"1": "aa only", "2": "cc"}}
	r := &skilleval.Runner{Spec: cellSpec(), Model: m, Eval: containsEval{}}
	c := spec.Candidate{Name: "haiku/skill", Model: "claude-haiku", SkillState: spec.StateSkill}
	res, err := r.Run(context.Background(), c, map[string]string{"k": "v"})
	require.NoError(t, err)

	cell, err := skilleval.DecodeCell(res.Output)
	require.NoError(t, err)
	assert.Equal(t, "haiku/skill", cell.Candidate)
	assert.Equal(t, "skill", cell.State)
	require.Len(t, cell.Cases, 2)
	assert.Equal(t, "aa only", cell.Cases[0].Response)
	verdicts := func(i int) (out []string) {
		for _, a := range cell.Cases[i].Assertions {
			out = append(out, a.Verdict)
		}
		return
	}
	assert.Equal(t, []string{"pass", "fail"}, verdicts(0))
	assert.Equal(t, []string{"pass", "na", "skip"}, verdicts(1))
	assert.Equal(t, "missing bb", cell.Cases[0].Assertions[1].Reason)

	// accuracy: 2 passed of 3 scored (na and skip excluded).
	p, tot := cell.Totals()
	assert.Equal(t, 2, p)
	assert.Equal(t, 3, tot)
	assert.Equal(t, 1, cell.Skipped())
	pm := res.Metadata["plugin_metrics"].(map[string]float64)
	assert.InDelta(t, 2.0/3.0, pm["accuracy"], 1e-9)
	assert.Equal(t, 1.0, pm["assertions_skipped"])
	assert.Equal(t, 20, res.Metadata["input_tokens"], "tokens summed across cases")
	assert.Equal(t, "claude-haiku", res.Metadata["model"])

	// each case saw its own prompt and the caller's input.
	require.Len(t, m.seen, 2)
	assert.Equal(t, "p1", m.seen[0]["prompt"])
	assert.Equal(t, "p2", m.seen[1]["prompt"])
	assert.Equal(t, "v", m.seen[1]["k"])
}

func TestSkillEvalRunner_ModelFailureFailsCaseNotCell(t *testing.T) {
	m := &echoModel{byEval: map[string]string{"2": "cc"}, fail: map[string]error{"1": errors.New("boom")}}
	r := &skilleval.Runner{Spec: cellSpec(), Model: m, Eval: containsEval{}}
	res, err := r.Run(context.Background(), spec.Candidate{Name: "m/skill", SkillState: spec.StateSkill}, nil)
	require.NoError(t, err)
	cell, _ := skilleval.DecodeCell(res.Output)
	assert.Equal(t, "boom", cell.Cases[0].Error)
	assert.Equal(t, "fail", cell.Cases[0].Assertions[0].Verdict)
	assert.Contains(t, cell.Cases[0].Assertions[0].Reason, "model call failed: boom")
	assert.Equal(t, "pass", cell.Cases[1].Assertions[0].Verdict)
}

func TestSkillEvalRunner_EvaFailureIsInfraError(t *testing.T) {
	m := &echoModel{byEval: map[string]string{"1": "aa"}}
	r := &skilleval.Runner{Spec: cellSpec(), Model: m, Eval: containsEval{err: errors.New("eva gone")}}
	res, err := r.Run(context.Background(), spec.Candidate{Name: "m/skill"}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "eva gone")
	assert.NotNil(t, res, "partial result still returned")
}

func TestSkillEvalRunner_NoScoredAssertionsAccuracyUndefined(t *testing.T) {
	c := &skilleval.Cell{Cases: []skilleval.CaseResult{{Assertions: []skilleval.AssertionResult{{Verdict: "na"}, {Verdict: "skip"}}}}}
	_, ok := c.Accuracy()
	assert.False(t, ok)
}

func TestSkillEvalRunner_MixedAccuracyExcludesSkips(t *testing.T) {
	c := &skilleval.Cell{Cases: []skilleval.CaseResult{{Assertions: []skilleval.AssertionResult{
		{Verdict: "pass"}, {Verdict: "fail"}, {Verdict: "skip"}, {Verdict: "skip"}, {Verdict: "pass"}}}}}
	acc, ok := c.Accuracy()
	require.True(t, ok)
	assert.InDelta(t, 2.0/3.0, acc, 1e-9)
	assert.Equal(t, 2, c.Skipped())
}

func TestSkillEvalRunner_AllSkippedOmitsAccuracyMetric(t *testing.T) {
	m := &echoModel{byEval: map[string]string{"1": "x", "2": "y"}}
	sp := &spec.Spec{Evals: []spec.EvalCase{{ID: "1", Prompt: "p", Assertions: []spec.Assertion{{ID: "1.1", Text: "SKIP: a"}, {ID: "1.2", Text: "SKIP: b"}}}}}
	r := &skilleval.Runner{Spec: sp, Model: m, Eval: containsEval{}}
	res, err := r.Run(context.Background(), spec.Candidate{Name: "m/skill"}, nil)
	require.NoError(t, err)
	pm := res.Metadata["plugin_metrics"].(map[string]float64)
	_, has := pm["accuracy"]
	assert.False(t, has, "accuracy undefined, not 0 or 1")
	assert.Equal(t, 2.0, pm["assertions_skipped"])
	_, has = res.Metadata["accuracy"]
	assert.False(t, has)
}
