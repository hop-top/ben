package unit_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/skilleval"
)

func lockOf(t *testing.T) []byte {
	t.Helper()
	rep, err := skilleval.NewReport(reportSpec(), reportRun(t))
	require.NoError(t, err)
	b, err := rep.Lock()
	require.NoError(t, err)
	return b
}

func TestSkillEvalLock_Shape(t *testing.T) {
	b := lockOf(t)
	assert.True(t, bytes.HasSuffix(b, []byte("}\n")), "newline-terminated")
	var doc map[string]any
	require.NoError(t, json.Unmarshal(b, &doc))
	assert.EqualValues(t, 1, doc["lock_version"])
	assert.Equal(t, "cg", doc["suite"])
	skill := doc["skill"].(map[string]any)
	assert.Equal(t, "conventional-git", skill["name"])
	assert.Equal(t, "v1.0.0", skill["version"])
	assert.Regexp(t, `^sha256:[0-9a-f]{64}$`, skill["sha256"])
	cells := doc["cells"].([]any)
	require.Len(t, cells, 3)
	first := cells[0].(map[string]any)
	assert.Equal(t, "haiku/control", first["candidate"], "cells sorted by candidate")
	assert.Equal(t, "control", first["skill_state"])
	assert.EqualValues(t, 1, first["passed"])
	assert.EqualValues(t, 3, first["total"])
	assert.InDelta(t, 0.3333, first["accuracy"], 1e-9, "rounded to 4 places")
	assert.EqualValues(t, 0, first["skipped"])
	res := first["results"].([]any)[0].(map[string]any)
	assert.Equal(t, map[string]any{"eval": "1", "assertion": "1.1", "verdict": "fail"}, res)
}

func TestSkillEvalLock_SkipsCountedSeparately(t *testing.T) {
	var doc struct {
		Cells []struct {
			Candidate string   `json:"candidate"`
			Accuracy  *float64 `json:"accuracy"`
			Passed    int      `json:"passed"`
			Total     int      `json:"total"`
			Skipped   int      `json:"skipped"`
			Results   []struct{ Assertion, Verdict string }
		} `json:"cells"`
	}
	require.NoError(t, json.Unmarshal(lockOf(t), &doc))
	var got bool
	for _, c := range doc.Cells {
		if c.Candidate != "sonnet/skill" {
			continue
		}
		got = true
		assert.Equal(t, 1, c.Skipped)
		assert.Equal(t, 1, c.Total, "skips not scored")
		require.NotNil(t, c.Accuracy)
		assert.InDelta(t, 1.0, *c.Accuracy, 1e-9)
		assert.Equal(t, "skip", c.Results[1].Verdict)
	}
	assert.True(t, got)
}

func TestSkillEvalLock_AllSkippedAccuracyNull(t *testing.T) {
	r := reportRun(t)
	c := skilleval.Cell{Candidate: "sonnet/skill", State: "skill", Cases: []skilleval.CaseResult{
		{EvalID: "1", Assertions: []skilleval.AssertionResult{v("1.1", "t", "skip", ""), v("1.2", "t", "skip", "")}}}}
	r.Candidates[0].RawOutput = cellJSON(t, c)
	rep, err := skilleval.NewReport(reportSpec(), r)
	require.NoError(t, err)
	b, err := rep.Lock()
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(b, &doc))
	for _, c := range doc["cells"].([]any) {
		m := c.(map[string]any)
		if m["candidate"] == "sonnet/skill" {
			v, present := m["accuracy"]
			assert.True(t, present)
			assert.Nil(t, v, "null, never 0 or 1")
		}
	}
}

func TestSkillEvalLock_NoRunSpecificOrMachineContent(t *testing.T) {
	s := string(lockOf(t))
	for _, banned := range []string{"01ABC", "2026-01-02", "/Users", "/tmp", "feat/worktree-oauth", "contains 'worktree'", "timestamp"} {
		assert.NotContains(t, s, banned)
	}
}

func TestSkillEvalLock_DeterministicAndOrderIndependent(t *testing.T) {
	a := lockOf(t)

	r2 := reportRun(t)
	r2.RunID, r2.Timestamp = "ZZZ", parseTime("2031-05-05T00:00:00Z")
	r2.Candidates[0], r2.Candidates[2] = r2.Candidates[2], r2.Candidates[0]
	for i := range r2.Candidates { // responses and reasons are not locked
		var c skilleval.Cell
		require.NoError(t, json.Unmarshal([]byte(r2.Candidates[i].RawOutput), &c))
		for j := range c.Cases {
			c.Cases[j].Response += " (different)"
			for k := range c.Cases[j].Assertions {
				if c.Cases[j].Assertions[k].Reason != "" {
					c.Cases[j].Assertions[k].Reason = "different reason"
				}
			}
		}
		r2.Candidates[i].RawOutput = cellJSON(t, c)
	}
	sp := reportSpec()
	sp.Candidates[0], sp.Candidates[2] = sp.Candidates[2], sp.Candidates[0]
	rep, err := skilleval.NewReport(sp, r2)
	require.NoError(t, err)
	b, err := rep.Lock()
	require.NoError(t, err)
	assert.Equal(t, string(a), string(b))
}

func TestSkillEvalLock_ContentHashCoversDocument(t *testing.T) {
	b := lockOf(t)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(b, &doc))
	got := doc["content_hash"].(string)
	require.True(t, strings.HasPrefix(got, "sha256:"))

	// Recompute: drop content_hash, re-encode canonically, hash.
	delete(doc, "content_hash")
	orig := string(b)
	idx := strings.Index(orig, `  "content_hash"`)
	require.True(t, idx > 0, "content_hash is the last field")
	body := strings.TrimRight(orig[:idx], ",\n ") + "\n}\n"
	sum := sha256.Sum256([]byte(body))
	assert.Equal(t, "sha256:"+hex.EncodeToString(sum[:]), got)
}

func TestSkillEvalLock_VerdictChangeChangesHash(t *testing.T) {
	a := lockOf(t)
	r := reportRun(t)
	var c skilleval.Cell
	require.NoError(t, json.Unmarshal([]byte(r.Candidates[1].RawOutput), &c))
	c.Cases[0].Assertions[0].Verdict = "pass"
	r.Candidates[1].RawOutput = cellJSON(t, c)
	rep, err := skilleval.NewReport(reportSpec(), r)
	require.NoError(t, err)
	b, err := rep.Lock()
	require.NoError(t, err)
	assert.NotEqual(t, string(a), string(b))
}

func TestSkillEvalLock_NaturalIDOrder(t *testing.T) {
	sp := reportSpec()
	sp.Evals = nil
	for _, id := range []string{"10", "2", "1"} {
		sp.Evals = append(sp.Evals, specEval(id))
	}
	r := reportRun(t)
	rep, err := skilleval.NewReport(sp, r)
	require.NoError(t, err)
	b, err := rep.Lock()
	require.NoError(t, err)
	s := string(b)
	i1, i2, i10 := strings.Index(s, `"id": "1"`), strings.Index(s, `"id": "2"`), strings.Index(s, `"id": "10"`)
	assert.True(t, i1 < i2 && i2 < i10, "1, 2, 10 not 1, 10, 2")
}
