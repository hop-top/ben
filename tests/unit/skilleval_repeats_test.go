package unit_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/bench"
	"hop.top/ben/internal/run"
	"hop.top/ben/internal/skilleval"
	"hop.top/ben/internal/spec"
)

func TestSkillEvalRepeat1_RunnerOutputHasNoRepeatFields(t *testing.T) {
	m := &seqModel{resp: []string{"aa bb"}}
	r := &skilleval.Runner{Spec: oneEval(), Model: m, Eval: containsEval{}, Repeat: 1}
	res, err := r.Run(context.Background(), spec.Candidate{Name: "m/skill", SkillState: spec.StateSkill}, nil)
	require.NoError(t, err)
	assert.NotContains(t, res.Output, "runs")
	pm := res.Metadata["plugin_metrics"].(map[string]float64)
	assert.NotContains(t, pm, "assertions_flaky")
}

// seqModel answers call i with resp[i] (last repeats).
type seqModel struct {
	resp  []string
	calls int
}

func (m *seqModel) Run(_ context.Context, _ spec.Candidate, _ map[string]string) (*adapter.Result, error) {
	i := m.calls
	if i >= len(m.resp) {
		i = len(m.resp) - 1
	}
	m.calls++
	return &adapter.Result{Output: m.resp[i]}, nil
}

func oneEval() *spec.Spec {
	return &spec.Spec{Evals: []spec.EvalCase{{ID: "1", Prompt: "p", Assertions: []spec.Assertion{
		{ID: "1.1", Text: "has 'aa'"}, {ID: "1.2", Text: "has 'bb'"}}}}}
}

func oneEvalSuite() *spec.Spec {
	s := oneEval()
	s.Kind = spec.KindSkillEval
	s.Name = "s"
	s.Skill = &spec.Skill{Name: "sk", Content: "R"}
	s.Candidates = []spec.Candidate{{Name: "m/skill", Model: "m", SkillState: spec.StateSkill}}
	return s
}

// measured drives Runner through bench.Measure like `ben run` does and
// returns the outcome plus a run record carrying the cell's raw output.
func measured(t *testing.T, resp []string, warmup, repeat int, agg string) (*bench.Outcome, *run.Run) {
	t.Helper()
	r := &skilleval.Runner{Spec: oneEval(), Model: &seqModel{resp: resp}, Eval: containsEval{}, Warmup: warmup, Repeat: repeat}
	c := spec.Candidate{Name: "m/skill", Model: "m", SkillState: spec.StateSkill}
	oc := bench.Measure(context.Background(), r, c, nil, []string{"accuracy"},
		bench.Options{Repeat: repeat, Warmup: warmup, Aggregate: agg})
	require.NoError(t, oc.Err)
	return oc, &run.Run{Repeat: repeat, Warmup: warmup, Aggregate: agg,
		Candidates: []run.CandidateResult{{Name: "m/skill", RawOutput: oc.Output, Metrics: oc.Metrics}}}
}

func TestSkillEvalRepeats_ReportLockMetricAgree(t *testing.T) {
	// call 0 is warmup (all fail); measured accuracies 1, .5, 0, 1.
	resp := []string{"", "aa bb", "aa", "", "aa bb"}
	for agg, want := range map[string]float64{"": 0.625, "mean": 0.625, "median": 0.75} {
		oc, rn := measured(t, resp, 1, 4, agg)
		assert.InDelta(t, want, oc.Metrics["accuracy"], 1e-9, agg)

		rep, err := skilleval.NewReport(oneEvalSuite(), rn)
		require.NoError(t, err)
		lockB, err := rep.Lock()
		require.NoError(t, err)
		var lock struct {
			Cells []struct {
				Accuracy *float64 `json:"accuracy"`
				Repeat   int      `json:"repeat"`
			} `json:"cells"`
		}
		require.NoError(t, json.Unmarshal(lockB, &lock))
		require.Len(t, lock.Cells, 1)
		require.NotNil(t, lock.Cells[0].Accuracy)
		assert.InDelta(t, oc.Metrics["accuracy"], *lock.Cells[0].Accuracy, 5e-5, "lock vs metric, "+agg)
		assert.Equal(t, 4, lock.Cells[0].Repeat, "warmup excluded")
		md := string(rep.Markdown())
		pct := fmt.Sprintf("%.0f%%", oc.Metrics["accuracy"]*100)
		assert.Contains(t, md, "| m/skill | "+pct+" |", "report vs metric, "+agg)
	}
}

func TestSkillEvalRepeats_WarmupExcluded(t *testing.T) {
	// warmup all-fail would drag the mean to 0.4 if counted.
	_, rn := measured(t, []string{"", "aa bb", "aa bb", "aa bb"}, 1, 3, "mean")
	rep, err := skilleval.NewReport(oneEvalSuite(), rn)
	require.NoError(t, err)
	lockB, _ := rep.Lock()
	var lock map[string]any
	require.NoError(t, json.Unmarshal(lockB, &lock))
	cell := lock["cells"].([]any)[0].(map[string]any)
	assert.EqualValues(t, 1, cell["accuracy"])
	assert.EqualValues(t, 6, cell["passed"])
	assert.EqualValues(t, 6, cell["total"])
	for _, r := range cell["results"].([]any) {
		assert.Equal(t, "pass", r.(map[string]any)["verdict"])
		assert.EqualValues(t, 3, r.(map[string]any)["passed"])
		assert.EqualValues(t, 0, r.(map[string]any)["failed"])
	}
}

func TestSkillEvalRepeats_VerdictsAndRates(t *testing.T) {
	// 1.1 passes 3/3, 1.2 fails 3/3 ... use 3 evals' worth via one eval w/ 4 assertions.
	s := &spec.Spec{Kind: spec.KindSkillEval, Name: "s", Skill: &spec.Skill{Name: "sk", Content: "R"},
		Evals: []spec.EvalCase{{ID: "1", Prompt: "p", Assertions: []spec.Assertion{
			{ID: "1.1", Text: "has 'aa'"}, // always
			{ID: "1.2", Text: "has 'zz'"}, // never
			{ID: "1.3", Text: "has 'bb'"}, // mixed: 1 of 3
			{ID: "1.4", Text: "SKIP: x"},  // skipped always
			{ID: "1.5", Text: "has 'cc'"}, // pass/skip never mixed here; pass in 2, fail in 1
		}}},
		Candidates: []spec.Candidate{{Name: "m/skill", Model: "m", SkillState: spec.StateSkill}}}
	r := &skilleval.Runner{Spec: s, Model: &seqModel{resp: []string{"aa bb cc", "aa first-fail", "aa cc"}},
		Eval: containsEval{}, Repeat: 3}
	c := spec.Candidate{Name: "m/skill", Model: "m", SkillState: spec.StateSkill}
	oc := bench.Measure(context.Background(), r, c, nil, []string{"accuracy"}, bench.Options{Repeat: 3})
	rn := &run.Run{Repeat: 3, Candidates: []run.CandidateResult{{Name: "m/skill", RawOutput: oc.Output}}}
	rep, err := skilleval.NewReport(s, rn)
	require.NoError(t, err)
	md := string(rep.Markdown())

	assert.Contains(t, md, "| 1.1 | has 'aa' | ✓ 3/3 |")
	assert.Contains(t, md, "| 1.2 | has 'zz' | ✗ 0/3 missing zz |")
	assert.Contains(t, md, "| 1.3 | has 'bb' | ~ 1/3 missing bb |")
	assert.Contains(t, md, "| 1.4 | SKIP: x | ⊘ skip: no judge |")
	assert.Contains(t, md, "| 1.5 | has 'cc' | ~ 2/3 missing cc |")
	// 1.2 fails in every repeat: the first repeat's response stands for them.
	assert.Contains(t, md, "**m/skill** output (failed 3 of 3):")
	assert.Contains(t, md, "> aa bb cc")
	assert.NotContains(t, md, "> aa first-fail")

	lockB, err := rep.Lock()
	require.NoError(t, err)
	var lock struct {
		LockVersion int `json:"lock_version"`
		Cells       []struct {
			Repeat  int `json:"repeat"`
			Skipped int `json:"skipped"`
			Results []struct {
				Assertion string `json:"assertion"`
				Verdict   string `json:"verdict"`
				Passed    *int   `json:"passed"`
				Failed    *int   `json:"failed"`
				Skipped   *int   `json:"skipped"`
			} `json:"results"`
		} `json:"cells"`
	}
	require.NoError(t, json.Unmarshal(lockB, &lock))
	assert.Equal(t, 1, lock.LockVersion)
	cell := lock.Cells[0]
	assert.Equal(t, 3, cell.Repeat)
	type cnt struct {
		verdict string
		p, f, s int
	}
	want := map[string]cnt{"1.1": {"pass", 3, 0, 0}, "1.2": {"fail", 0, 3, 0}, "1.3": {"flaky", 1, 2, 0},
		"1.4": {"skip", 0, 0, 3}, "1.5": {"flaky", 2, 1, 0}}
	for _, r := range cell.Results {
		w := want[r.Assertion]
		assert.Equal(t, w.verdict, r.Verdict, r.Assertion)
		require.NotNil(t, r.Passed, r.Assertion)
		assert.Equal(t, []int{w.p, w.f, w.s}, []int{*r.Passed, *r.Failed, *r.Skipped}, r.Assertion)
	}

	// flaky metric on the final measured trial.
	pm := oc.Trials[len(oc.Trials)-1]
	assert.EqualValues(t, 2, pm["assertions_flaky"])
}

func TestSkillEvalRepeats_QuoteIsFirstFailingRepeat(t *testing.T) {
	cs := func(resp, vd string) []skilleval.CaseResult {
		return []skilleval.CaseResult{{EvalID: "1", Response: resp, Assertions: []skilleval.AssertionResult{v("1.1", "t", vd, "")}}}
	}
	cell := skilleval.Cell{Candidate: "m/skill", State: "skill", Cases: cs("C", "fail"),
		Runs: []skilleval.Cell{{Cases: cs("A", "pass")}, {Cases: cs("B", "fail")}, {Cases: cs("C", "fail")}}}
	s := &spec.Spec{Kind: spec.KindSkillEval, Name: "s", Skill: &spec.Skill{Name: "sk"},
		Evals:      []spec.EvalCase{{ID: "1", Prompt: "p", Assertions: []spec.Assertion{{ID: "1.1", Text: "t"}}}},
		Candidates: []spec.Candidate{{Name: "m/skill", SkillState: spec.StateSkill}}}
	rep, err := skilleval.NewReport(s, &run.Run{Candidates: []run.CandidateResult{{Name: "m/skill", RawOutput: cellJSON(t, cell)}}})
	require.NoError(t, err)
	md := string(rep.Markdown())
	assert.Contains(t, md, "output (failed 2 of 3):\n\n> B\n")
	assert.NotContains(t, md, "> A")
	assert.NotContains(t, md, "> C")
}

func TestSkillEvalRepeats_SkipsInSomeRepeatsDoNotCount(t *testing.T) {
	cs := func(vd string) skilleval.CaseResult {
		return skilleval.CaseResult{EvalID: "1", Response: "r", Assertions: []skilleval.AssertionResult{
			{ID: "1.1", Text: "t", Verdict: vd, Reason: "why"}}}
	}
	cell := skilleval.Cell{Candidate: "m/skill", State: "skill", Cases: []skilleval.CaseResult{cs("pass")},
		Runs: []skilleval.Cell{{Cases: []skilleval.CaseResult{cs("skip")}}, {Cases: []skilleval.CaseResult{cs("pass")}},
			{Cases: []skilleval.CaseResult{cs("pass")}}}}
	s := &spec.Spec{Kind: spec.KindSkillEval, Name: "s", Skill: &spec.Skill{Name: "sk"},
		Evals:      []spec.EvalCase{{ID: "1", Prompt: "p", Assertions: []spec.Assertion{{ID: "1.1", Text: "t"}}}},
		Candidates: []spec.Candidate{{Name: "m/skill", SkillState: spec.StateSkill}}}
	rep, err := skilleval.NewReport(s, &run.Run{Candidates: []run.CandidateResult{{Name: "m/skill", RawOutput: cellJSON(t, cell)}}})
	require.NoError(t, err)
	assert.Contains(t, string(rep.Markdown()), "✓ 2/2")
}

func TestSkillEvalRepeats_AllSkippedRepeatsUndefined(t *testing.T) {
	s := &spec.Spec{Kind: spec.KindSkillEval, Name: "s", Skill: &spec.Skill{Name: "sk", Content: "R"},
		Evals:      []spec.EvalCase{{ID: "1", Prompt: "p", Assertions: []spec.Assertion{{ID: "1.1", Text: "SKIP: x"}}}},
		Candidates: []spec.Candidate{{Name: "m/skill", Model: "m", SkillState: spec.StateSkill}}}
	r := &skilleval.Runner{Spec: s, Model: &seqModel{resp: []string{"x"}}, Eval: containsEval{}, Repeat: 3}
	oc := bench.Measure(context.Background(), r, s.Candidates[0], nil, []string{"accuracy"}, bench.Options{Repeat: 3})
	_, has := oc.Metrics["accuracy"]
	assert.False(t, has)
	rep, err := skilleval.NewReport(s, &run.Run{Repeat: 3, Candidates: []run.CandidateResult{{Name: "m/skill", RawOutput: oc.Output}}})
	require.NoError(t, err)
	lockB, _ := rep.Lock()
	assert.Contains(t, string(lockB), `"accuracy": null`)
	assert.Contains(t, string(rep.Markdown()), "| m/skill | n/a |")
	assert.Contains(t, string(rep.Markdown()), "⊘ skip")
}

func TestSkillEvalRepeats_UndefinedRepeatExcludedFromAggregate(t *testing.T) {
	// accuracies: 1, undefined (all skipped), 0 -> mean 50%; counting the
	// undefined run as 0 would give 33%, using the last run alone 0%.
	cs := func(vd string) []skilleval.CaseResult {
		return []skilleval.CaseResult{{EvalID: "1", Response: "r", Assertions: []skilleval.AssertionResult{v("1.1", "t", vd, "")}}}
	}
	cell := skilleval.Cell{Candidate: "m/skill", State: "skill", Cases: cs("fail"),
		Runs: []skilleval.Cell{{Cases: cs("pass")}, {Cases: cs("skip")}, {Cases: cs("fail")}}}
	s := &spec.Spec{Kind: spec.KindSkillEval, Name: "s", Skill: &spec.Skill{Name: "sk"},
		Evals:      []spec.EvalCase{{ID: "1", Prompt: "p", Assertions: []spec.Assertion{{ID: "1.1", Text: "t"}}}},
		Candidates: []spec.Candidate{{Name: "m/skill", SkillState: spec.StateSkill}}}
	rep, err := skilleval.NewReport(s, &run.Run{Candidates: []run.CandidateResult{{Name: "m/skill", RawOutput: cellJSON(t, cell)}}})
	require.NoError(t, err)
	assert.Contains(t, string(rep.Markdown()), "| m/skill | 50% |")
}

func TestSkillEvalRepeats_LockDeterministic(t *testing.T) {
	resp := []string{"", "aa bb", "aa", "", "aa bb"}
	var locks, mds []string
	for i := 0; i < 2; i++ {
		_, rn := measured(t, resp, 1, 4, "mean")
		rn.RunID = []string{"A", "B"}[i]
		rep, err := skilleval.NewReport(oneEvalSuite(), rn)
		require.NoError(t, err)
		l, err := rep.Lock()
		require.NoError(t, err)
		locks, mds = append(locks, string(l)), append(mds, string(rep.Markdown()))
	}
	assert.Equal(t, locks[0], locks[1])
	assert.Equal(t, mds[0], mds[1])
	assert.False(t, strings.Contains(locks[0], "aa bb"), "no responses in lock")
}

// assertions_flaky is only on the final trial; it must still survive
// bench.Measure's aggregation (dropPartialMetrics runs only for stopped runs).
func TestSkillEvalRepeats_FlakyMetricSurvivesMeasure(t *testing.T) {
	// 1.1 passes in 2 of 3, 1.2 in 1 of 3: two flaky assertions.
	for _, agg := range []string{"", "median", "p95"} {
		oc, _ := measured(t, []string{"aa bb", "aa", ""}, 0, 3, agg)
		assert.Nil(t, oc.Stop)
		got, ok := oc.Metrics["assertions_flaky"]
		require.True(t, ok, "assertions_flaky dropped from aggregate, agg=%q", agg)
		assert.EqualValues(t, 2, got, agg)
		assert.Equal(t, 1, oc.Stats["assertions_flaky"].N, "final trial only")
		assert.Contains(t, oc.Metrics, "assertions_skipped")
	}
}
