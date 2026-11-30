package unit_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/run"
)

func TestParseFailOn_Absolute(t *testing.T) {
	for _, tc := range []struct {
		in    string
		op    string
		limit float64
	}{
		{"accuracy<0.9", "<", 0.9},
		{" latency_ms > 500 ", ">", 500},
		{"a<=1", "<=", 1},
		{"a>=-2", ">=", -2},
		{"exit_code!=0", "!=", 0},
		{"exit_code==0", "==", 0},
	} {
		f, err := run.ParseFailOn(tc.in)
		require.NoError(t, err, tc.in)
		assert.Equal(t, tc.op, f.Op, tc.in)
		assert.Equal(t, tc.limit, f.Limit, tc.in)
		assert.False(t, f.Relative())
	}
}

func TestParseFailOn_Relative(t *testing.T) {
	f, err := run.ParseFailOn("accuracy:-0.05")
	require.NoError(t, err)
	assert.True(t, f.Relative())
	assert.Equal(t, 0.05, f.Slack)
	assert.Equal(t, -1, f.Sign)

	f, err = run.ParseFailOn("latency_ms:50")
	require.NoError(t, err)
	assert.Equal(t, 50.0, f.Slack)
	assert.Equal(t, 0, f.Sign)
}

func TestParseFailOn_Bad(t *testing.T) {
	for _, in := range []string{"", "accuracy", "<0.9", "accuracy<", "accuracy<abc", "accuracy<NaN", "a=1", "a:"} {
		_, err := run.ParseFailOn(in)
		assert.Error(t, err, "%q", in)
	}
}

func TestBaselineSpec_SignMustMatchWorseDirection(t *testing.T) {
	rules, err := run.ParseFailOnAll([]string{"accuracy:+0.05"})
	require.NoError(t, err)
	_, err = run.BaselineSpec(rules, nil)
	assert.Error(t, err, "accuracy is higher-is-better; worse is negative")

	rules, _ = run.ParseFailOnAll([]string{"latency_ms:-5"})
	_, err = run.BaselineSpec(rules, nil)
	assert.Error(t, err)

	rules, _ = run.ParseFailOnAll([]string{"latency_ms:+5", "accuracy:-0.1", "accuracy:-0.05"})
	spec, err := run.BaselineSpec(rules, nil)
	require.NoError(t, err)
	assert.Equal(t, 5.0, spec.Thresholds["latency_ms"])
	assert.Equal(t, 0.05, spec.Thresholds["accuracy"], "tightest slack wins")

	// --direction override flips what sign is legal.
	rules, _ = run.ParseFailOnAll([]string{"accuracy:+1"})
	_, err = run.BaselineSpec(rules, map[string]run.Direction{"accuracy": run.DirectionMin})
	assert.NoError(t, err)
}

func TestBaselineSpec_NoneIsNil(t *testing.T) {
	rules, _ := run.ParseFailOnAll([]string{"a<1"})
	spec, err := run.BaselineSpec(rules, nil)
	require.NoError(t, err)
	assert.Nil(t, spec)
}

func fo(name string, m map[string]float64) run.CandidateResult {
	return run.CandidateResult{Name: name, Metrics: m}
}

func TestGateAbsolute(t *testing.T) {
	r := &run.Run{RunID: "r", Candidates: []run.CandidateResult{
		fo("good", map[string]float64{"accuracy": 0.95, "latency_ms": 100}),
		fo("bad", map[string]float64{"accuracy": 0.8, "latency_ms": 100}),
	}}
	rules, _ := run.ParseFailOnAll([]string{"accuracy<0.9", "latency_ms>500"})
	res := run.GateAbsolute(r, rules)
	assert.False(t, res.Pass)
	var failed []string
	for _, c := range res.Checks {
		if c.Regression {
			failed = append(failed, c.Candidate+"/"+c.Metric)
		}
	}
	assert.Equal(t, []string{"bad/accuracy"}, failed)

	rules, _ = run.ParseFailOnAll([]string{"accuracy<0.5"})
	assert.True(t, run.GateAbsolute(r, rules).Pass)
}

func TestGateAbsolute_BoundaryAndMissing(t *testing.T) {
	r := &run.Run{Candidates: []run.CandidateResult{fo("c", map[string]float64{"a": 0.9})}}
	lt, _ := run.ParseFailOnAll([]string{"a<0.9"})
	le, _ := run.ParseFailOnAll([]string{"a<=0.9"})
	assert.True(t, run.GateAbsolute(r, lt).Pass, "< is strict")
	assert.False(t, run.GateAbsolute(r, le).Pass, "<= trips on equality")
	miss, _ := run.ParseFailOnAll([]string{"zz<1"})
	assert.False(t, run.GateAbsolute(r, miss).Pass, "missing metric must not pass")
}
