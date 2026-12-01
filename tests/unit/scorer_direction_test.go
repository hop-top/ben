package unit_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/metrics"
	"hop.top/ben/internal/scorer"
)

func TestWeighted_LowerIsBetterMetricFastestWins(t *testing.T) {
	for _, m := range []string{"latency_ms", "cpu_ms", "cpu_user_ms", "cpu_sys_ms", "max_rss_kb", "cost_usd"} {
		t.Run(m, func(t *testing.T) {
			s, err := scorer.Parse("weighted", map[string]float64{m: 1})
			require.NoError(t, err)
			out := s.Score([]scorer.CandidateResult{
				{Name: "slow", Metrics: map[string]float64{m: 300}},
				{Name: "fast", Metrics: map[string]float64{m: 100}},
			})
			assert.Equal(t, "fast", out[0].Name)
			assert.Equal(t, 1, out[0].Rank)
			assert.Greater(t, out[0].Score, out[1].Score)
		})
	}
}

func TestWeighted_HigherIsBetterMetricHighestWins(t *testing.T) {
	s, err := scorer.Parse("weighted", map[string]float64{"quality_score": 1})
	require.NoError(t, err)
	out := s.Score([]scorer.CandidateResult{
		{Name: "bad", Metrics: map[string]float64{"quality_score": 0.1}},
		{Name: "good", Metrics: map[string]float64{"quality_score": 0.9}},
	})
	assert.Equal(t, "good", out[0].Name)
}

func TestSingle_HigherIsBetterMetricDescends(t *testing.T) {
	s, err := scorer.Parse("single:quality_score", nil)
	require.NoError(t, err)
	out := s.Score([]scorer.CandidateResult{
		{Name: "bad", Metrics: map[string]float64{"quality_score": 0.1}},
		{Name: "good", Metrics: map[string]float64{"quality_score": 0.9}},
	})
	assert.Equal(t, "good", out[0].Name)
}

func TestMetricDirection(t *testing.T) {
	for _, n := range []string{"latency_ms", "cpu_ms", "cpu_user_ms", "cpu_sys_ms", "max_rss_kb", "cost_usd", "tokens", "exit_code"} {
		assert.Equal(t, metrics.LowerIsBetter, metrics.DirectionOf(n), n)
	}
	for _, n := range []string{"quality_score", "accuracy", "no_such_metric"} {
		assert.Equal(t, metrics.HigherIsBetter, metrics.DirectionOf(n), n)
	}
	metrics.SetDirection("my_plugin_ms", metrics.LowerIsBetter)
	assert.Equal(t, metrics.LowerIsBetter, metrics.DirectionOf("my_plugin_ms"))
}

func TestSingleScorer_DescRanksHigherFirst(t *testing.T) {
	sc, err := scorer.Parse("single:accuracy:desc", nil)
	require.NoError(t, err)
	out := sc.Score([]scorer.CandidateResult{
		{Name: "low", Metrics: map[string]float64{"accuracy": 0.2}},
		{Name: "high", Metrics: map[string]float64{"accuracy": 0.9}},
	})
	byName := map[string]int{}
	for _, r := range out {
		byName[r.Name] = r.Rank
	}
	assert.Equal(t, 1, byName["high"], "desc: highest accuracy ranks first")
	assert.Equal(t, 2, byName["low"])
}

func TestSingleScorer_ExplicitAscMatchesDefault(t *testing.T) {
	def, err := scorer.Parse("single:latency_ms", nil)
	require.NoError(t, err)
	asc, err := scorer.Parse("single:latency_ms:asc", nil)
	require.NoError(t, err)
	in := []scorer.CandidateResult{
		{Name: "slow", Metrics: map[string]float64{"latency_ms": 90}},
		{Name: "fast", Metrics: map[string]float64{"latency_ms": 10}},
	}
	rankOf := func(rs []scorer.ScoredResult, name string) int {
		for _, r := range rs {
			if r.Name == name {
				return r.Rank
			}
		}
		return -1
	}
	assert.Equal(t, rankOf(def.Score(in), "fast"), rankOf(asc.Score(in), "fast"))
	assert.Equal(t, 1, rankOf(asc.Score(in), "fast"))
}

func TestParse_UnknownDirectionErrors(t *testing.T) {
	_, err := scorer.Parse("single:accuracy:sideways", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "sideways")
}

func TestSingleMetric(t *testing.T) {
	m, ok := scorer.SingleMetric("single:accuracy:desc")
	require.True(t, ok)
	assert.Equal(t, "accuracy", m)

	m, ok = scorer.SingleMetric("single:latency_ms")
	require.True(t, ok)
	assert.Equal(t, "latency_ms", m)

	_, ok = scorer.SingleMetric("weighted")
	assert.False(t, ok)
	_, ok = scorer.SingleMetric("raw")
	assert.False(t, ok)
}

func TestSingleScorer_ExplicitDirectionOverridesMetric(t *testing.T) {
	in := []scorer.CandidateResult{
		{Name: "fast", Metrics: map[string]float64{"latency_ms": 10}},
		{Name: "slow", Metrics: map[string]float64{"latency_ms": 90}},
	}
	sc, err := scorer.Parse("single:latency_ms:desc", nil)
	require.NoError(t, err)
	assert.Equal(t, "slow", sc.Score(in)[0].Name)
}

func TestWeighted_MissingMetricRanksLast(t *testing.T) {
	// "withheld" has the best value on the other metric (latency_ms, lower is
	// better) so reading its missing metric as 0 would let it win or tie.
	for _, missing := range []string{"quality_score", "latency_ms"} {
		t.Run(missing, func(t *testing.T) {
			s, err := scorer.Parse("weighted", map[string]float64{"quality_score": 1, "latency_ms": 1})
			require.NoError(t, err)
			withheld := map[string]float64{"quality_score": 1.0, "latency_ms": 10}
			delete(withheld, missing)
			out := s.Score([]scorer.CandidateResult{
				{Name: "withheld", Metrics: withheld},
				{Name: "a", Metrics: map[string]float64{"quality_score": 0.5, "latency_ms": 100}},
				{Name: "b", Metrics: map[string]float64{"quality_score": 0.6, "latency_ms": 300}},
			})
			assert.Equal(t, "withheld", out[2].Name)
			assert.Equal(t, 3, out[2].Rank)
			assert.Equal(t, []string{missing}, out[2].MissingMetrics)
			assert.Empty(t, out[0].MissingMetrics)
			assert.Empty(t, out[1].MissingMetrics)
		})
	}
}

func TestWeighted_CompleteScoresIgnoreIncomplete(t *testing.T) {
	s, err := scorer.Parse("weighted", map[string]float64{"quality_score": 1, "latency_ms": 1})
	require.NoError(t, err)
	base := []scorer.CandidateResult{
		{Name: "a", Metrics: map[string]float64{"quality_score": 0.4, "latency_ms": 100}},
		{Name: "b", Metrics: map[string]float64{"quality_score": 0.8, "latency_ms": 200}},
	}
	// q norm: a 0, b 1. latency (lower better): a 1, b 0. a = 0.5, b = 0.5 -> tie.
	// Distinguish with a third: c q=0.6 (norm .5), lat 100 (norm 1): c = 0.75.
	base = append(base, scorer.CandidateResult{Name: "c", Metrics: map[string]float64{"quality_score": 0.6, "latency_ms": 100}})
	// q range [0.4,0.8]: a 0, b 1, c .5; lat range [100,200]: a 1, b 0, c 1.
	want := map[string]float64{"a": 0.5, "b": 0.5, "c": 0.75}

	withheld := scorer.CandidateResult{Name: "w", Metrics: map[string]float64{"quality_score": 9}}
	for _, in := range [][]scorer.CandidateResult{base, append([]scorer.CandidateResult{withheld}, base...)} {
		out := s.Score(in)
		got := map[string]float64{}
		for _, r := range out {
			if len(r.MissingMetrics) == 0 {
				got[r.Name] = r.Score
			}
		}
		assert.InDelta(t, want["a"], got["a"], 1e-9)
		assert.InDelta(t, want["b"], got["b"], 1e-9)
		assert.InDelta(t, want["c"], got["c"], 1e-9)
		assert.Equal(t, "c", out[0].Name)
	}
}

func TestWeighted_AllIncompleteDeterministic(t *testing.T) {
	s, err := scorer.Parse("weighted", map[string]float64{"quality_score": 1, "latency_ms": 1})
	require.NoError(t, err)
	in := []scorer.CandidateResult{
		{Name: "x", Metrics: map[string]float64{"quality_score": 0.1}},
		{Name: "y", Metrics: map[string]float64{}},
		{Name: "z", Metrics: nil},
	}
	for range 3 {
		out := s.Score(in)
		require.Len(t, out, 3)
		for i, n := range []string{"x", "y", "z"} {
			assert.Equal(t, n, out[i].Name)
			assert.Equal(t, i+1, out[i].Rank)
			assert.Zero(t, out[i].Score)
		}
		assert.Equal(t, []string{"latency_ms"}, out[0].MissingMetrics)
		assert.Equal(t, []string{"latency_ms", "quality_score"}, out[1].MissingMetrics)
	}
}

func TestSingle_MissingUnchanged(t *testing.T) {
	s, err := scorer.Parse("single:quality_score", nil)
	require.NoError(t, err)
	out := s.Score([]scorer.CandidateResult{
		{Name: "none", Metrics: map[string]float64{}},
		{Name: "lo", Metrics: map[string]float64{"quality_score": 0.1}},
		{Name: "hi", Metrics: map[string]float64{"quality_score": 0.9}},
	})
	assert.Equal(t, "hi", out[0].Name)
	assert.Equal(t, "lo", out[1].Name)
	assert.Equal(t, "none", out[2].Name)
	assert.Equal(t, []string{"quality_score"}, out[2].MissingMetrics)
	assert.Empty(t, out[0].MissingMetrics)
}

func TestSingle_MissingMetricReported(t *testing.T) {
	s, err := scorer.Parse("single:max_rss_kb", nil)
	require.NoError(t, err)
	out := s.Score([]scorer.CandidateResult{
		{Name: "gap", Metrics: map[string]float64{"latency_ms": 1}},
		{Name: "ok", Metrics: map[string]float64{"max_rss_kb": 100}},
	})
	assert.Equal(t, "ok", out[0].Name)
	assert.Empty(t, out[0].MissingMetrics)
	assert.Equal(t, []string{"max_rss_kb"}, out[1].MissingMetrics)
}
