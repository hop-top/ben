package unit_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/run"
	"hop.top/ben/internal/skilleval"
	"hop.top/ben/internal/spec"
)

func reportSpec() *spec.Spec {
	return &spec.Spec{
		Kind:  spec.KindSkillEval,
		Name:  "cg",
		Skill: &spec.Skill{Name: "conventional-git", Version: "v1.0.0", Content: "R"},
		Evals: []spec.EvalCase{
			{ID: "1", Name: "worktree echoed", Prompt: "p1", Trap: "model echoes worktree", ExpectedOutput: "feat/oauth-login",
				Assertions: []spec.Assertion{{ID: "1.1", Text: "no worktree"}, {ID: "1.2", Text: "starts with feat/ | pipe"}}},
			{ID: "2", Prompt: "p2", Trap: "chore instead of build",
				Assertions: []spec.Assertion{{ID: "2.1", Text: "type is build"}}},
		},
		Candidates: []spec.Candidate{
			{Name: "haiku/skill", Model: "claude-haiku", SkillState: spec.StateSkill},
			{Name: "haiku/control", Model: "claude-haiku", SkillState: spec.StateControl},
			{Name: "sonnet/skill", Model: "claude-sonnet", SkillState: spec.StateSkill},
		},
	}
}

func cellJSON(t *testing.T, c skilleval.Cell) string {
	t.Helper()
	b, err := json.Marshal(c)
	require.NoError(t, err)
	return string(b)
}

func v(id, text, verdict, reason string) skilleval.AssertionResult {
	return skilleval.AssertionResult{ID: id, Text: text, Verdict: verdict, Reason: reason}
}

func reportRun(t *testing.T) *run.Run {
	t.Helper()
	skill := skilleval.Cell{Candidate: "haiku/skill", Model: "claude-haiku", State: "skill", Cases: []skilleval.CaseResult{
		{EvalID: "1", Response: "feat/oauth-login", Assertions: []skilleval.AssertionResult{v("1.1", "no worktree", "pass", ""), v("1.2", "starts with feat/ | pipe", "pass", "")}},
		{EvalID: "2", Response: "build(deps): bump", Assertions: []skilleval.AssertionResult{v("2.1", "type is build", "pass", "")}},
	}}
	control := skilleval.Cell{Candidate: "haiku/control", Model: "claude-haiku", State: "control", Cases: []skilleval.CaseResult{
		{EvalID: "1", Response: "feat/worktree-oauth\nbecause worktrees", Assertions: []skilleval.AssertionResult{v("1.1", "no worktree", "fail", "contains 'worktree'"), v("1.2", "starts with feat/ | pipe", "pass", "")}},
		{EvalID: "2", Response: "chore(deps): bump", Assertions: []skilleval.AssertionResult{v("2.1", "type is build", "fail", "")}},
	}}
	sonnet := skilleval.Cell{Candidate: "sonnet/skill", Model: "claude-sonnet", State: "skill", Cases: []skilleval.CaseResult{
		{EvalID: "1", Response: "r", Assertions: []skilleval.AssertionResult{v("1.1", "no worktree", "pass", ""), v("1.2", "starts with feat/ | pipe", "skip", "no judge")}},
		{EvalID: "2", Response: "r", Assertions: []skilleval.AssertionResult{v("2.1", "type is build", "na", "")}},
	}}
	// Run order differs from suite order on purpose: output must follow the suite.
	return &run.Run{RunID: "01ABC", Suite: "cg", Timestamp: parseTime("2026-01-02T03:04:05Z"), Candidates: []run.CandidateResult{
		{Name: "sonnet/skill", RawOutput: cellJSON(t, sonnet)},
		{Name: "haiku/control", RawOutput: cellJSON(t, control)},
		{Name: "haiku/skill", RawOutput: cellJSON(t, skill)},
	}}
}

func TestSkillEvalReport_Markdown(t *testing.T) {
	rep, err := skilleval.NewReport(reportSpec(), reportRun(t))
	require.NoError(t, err)
	md := string(rep.Markdown())

	// Summary: one row per skill.
	assert.Contains(t, md, "# Evaluations")
	assert.Contains(t, md, "## Summary")
	assert.Contains(t, md, "| `conventional-git` | v1.0.0 | 3 | 100% | 33% | +67pp | 3.00× |")
	// Per-skill section + per-model rows.
	assert.Contains(t, md, "## `conventional-git` — v1.0.0")
	assert.Contains(t, md, "| `claude-haiku` | 100% | 33% | +67pp |")
	assert.Contains(t, md, "| `claude-sonnet` | 100% | – | – |")
	// Per-candidate counts with skipped reported separately.
	assert.Contains(t, md, "| Candidate | Accuracy | Passed | Failed | Skipped |")
	assert.Contains(t, md, "| sonnet/skill | 100% | 1 | 0 | 1 |")
	assert.Contains(t, md, "| haiku/control | 33% | 1 | 2 | 0 |")
	// Trap + expected_output prose above each assertion group.
	i1 := strings.Index(md, "### Eval 1: worktree echoed")
	i2 := strings.Index(md, "### Eval 2")
	require.True(t, i1 > 0 && i2 > i1, md)
	g1 := md[i1:i2]
	assert.Contains(t, g1, "**Trap:** model echoes worktree")
	assert.Contains(t, g1, "**Expected:** feat/oauth-login")
	assert.True(t, strings.Index(g1, "**Trap:**") < strings.Index(g1, "| 1.1 |"), "prose above the table")
	// Matrix: columns follow suite candidate order; assertion rows.
	assert.Contains(t, g1, "| # | Assertion | haiku/skill | haiku/control | sonnet/skill |")
	assert.Contains(t, g1, "| 1.1 | no worktree | ✓ | ✗ contains 'worktree' | ✓ |")
	assert.Contains(t, g1, `| 1.2 | starts with feat/ \| pipe | ✓ | ✓ | ⊘ skip: no judge |`)
	assert.Contains(t, g1, "| | **Eval total** | **2/2** | **1/2** | **1/1** (1 skipped) |")
	// Inline output quote on fail, only for failing cells.
	assert.Contains(t, g1, "> feat/worktree-oauth")
	assert.Contains(t, g1, "> because worktrees")
	assert.NotContains(t, g1, "> feat/oauth-login\n> ")
	// n/a rendered, excluded from totals.
	assert.Contains(t, md, "| 2.1 | type is build | ✓ | ✗ | n/a |")
}

func TestSkillEvalReport_AllSkippedCellIsNA(t *testing.T) {
	r := reportRun(t)
	c := skilleval.Cell{Candidate: "sonnet/skill", State: "skill", Cases: []skilleval.CaseResult{
		{EvalID: "1", Response: "r", Assertions: []skilleval.AssertionResult{v("1.1", "no worktree", "skip", "no judge"), v("1.2", "x", "skip", "no judge")}}}}
	r.Candidates[0].RawOutput = cellJSON(t, c)
	rep, err := skilleval.NewReport(reportSpec(), r)
	require.NoError(t, err)
	md := string(rep.Markdown())
	assert.Contains(t, md, "| sonnet/skill | n/a | 0 | 0 | 2 |")
	assert.Contains(t, md, "| `claude-sonnet` | n/a | – | – |")
}

func TestSkillEvalReport_Deterministic(t *testing.T) {
	a, _ := skilleval.NewReport(reportSpec(), reportRun(t))
	r2 := reportRun(t)
	r2.RunID, r2.Timestamp = "OTHER", parseTime("2030-01-01T00:00:00Z")
	b, _ := skilleval.NewReport(reportSpec(), r2)
	assert.Equal(t, string(a.Markdown()), string(b.Markdown()), "no run id or timestamp in the report")
}

func TestSkillEvalReport_FilteredRunOmitsMissingCells(t *testing.T) {
	r := reportRun(t)
	r.Candidates = r.Candidates[2:] // haiku/skill only
	rep, err := skilleval.NewReport(reportSpec(), r)
	require.NoError(t, err)
	md := string(rep.Markdown())
	assert.Contains(t, md, "| # | Assertion | haiku/skill |")
	assert.NotContains(t, md, "haiku/control")
	assert.NotContains(t, md, "+67pp", "no delta without both states")
}

func TestSkillEvalReport_CandidateWithoutCellOutput(t *testing.T) {
	r := reportRun(t)
	r.Candidates[0].RawOutput = "not json"
	_, err := skilleval.NewReport(reportSpec(), r)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "sonnet/skill")
}

func TestSkillEvalReport_QuoteTruncated(t *testing.T) {
	r := reportRun(t)
	long := strings.Repeat("x", 2000)
	c := skilleval.Cell{Candidate: "haiku/control", State: "control", Cases: []skilleval.CaseResult{
		{EvalID: "1", Response: long, Assertions: []skilleval.AssertionResult{v("1.1", "no worktree", "fail", "")}}}}
	r.Candidates[1].RawOutput = cellJSON(t, c)
	rep, err := skilleval.NewReport(reportSpec(), r)
	require.NoError(t, err)
	md := string(rep.Markdown())
	assert.Contains(t, md, strings.Repeat("x", 400)+"…")
	assert.NotContains(t, md, strings.Repeat("x", 401))
}

func specEval(id string) spec.EvalCase {
	return spec.EvalCase{ID: id, Prompt: "p", Assertions: []spec.Assertion{{ID: id + ".1", Text: "t"}}}
}
