package unit_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const skippedJSON = `{"cases":[{"scored":true,"passed":true},{"scored":true,"passed":false}],` +
	`"categories":{"core":{"passed":1,"total":2}},"stopped_early":false,"stop_reason":null,` +
	`"skipped_categories":["tools","rag"],"not_run":5}`

// Categories eva skipped after preflight are surfaced in metadata; the run
// is complete for what ran, so it is still scored.
func TestEva_SkippedCategoriesSurfacedAndStillScored(t *testing.T) {
	r := runEvaScript(t, `echo '`+skippedJSON+`'; exit 1`)
	assert.Equal(t, []string{"tools", "rag"}, r.Metadata["skipped_categories"])
	assert.InDelta(t, 0.5, r.Metadata["accuracy"], 1e-9)
	assert.NotContains(t, r.Metadata, "stopped_early")
}

// Empty or absent skipped_categories adds nothing.
func TestEva_NoSkippedCategoriesNoMetadata(t *testing.T) {
	r := runEvaScript(t, `echo '{"cases":[{"scored":true,"passed":true}],"skipped_categories":[]}'`)
	assert.NotContains(t, r.Metadata, "skipped_categories")
	r = runEvaScript(t, `echo '{"cases":[{"scored":true,"passed":true}]}'`)
	assert.NotContains(t, r.Metadata, "skipped_categories")
}
