package e2e_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun_AlwaysReportsWarmupAndRepeat(t *testing.T) {
	out, se, err := runFilter(t, "--suite", "@suite", "--quiet")
	require.NoError(t, err, "stdout=%s stderr=%s", out, se)
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(out), &raw))
	assert.JSONEq(t, `0`, string(raw["warmup"]), "warmup 0 must be present")
	assert.JSONEq(t, `1`, string(raw["repeat"]), "default repeat is 1")

	out, se, err = runFilter(t, "--suite", "@suite", "--quiet", "--repeat", "3", "--warmup", "2")
	require.NoError(t, err, "stdout=%s stderr=%s", out, se)
	require.NoError(t, json.Unmarshal([]byte(out), &raw))
	assert.JSONEq(t, `2`, string(raw["warmup"]))
	assert.JSONEq(t, `3`, string(raw["repeat"]))
}

// suite order: bad, good; rank order: good, bad.
const orderSuite = `
name: order-suite
version: 1
task:
  prompt: "x"
candidates:
  - {name: bad, adapter: cli, cmd: "false"}
  - {name: good, adapter: cli, cmd: "true"}
metrics: [exit_code]
scorer:
  strategy: single:exit_code
`

func TestRun_OrderFlag(t *testing.T) {
	decode := func(args ...string) filterResult {
		t.Helper()
		out, se, err := runFilterSuite(t, orderSuite, append([]string{"--suite", "@suite", "--quiet"}, args...)...)
		require.NoError(t, err, "stdout=%s stderr=%s", out, se)
		var r filterResult
		require.NoError(t, json.Unmarshal([]byte(out), &r))
		return r
	}

	r := decode()
	assert.Equal(t, []string{"good", "bad"}, names(r), "default is rank order")
	r = decode("--order", "rank")
	assert.Equal(t, []string{"good", "bad"}, names(r))

	r = decode("--order", "suite")
	assert.Equal(t, []string{"bad", "good"}, names(r), "suite order")
	require.NotNil(t, r.Winner)
	assert.Equal(t, "good", *r.Winner, "winner unchanged")
	assert.Equal(t, 2, *r.Candidates[0].Rank, "ranks unchanged")
	assert.Equal(t, 1, *r.Candidates[1].Rank)
}

func TestRun_OrderSuiteWithCandidateFilter(t *testing.T) {
	out, se, err := runFilterSuite(t, orderSuite, "--suite", "@suite", "--quiet",
		"--order", "suite", "--candidate", "good,bad")
	require.NoError(t, err, "stdout=%s stderr=%s", out, se)
	var r filterResult
	require.NoError(t, json.Unmarshal([]byte(out), &r))
	assert.Equal(t, []string{"bad", "good"}, names(r), "filtered suite order, not flag order")
}

func TestRun_OrderSuiteInlineCandidates(t *testing.T) {
	out, se, err := runFilter(t, "--quiet", "--order", "suite", "--task", "t",
		"--candidates", "bad=cli=false,good=cli=true",
		"--metric", "exit_code", "--scorer", "single:exit_code")
	require.NoError(t, err, "stdout=%s stderr=%s", out, se)
	var r filterResult
	require.NoError(t, json.Unmarshal([]byte(out), &r))
	assert.Equal(t, []string{"bad", "good"}, names(r), "inline: flag order")
}

func TestRun_OrderSuiteTable(t *testing.T) {
	ben := buildBen(t)
	suite := filepath.Join(t.TempDir(), "suite.yaml")
	require.NoError(t, os.WriteFile(suite, []byte(orderSuite), 0o644))
	run := func(order string) string {
		cmd := exec.Command(ben, "run", "--suite", suite, "--format", "table", "--quiet", "--order", order)
		cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+t.TempDir())
		out, err := cmd.Output()
		require.NoError(t, err)
		return string(out)
	}
	rank := run("rank")
	assert.Less(t, strings.Index(rank, "good"), strings.Index(rank, "bad"))
	suiteOut := run("suite")
	assert.Less(t, strings.Index(suiteOut, "bad"), strings.Index(suiteOut, "good"))
}

func TestRun_OrderInvalidIsUsageError(t *testing.T) {
	for _, args := range [][]string{{"--order", "alpha"}, {"--order", "alpha", "--dry-run"}} {
		out, se, err := runFilterSuite(t, orderSuite, append([]string{"--suite", "@suite"}, args...)...)
		require.Error(t, err)
		assert.Contains(t, out+se, `"code": "USAGE"`)
		assert.Contains(t, out+se, "rank")
		assert.Contains(t, out+se, "suite")
	}
}

func TestSpec_ListsOrderFlag(t *testing.T) {
	ben := buildBen(t)
	out, err := exec.Command(ben, "spec", "--format", "json").CombinedOutput()
	require.NoError(t, err, "%s", out)
	assert.Contains(t, string(out), `"name": "order"`)
}

const colonSuite = `name: o
version: 1
task:
  prompt: "x"
candidates:
  - name: a
    adapter: cli
    cmd: echo foo: bar
`

func TestRun_UnquotedColonHint(t *testing.T) {
	out, se, err := runFilterSuite(t, colonSuite, "--suite", "@suite", "--quiet")
	require.Error(t, err)
	var env struct {
		Code         string `json:"code"`
		Message      string `json:"message"`
		SuggestedFix string `json:"suggested_fix"`
	}
	// The envelope is the first JSON value (quiet drops progress events); a human rendering follows.
	require.NoError(t, json.NewDecoder(strings.NewReader(out+se)).Decode(&env), "out=%s se=%s", out, se)
	assert.Contains(t, env.Message, "suite.yaml:8", "file:line")
	assert.Contains(t, env.Message, "mapping values are not allowed in this context", "original yaml message kept")
	assert.Contains(t, env.SuggestedFix, `cmd: "echo foo: bar"`)
}

func TestRun_DryRunReflectsRepeatWarmup(t *testing.T) {
	out, se, err := runFilter(t, "--suite", "@suite", "--dry-run", "--quiet",
		"--repeat", "3", "--warmup", "2", "--aggregate", "median")
	require.NoError(t, err, "stdout=%s stderr=%s", out, se)
	var plan struct {
		Args    map[string]any `json:"args"`
		Effects []struct {
			Target string `json:"target"`
			Detail string `json:"detail"`
		} `json:"effects"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &plan), out)
	assert.EqualValues(t, 3, plan.Args["repeat"])
	assert.EqualValues(t, 2, plan.Args["warmup"])
	assert.Equal(t, "median", plan.Args["aggregate"])
	var exec int
	for _, e := range plan.Effects {
		if strings.HasPrefix(e.Target, "candidate/") {
			exec++
			assert.Contains(t, e.Detail, "executions=5 (warmup=2 + repeat=3)")
		}
	}
	assert.Equal(t, 3, exec, "candidates are not expanded per execution")

	// Defaults: repeat 1, warmup 0, aggregate mean.
	out, se, err = runFilter(t, "--suite", "@suite", "--dry-run", "--quiet")
	require.NoError(t, err, "stdout=%s stderr=%s", out, se)
	require.NoError(t, json.Unmarshal([]byte(out), &plan), out)
	assert.EqualValues(t, 1, plan.Args["repeat"])
	assert.EqualValues(t, 0, plan.Args["warmup"])
	assert.Equal(t, "mean", plan.Args["aggregate"])
}

func TestRun_DryRunRejectsBadRepeat(t *testing.T) {
	out, se, err := runFilter(t, "--suite", "@suite", "--dry-run", "--quiet", "--repeat", "0")
	require.Error(t, err)
	// Error envelope is JSON; "<" / ">" are escaped as \u003c / \u003e.
	assert.Regexp(t, `--repeat must be (>|\\u003e)= 1`, out+se)
}
