package unit_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Four scored cases, two with two evaluators (6 results). Case level: 2 of 4
// passed (0.5). Result level: 4 of 6 passed (0.667), the old wrong figure.
const evaMultiEvaluator = `{"run_id":"r","results":[` +
	`{"test_id":"a","evaluator":"e1","passed":true},` +
	`{"test_id":"b","evaluator":"e1","passed":true},` +
	`{"test_id":"b","evaluator":"e2","passed":true},` +
	`{"test_id":"c","evaluator":"e1","passed":true},` +
	`{"test_id":"c","evaluator":"e2","passed":false},` +
	`{"test_id":"d","evaluator":"e1","passed":false}],` +
	`"cases":[` +
	`{"test_id":"a","category":"x","scored":true,"passed":true,"attempts":1,"passed_attempts":1},` +
	`{"test_id":"b","category":"x","scored":true,"passed":true,"attempts":1,"passed_attempts":1},` +
	`{"test_id":"c","category":"y","scored":true,"passed":false,"attempts":1,"passed_attempts":0},` +
	`{"test_id":"d","category":"y","scored":true,"passed":false,"attempts":1,"passed_attempts":0}],` +
	`"categories":{"x":{"passed":2,"total":2},"y":{"passed":0,"total":2}}}`

func evaAccuracy(t *testing.T, body string) float64 {
	t.Helper()
	r := runEvaJSON(t, body)
	acc, ok := r.Metadata["accuracy"].(float64)
	require.True(t, ok)
	pm := r.Metadata["plugin_metrics"].(map[string]float64)
	assert.InDelta(t, acc, pm["accuracy"], 1e-12)
	return acc
}

func TestEvaCaseAccuracy_MultiEvaluatorCountsCases(t *testing.T) {
	assert.InDelta(t, 0.5, evaAccuracy(t, evaMultiEvaluator), 1e-9,
		"2 of 4 cases passed; 4 of 6 evaluator results is the wrong figure")
}

func TestEvaCaseAccuracy_EqualsWeightedCategories(t *testing.T) {
	r := runEvaJSON(t, evaMultiEvaluator)
	pm := r.Metadata["plugin_metrics"].(map[string]float64)
	// weights are the category totals (2 and 2).
	weighted := (pm["accuracy.x"]*2 + pm["accuracy.y"]*2) / 4
	assert.InDelta(t, weighted, pm["accuracy"], 1e-9)
}

func TestEvaCaseAccuracy_SingleEvaluatorUnchanged(t *testing.T) {
	body := `{"results":[{"passed":true},{"passed":true},{"passed":false},{"passed":true}],` +
		`"cases":[{"test_id":"a","scored":true,"passed":true},{"test_id":"b","scored":true,"passed":true},` +
		`{"test_id":"c","scored":true,"passed":false},{"test_id":"d","scored":true,"passed":true}]}`
	assert.InDelta(t, 0.75, evaAccuracy(t, body), 1e-9)
}

func TestEvaCaseAccuracy_UnscoredCasesExcluded(t *testing.T) {
	body := `{"cases":[` +
		`{"test_id":"a","scored":true,"passed":true},` +
		`{"test_id":"b","scored":false,"passed":false},` +
		`{"test_id":"c","scored":false,"passed":false},` +
		`{"test_id":"d","scored":true,"passed":false}]}`
	assert.InDelta(t, 0.5, evaAccuracy(t, body), 1e-9, "1 of 2 scored cases")
}

func TestEvaCaseAccuracy_CategoriesOnlyFallback(t *testing.T) {
	body := `{"categories":{"x":{"passed":3,"total":4},"y":{"passed":1,"total":4}}}`
	assert.InDelta(t, 0.5, evaAccuracy(t, body), 1e-9, "4 of 8 over all categories")
}

func TestEvaCaseAccuracy_CasesBeatCategoriesAndResults(t *testing.T) {
	body := `{"results":[{"passed":true},{"passed":true}],` +
		`"categories":{"x":{"passed":2,"total":2}},` +
		`"cases":[{"test_id":"a","scored":true,"passed":true},{"test_id":"b","scored":true,"passed":false}]}`
	assert.InDelta(t, 0.5, evaAccuracy(t, body), 1e-9)
}

func TestEvaCaseAccuracy_ResultsOnlyLegacyUnchanged(t *testing.T) {
	body := `{"results":[{"passed":true},{"passed":true},{"passed":false}]}`
	assert.InDelta(t, 2.0/3.0, evaAccuracy(t, body), 1e-9)
}

func TestEvaCaseAccuracy_ExplicitAccuracyWins(t *testing.T) {
	body := `{"accuracy":0.9,"cases":[{"test_id":"a","scored":true,"passed":false}],` +
		`"categories":{"x":{"passed":0,"total":1}},"results":[{"passed":false}]}`
	assert.InDelta(t, 0.9, evaAccuracy(t, body), 1e-9)
}

func TestEvaCaseAccuracy_NoScoredCasesFallsThrough(t *testing.T) {
	body := `{"cases":[{"test_id":"a","scored":false,"passed":false}],` +
		`"results":[{"passed":true},{"passed":false}]}`
	assert.InDelta(t, 0.5, evaAccuracy(t, body), 1e-9, "falls back to results[]")
}
