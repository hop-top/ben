package unit_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/spec"
)

const stoppedJSON = `{"run_id":"r","passed":false,"cases":[{"scored":true,"passed":true}],` +
	`"categories":{"core":{"passed":1,"total":1}},"stopped_early":true,` +
	`"stop_reason":"preflight_ratio","skipped_categories":[],"not_run":9,"not_run_by_category":{"core":9}}`

func runEvaScript(t *testing.T, script string) *adapter.Result {
	t.Helper()
	defer withPath(t, fakeEva(t, script))()
	r, err := adapter.NewEva().Run(context.Background(),
		spec.Candidate{Name: "x", Adapter: "eva", Cmd: "ds.yaml"}, nil)
	require.NoError(t, err)
	return r
}

// A run eva stopped early holds a partial score: no accuracy, no plugin
// metrics, stop info in metadata, still not an adapter error.
func TestEva_StoppedEarlyNotScored(t *testing.T) {
	r := runEvaScript(t, `echo '`+stoppedJSON+`'; exit 4`)
	assert.Equal(t, 4, r.ExitCode)
	assert.NotContains(t, r.Metadata, "accuracy")
	assert.NotContains(t, r.Metadata, "plugin_metrics")
	assert.NotContains(t, r.Metadata, "plugin_metric_accuracy")
	assert.Equal(t, true, r.Metadata["stopped_early"])
	assert.Equal(t, "preflight_ratio", r.Metadata["stop_reason"])
	assert.Equal(t, 9, r.Metadata["not_run"])
}

// Exit 4 is eva's stopped-early code even when the JSON is unreadable.
func TestEva_Exit4WithoutJSONIsStoppedEarly(t *testing.T) {
	r := runEvaScript(t, `echo "accuracy: 0.9"; exit 4`)
	assert.Equal(t, true, r.Metadata["stopped_early"])
	assert.NotContains(t, r.Metadata, "accuracy")
	assert.NotContains(t, r.Metadata, "plugin_metrics")
}

// A gated run that completed (stopped_early false) scores as before.
func TestEva_GatedCompleteRunUnchanged(t *testing.T) {
	r := runEvaScript(t, `echo '{"cases":[{"scored":true,"passed":true},{"scored":true,"passed":false}],`+
		`"categories":{"core":{"passed":1,"total":2}},"stopped_early":false,"stop_reason":null,"not_run":0}'; exit 1`)
	assert.Equal(t, 1, r.ExitCode)
	assert.InDelta(t, 0.5, r.Metadata["accuracy"], 1e-9)
	pm, ok := r.Metadata["plugin_metrics"].(map[string]float64)
	require.True(t, ok)
	assert.InDelta(t, 0.5, pm["accuracy.core"], 1e-9)
	assert.NotContains(t, r.Metadata, "stopped_early")
}

// Any other non-zero exit stays an unmarked observation, as before.
func TestEva_OtherExitNotStoppedEarly(t *testing.T) {
	r := runEvaScript(t, `echo "boom"; exit 3`)
	assert.Equal(t, 3, r.ExitCode)
	assert.NotContains(t, r.Metadata, "stopped_early")
}
