package e2e_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSkipEva: skipped.yaml completes after skipping two categories at the
// preflight gate; clean.yaml runs everything.
const fakeSkipEva = `#!/bin/sh
ds=""
while [ $# -gt 0 ]; do
  case "$1" in --dataset) ds="$2"; shift;; esac
  shift
done
case "$ds" in
  skipped.yaml)
    echo '{"run_id":"r","passed":false,"cases":[{"scored":true,"passed":true},{"scored":true,"passed":false}],"categories":{"core":{"passed":1,"total":2}},"stopped_early":false,"stop_reason":null,"skipped_categories":["tools","rag"],"not_run":5}'
    exit 1;;
  *)
    echo '{"run_id":"r","passed":false,"cases":[{"scored":true,"passed":true},{"scored":true,"passed":false}],"categories":{"core":{"passed":1,"total":2}}}'
    exit 1;;
esac
`

func skipEva(t *testing.T) (ben, data string) {
	t.Helper()
	ben, dir := sharedBen(t), t.TempDir()
	bin := filepath.Join(dir, "bin")
	require.NoError(t, os.MkdirAll(bin, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "eva"), []byte(fakeSkipEva), 0o755))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return ben, filepath.Join(dir, "data")
}

func skipArgs(extra ...string) []string {
	return append([]string{"run", "--task", "skip",
		"--candidates", "clean=eva=clean.yaml,gap=eva=skipped.yaml",
		"--metric", "accuracy", "--scorer", "single:accuracy"}, extra...)
}

func TestRunEvaSkipped_FieldWarnAndStillScored(t *testing.T) {
	ben, data := skipEva(t)
	res := runBen(t, ben, data, skipArgs("--format", "json")...)
	require.Equal(t, 0, res.code, res.all())
	cands, _ := stopCands(t, res)
	gap, clean := cands["gap"], cands["clean"]

	assert.Equal(t, []any{"tools", "rag"}, gap["skipped_categories"])
	assert.InDelta(t, 0.5, gap["metrics"].(map[string]any)["accuracy"], 1e-9, "still scored")
	assert.NotContains(t, gap, "stopped_early")
	assert.NotContains(t, clean, "skipped_categories")

	assert.Contains(t, res.stderr, `candidate "gap": eva skipped categories not requested: tools, rag`)
	assert.NotContains(t, res.stderr, `candidate "clean"`)
}

func TestRunEvaSkipped_QuietSuppressesWarning(t *testing.T) {
	ben, data := skipEva(t)
	res := runBen(t, ben, data, skipArgs("--format", "json", "--quiet")...)
	assert.NotContains(t, res.stderr, "skipped categories")
	cands, _ := stopCands(t, res)
	assert.Equal(t, []any{"tools", "rag"}, cands["gap"]["skipped_categories"], "field persists under --quiet")
}

func TestRunEvaSkipped_TableNoteAndPersisted(t *testing.T) {
	ben, data := skipEva(t)
	res := runBen(t, ben, data, skipArgs("--quiet")...)
	require.Equal(t, 0, res.code, res.all())
	assert.Contains(t, res.stdout, "skipped categories not requested: tools, rag")

	run := runBen(t, ben, data, skipArgs("--format", "json", "--quiet")...)
	show := runBen(t, ben, data, "show", runIDOf(t, run), "--format", "json")
	assert.Contains(t, show.stdout, `"skipped_categories"`)
}
