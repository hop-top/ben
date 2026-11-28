package unit_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/bench"
	"hop.top/ben/internal/scorer"
	"hop.top/ben/internal/spec"
)

func runEvaJSON(t *testing.T, body string) *adapter.Result {
	t.Helper()
	path := fakeEva(t, "cat <<'EOF'\n"+body+"\nEOF\nexit 0")
	defer withPath(t, path)()
	r, err := adapter.NewEva().Run(context.Background(),
		spec.Candidate{Name: "x", Adapter: "eva", Cmd: "ds.yaml"}, nil)
	require.NoError(t, err)
	return r
}

const evaTwoCategories = `{"accuracy":0.5,"categories":{` +
	`"coding":{"passed":3,"total":4},` +
	`"Long Context":{"passed":1,"total":4}}}`

func TestEvaCategories_MetricsExposed(t *testing.T) {
	r := runEvaJSON(t, evaTwoCategories)
	pm, ok := r.Metadata["plugin_metrics"].(map[string]float64)
	require.True(t, ok)
	assert.InDelta(t, 0.5, pm["accuracy"], 1e-9)
	assert.InDelta(t, 0.75, pm["accuracy.coding"], 1e-9)
	assert.InDelta(t, 0.25, pm["accuracy.long_context"], 1e-9)
	assert.Len(t, pm, 3)
}

func TestEvaCategories_SuiteMetricsListGetsIt(t *testing.T) {
	path := fakeEva(t, "cat <<'EOF'\n"+evaTwoCategories+"\nEOF\nexit 0")
	defer withPath(t, path)()
	out := bench.Measure(context.Background(), adapter.NewEva(),
		spec.Candidate{Name: "x", Adapter: "eva", Cmd: "ds.yaml"}, nil,
		[]string{"accuracy.coding"}, bench.Options{})
	require.NoError(t, out.Err)
	assert.InDelta(t, 0.75, out.Metrics["accuracy.coding"], 1e-9)
}

func TestEvaCategories_SingleScorerRanksByCategory(t *testing.T) {
	s, err := scorer.Parse("single:accuracy.coding", nil)
	require.NoError(t, err)
	name, ok := scorer.SingleMetric("single:accuracy.coding:asc")
	require.True(t, ok)
	assert.Equal(t, "accuracy.coding", name)
	out := s.Score([]scorer.CandidateResult{
		{Name: "lo", Metrics: map[string]float64{"accuracy.coding": 0.25}},
		{Name: "hi", Metrics: map[string]float64{"accuracy.coding": 0.75}},
	})
	assert.Equal(t, "hi", out[0].Name)
	assert.Equal(t, 1, out[0].Rank)
}

func TestEvaCategories_ZeroTotalSkipped(t *testing.T) {
	r := runEvaJSON(t, `{"accuracy":0.5,"categories":{"a":{"passed":0,"total":0},"b":{"passed":1,"total":2}}}`)
	pm := r.Metadata["plugin_metrics"].(map[string]float64)
	assert.NotContains(t, pm, "accuracy.a")
	assert.InDelta(t, 0.5, pm["accuracy.b"], 1e-9)
}

func TestEvaCategories_AbsentEmptyMalformedUnchanged(t *testing.T) {
	cases := map[string]string{
		"absent":        `{"accuracy":0.5}`,
		"empty":         `{"accuracy":0.5,"categories":{}}`,
		"null":          `{"accuracy":0.5,"categories":null}`,
		"wrong type":    `{"accuracy":0.5,"categories":"nope"}`,
		"list":          `{"accuracy":0.5,"categories":[1,2]}`,
		"bad entry":     `{"accuracy":0.5,"categories":{"a":"x"}}`,
		"string counts": `{"accuracy":0.5,"categories":{"a":{"passed":"1","total":"2"}}}`,
		"negative":      `{"accuracy":0.5,"categories":{"a":{"passed":-1,"total":2}}}`,
		"passed>total":  `{"accuracy":0.5,"categories":{"a":{"passed":3,"total":2}}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			r := runEvaJSON(t, body)
			assert.Equal(t, 0, r.ExitCode)
			assert.InDelta(t, 0.5, r.Metadata["accuracy"], 1e-9)
			pm := r.Metadata["plugin_metrics"].(map[string]float64)
			assert.Equal(t, map[string]float64{"accuracy": 0.5}, pm)
		})
	}
}
