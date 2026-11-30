package e2e_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeStopEva answers by dataset name: full.yaml completes at 0.5 accuracy,
// stopped.yaml stops early (exit 4) after one passing case, which on its own
// would read as 100%.
const fakeStopEva = `#!/bin/sh
ds=""
while [ $# -gt 0 ]; do
  case "$1" in --dataset) ds="$2"; shift;; esac
  shift
done
case "$ds" in
  stopped.yaml)
    echo '{"run_id":"r","passed":false,"cases":[{"scored":true,"passed":true}],"categories":{"core":{"passed":1,"total":1}},"stopped_early":true,"stop_reason":"preflight_ratio","skipped_categories":[],"not_run":9,"not_run_by_category":{"core":9}}'
    exit 4;;
  *)
    echo '{"run_id":"r","passed":false,"cases":[{"scored":true,"passed":true},{"scored":true,"passed":false}],"categories":{"core":{"passed":1,"total":2}}}'
    exit 1;;
esac
`

func stopEva(t *testing.T) (ben, data string) {
	t.Helper()
	ben, dir := sharedBen(t), t.TempDir()
	bin := filepath.Join(dir, "bin")
	require.NoError(t, os.MkdirAll(bin, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "eva"), []byte(fakeStopEva), 0o755))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return ben, filepath.Join(dir, "data")
}

func stopArgs(extra ...string) []string {
	return append([]string{"run", "--task", "stop",
		"--candidates", "full=eva=full.yaml,cut=eva=stopped.yaml",
		"--metric", "accuracy", "--scorer", "single:accuracy"}, extra...)
}

// stopCands decodes the run JSON into raw per-candidate objects.
func stopCands(t *testing.T, r benRes) (map[string]map[string]any, map[string]any) {
	t.Helper()
	i := strings.Index(r.stdout, "{\n")
	require.GreaterOrEqual(t, i, 0, r.all())
	var doc map[string]any
	require.NoError(t, json.NewDecoder(strings.NewReader(r.stdout[i:])).Decode(&doc))
	out := map[string]map[string]any{}
	for _, c := range doc["candidates"].([]any) {
		m := c.(map[string]any)
		out[m["name"].(string)] = m
	}
	return out, doc
}

func TestRunEvaStoppedEarly_NotScoredRankedLastOthersUnaffected(t *testing.T) {
	ben, data := stopEva(t)
	res := runBen(t, ben, data, stopArgs("--format", "json")...)
	require.Equal(t, 0, res.code, res.all())
	cands, doc := stopCands(t, res)
	require.Len(t, cands, 2)
	full, cut := cands["full"], cands["cut"]

	assert.InDelta(t, 0.5, full["metrics"].(map[string]any)["accuracy"], 1e-9)
	assert.EqualValues(t, 1, full["rank"])
	assert.Equal(t, "full", doc["winner"])
	// Omitempty: a complete candidate carries none of the stop fields.
	for _, k := range []string{"stopped_early", "stop_reason", "not_run"} {
		assert.NotContains(t, full, k)
	}

	assert.NotContains(t, cut["metrics"], "accuracy")
	assert.NotContains(t, cut["metrics"], "accuracy.core")
	assert.EqualValues(t, 2, cut["rank"], "stopped candidate ranks last")
	assert.Equal(t, true, cut["stopped_early"])
	assert.Equal(t, "preflight_ratio", cut["stop_reason"])
	assert.EqualValues(t, 9, cut["not_run"])
}

func TestRunEvaStoppedEarly_WarnsOnStderrUnlessQuiet(t *testing.T) {
	ben, data := stopEva(t)
	loud := runBen(t, ben, data, stopArgs("--format", "json")...)
	assert.Contains(t, loud.stderr, `"cut"`)
	assert.Contains(t, loud.stderr, "stopped early")
	assert.Contains(t, loud.stderr, "preflight_ratio")
	assert.Contains(t, loud.stderr, "9 cases not run")

	quiet := runBen(t, ben, data, stopArgs("--format", "json", "--quiet")...)
	assert.NotContains(t, quiet.stderr, "stopped early")
}

func TestRunEvaStoppedEarly_TableShowsStop(t *testing.T) {
	ben, data := stopEva(t)
	res := runBen(t, ben, data, stopArgs("--quiet")...)
	require.Equal(t, 0, res.code, res.all())
	assert.Contains(t, res.stdout, "stopped early")
}

func TestRunEvaStoppedEarly_GateOnAccuracyFails(t *testing.T) {
	ben, data := stopEva(t)
	// full (0.5) clears accuracy<0.4 not firing; cut has no accuracy and must fail.
	res := runBen(t, ben, data, stopArgs("--format", "json", "--fail-on", "accuracy<0.4")...)
	assert.Equal(t, 1, res.code, res.all())
	assert.Contains(t, res.all(), "BEN_REGRESSION")
	assert.Contains(t, res.all(), `candidate \"cut\"`)
	assert.Contains(t, res.all(), "missing")
	assert.Equal(t, 1, listedRuns(t, ben, data), "run still persisted")
}

func TestRunEvaStoppedEarly_PersistedInStore(t *testing.T) {
	ben, data := stopEva(t)
	run := runBen(t, ben, data, stopArgs("--format", "json")...)
	show := runBen(t, ben, data, "show", runIDOf(t, run), "--format", "json")
	require.Equal(t, 0, show.code, show.all())
	assert.Contains(t, show.stdout, `"stopped_early": true`)
	assert.Contains(t, show.stdout, `"stop_reason": "preflight_ratio"`)
}
