package e2e_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// benRes is one ben invocation's outcome.
type benRes struct {
	stdout, stderr string
	code           int
}

func (r benRes) all() string { return r.stdout + r.stderr }

func runBen(t *testing.T, ben, dataDir string, args ...string) benRes {
	t.Helper()
	cmd := exec.Command(ben, args...)
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+dataDir)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	res := benRes{stdout: so.String(), stderr: se.String()}
	if err != nil {
		var ee *exec.ExitError
		require.ErrorAs(t, err, &ee, "ben failed to start: %v", err)
		res.code = ee.ExitCode()
	}
	return res
}

// gateRun runs an inline `ben run` printing out via printf, json format.
func gateRun(t *testing.T, ben, dataDir, out string, extra ...string) benRes {
	t.Helper()
	args := []string{
		"run", "--task", "gate", "--candidates", "c=cli=printf " + out,
		"--metric", "output_size,exit_code", "--format", "json",
	}
	return runBen(t, ben, dataDir, append(args, extra...)...)
}

func runIDOf(t *testing.T, r benRes) string {
	t.Helper()
	i := strings.Index(r.stdout, "{\n")
	require.GreaterOrEqual(t, i, 0, r.stdout)
	var doc struct {
		RunID string `json:"run_id"`
	}
	require.NoError(t, json.NewDecoder(strings.NewReader(r.stdout[i:])).Decode(&doc))
	require.NotEmpty(t, doc.RunID)
	return doc.RunID
}

func listedRuns(t *testing.T, ben, dataDir string) int {
	t.Helper()
	r := runBen(t, ben, dataDir, "list", "--format", "json")
	require.Equal(t, 0, r.code, r.all())
	var doc struct {
		Data []json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(r.stdout), &doc))
	return len(doc.Data)
}

func TestRunFailOn_AbsolutePassAndFail(t *testing.T) {
	ben, dir := buildBen(t), t.TempDir()

	pass := gateRun(t, ben, dir, "aaaaaaaaaa", "--fail-on", "output_size<5")
	assert.Equal(t, 0, pass.code, pass.all())
	assert.Contains(t, pass.stderr, "PASS")

	fail := gateRun(t, ben, dir, "aaaaaaaaaa", "--fail-on", "output_size<20")
	assert.Equal(t, 4, fail.code, "exit status = envelope exit_code")
	assert.Contains(t, fail.all(), "BEN_REGRESSION")
	assert.Contains(t, fail.all(), `"exit_code": 4`)
	assert.Contains(t, fail.all(), `candidate \"c\"`)
	assert.Contains(t, fail.all(), "output_size")
}

func TestRunFailOn_MultipleExpressions(t *testing.T) {
	ben, dir := buildBen(t), t.TempDir()

	// Band: size must be in [5, 20]; 10 passes both.
	ok := gateRun(t, ben, dir, "aaaaaaaaaa", "--fail-on", "output_size<5", "--fail-on", "output_size>20")
	assert.Equal(t, 0, ok.code, ok.all())

	// Second expression trips.
	bad := gateRun(t, ben, dir, "aaaaaaaaaa", "--fail-on", "output_size<5", "--fail-on", "exit_code!=0", "--fail-on", "output_size>=10")
	assert.Equal(t, 4, bad.code)
	assert.Contains(t, bad.all(), "BEN_REGRESSION")
	assert.Contains(t, bad.all(), "output_size>=10")
}

func TestRunFailOn_BaselineRelative(t *testing.T) {
	ben, dir := buildBen(t), t.TempDir()
	base := runIDOf(t, gateRun(t, ben, dir, "aaaaaaaaaa")) // output_size 10 (higher is better)

	// 10 -> 7 is -3: within slack 5.
	ok := gateRun(t, ben, dir, "aaaaaaa", "--baseline", base, "--fail-on", "output_size:-5")
	assert.Equal(t, 0, ok.code, ok.all())

	// 10 -> 7 is -3: beyond slack 2.
	bad := gateRun(t, ben, dir, "aaaaaaa", "--baseline", base, "--fail-on", "output_size:-2")
	assert.Equal(t, 4, bad.code)
	assert.Contains(t, bad.all(), "BEN_REGRESSION")
	assert.Contains(t, bad.all(), `candidate \"c\"`)

	// --direction min: growth is the regression; 10 -> 7 improves.
	imp := gateRun(t, ben, dir, "aaaaaaa", "--baseline", base, "--fail-on", "output_size:+0", "--direction", "output_size=min")
	assert.Equal(t, 0, imp.code, imp.all())
}

func TestRunFailOn_AbsoluteAndRelativeMixed(t *testing.T) {
	ben, dir := buildBen(t), t.TempDir()
	base := runIDOf(t, gateRun(t, ben, dir, "aaaaaaaaaa"))
	r := gateRun(t, ben, dir, "aaaaaaaaaa", "--baseline", base,
		"--fail-on", "output_size:-1", "--fail-on", "output_size<11")
	assert.Equal(t, 4, r.code, "absolute rule trips though relative passes")
	assert.Contains(t, r.all(), "output_size<11")
}

func TestRunFailOn_UsageErrors(t *testing.T) {
	ben, dir := buildBen(t), t.TempDir()
	for name, args := range map[string][]string{
		"bad expression":         {"--fail-on", "nonsense"},
		"bad number":             {"--fail-on", "output_size<abc"},
		"unknown metric":         {"--fail-on", "accuracy<0.9"},
		"relative w/o baseline":  {"--fail-on", "output_size:-1"},
		"baseline w/o relative":  {"--baseline", "x", "--fail-on", "output_size<1"},
		"baseline alone":         {"--baseline", "x"},
		"direction w/o relative": {"--direction", "output_size=min", "--fail-on", "output_size<1"},
		"sign vs direction":      {"--baseline", "x", "--fail-on", "output_size:+1"},
	} {
		r := gateRun(t, ben, dir, "a", args...)
		assert.Equal(t, 2, r.code, name)
		assert.Contains(t, r.all(), `"exit_code": 2`, "%s: %s", name, r.all())
	}
	assert.Equal(t, 0, listedRuns(t, ben, dir), "usage errors run nothing")
}

func TestRunFailOn_MissingBaselineIsNoRun(t *testing.T) {
	ben, dir := buildBen(t), t.TempDir()
	r := gateRun(t, ben, dir, "a", "--baseline", "nope", "--fail-on", "output_size:-1")
	assert.Equal(t, 3, r.code)
	assert.Contains(t, r.all(), "BEN_NO_RUN")
	assert.Equal(t, 0, listedRuns(t, ben, dir), "fails before running")
}

func TestRunFailOn_PersistedWhenGateFails(t *testing.T) {
	ben, dir := buildBen(t), t.TempDir()
	r := gateRun(t, ben, dir, "aaaaaaaaaa", "--fail-on", "output_size<20")
	require.Equal(t, 4, r.code)
	assert.Equal(t, 1, listedRuns(t, ben, dir), "failing run keeps its record")
	// The report reached stdout before the gate decided.
	assert.NotEmpty(t, runIDOf(t, r))
}

func TestRunFailOn_DryRunValidatesWithoutEvaluating(t *testing.T) {
	ben, dir := buildBen(t), t.TempDir()
	// Would fail the gate if evaluated; dry-run must exit 0 and persist nothing.
	ok := runBen(t, ben, dir, "run", "--dry-run", "--task", "t", "--candidates", "c=cli=true",
		"--metric", "exit_code", "--fail-on", "exit_code<1", "--format", "json")
	assert.Equal(t, 0, ok.code, ok.all())
	assert.Contains(t, ok.stdout, "fail_on")
	assert.Equal(t, 0, listedRuns(t, ben, dir))

	for _, bad := range [][]string{
		{"--fail-on", "nonsense"},
		{"--fail-on", "accuracy<0.9"},
		{"--fail-on", "exit_code:-1"},
	} {
		args := append([]string{"run", "--dry-run", "--task", "t", "--candidates", "c=cli=true", "--metric", "exit_code"}, bad...)
		r := runBen(t, ben, dir, args...)
		assert.Equal(t, 2, r.code, "%v", bad)
	}
}

func TestCompare_BaselineFlagEquivalentToPositional(t *testing.T) {
	ben, dir := buildBen(t), t.TempDir()
	a := runIDOf(t, gateRun(t, ben, dir, "aaaaaaaaaa"))
	b := runIDOf(t, gateRun(t, ben, dir, "aaaaa"))

	pos := runBen(t, ben, dir, "compare", a, b, "--format", "json")
	flg := runBen(t, ben, dir, "compare", "--baseline", a, b, "--format", "json")
	require.Equal(t, 0, pos.code, pos.all())
	require.Equal(t, 0, flg.code, flg.all())
	assert.Equal(t, pos.stdout, flg.stdout)

	// Gate semantics carry over: 10 -> 5 regresses with slack 2.
	g := runBen(t, ben, dir, "compare", "--baseline", a, b, "--fail-on-regression",
		"--threshold", "output_size=2", "--format", "json")
	assert.Equal(t, 4, g.code)
	assert.Contains(t, g.all(), "BEN_REGRESSION")
}

func TestCompare_BaselineConflictsWithTwoPositionals(t *testing.T) {
	ben, dir := buildBen(t), t.TempDir()
	r := runBen(t, ben, dir, "compare", "--baseline", "a", "b", "c", "--format", "json")
	assert.NotEqual(t, 0, r.code)
	assert.Contains(t, r.all(), `"code": "USAGE"`)
	assert.Contains(t, r.all(), "--baseline takes the place of")

	one := runBen(t, ben, dir, "compare", "only", "--format", "json")
	assert.NotEqual(t, 0, one.code)
	assert.Contains(t, one.all(), `"code": "USAGE"`)
	assert.Contains(t, one.all(), "--baseline")
}
