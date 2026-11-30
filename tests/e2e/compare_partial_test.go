package e2e_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// partialSuite has three candidates; "bad" fails (exit_code 1) so a gate on
// exit_code regresses only when "bad" is part of the comparison.
func partialSuite(goodB, bad string) string {
	return `
name: partial-suite
version: 1
task:
  prompt: "echo test"
candidates:
  - name: alpha
    adapter: cli
    cmd: "true"
  - name: beta
    adapter: cli
    cmd: "` + goodB + `"
  - name: gamma
    adapter: cli
    cmd: "` + bad + `"
metrics:
  - exit_code
scorer:
  strategy: raw
`
}

// partialRun runs a suite (optionally filtered) into dataDir and returns the run id.
func partialRun(t *testing.T, ben, dataDir, body string, filter ...string) string {
	t.Helper()
	suite := filepath.Join(t.TempDir(), "suite.yaml")
	require.NoError(t, os.WriteFile(suite, []byte(body), 0o644))
	args := []string{"run", "--suite", suite, "--format", "json"}
	for _, f := range filter {
		args = append(args, "--candidate", f)
	}
	cmd := exec.Command(ben, args...)
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+dataDir)
	out, err := cmd.Output()
	require.NoError(t, err, "ben run failed: %s", out)
	var r map[string]any
	require.NoError(t, json.Unmarshal(out, &r))
	return r["run_id"].(string)
}

func partialCompare(t *testing.T, ben, dataDir string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := exec.Command(ben, append([]string{"compare"}, args...)...)
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+dataDir)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err = cmd.Run()
	return so.String(), se.String(), err
}

type partialDiff struct {
	Candidates []struct {
		Candidate string `json:"candidate"`
	} `json:"candidates"`
	FiltersDiffer *bool `json:"filters_differ"`
	Dropped       *struct {
		OnlyInA []string `json:"only_in_a"`
		OnlyInB []string `json:"only_in_b"`
	} `json:"dropped_candidates"`
	Gate *struct {
		Pass bool `json:"pass"`
	} `json:"gate"`
}

func gateArgs() []string {
	return []string{"--fail-on-regression", "--threshold", "exit_code=0", "--format", "json"}
}

func TestComparePartial_FullVsFiltered_IntersectionPasses(t *testing.T) {
	ben := buildBen(t)
	dd := t.TempDir()
	// A: all pass. B: gamma would regress but is filtered out of B.
	idA := partialRun(t, ben, dd, partialSuite("true", "true"))
	idB := partialRun(t, ben, dd, partialSuite("true", "false"), "alpha", "beta")

	so, se, err := partialCompare(t, ben, dd, append([]string{idA, idB}, gateArgs()...)...)
	require.NoError(t, err, "stdout=%s stderr=%s", so, se)

	var d partialDiff
	require.NoError(t, json.Unmarshal([]byte(so), &d))
	require.Len(t, d.Candidates, 2)
	assert.Equal(t, "alpha", d.Candidates[0].Candidate)
	assert.Equal(t, "beta", d.Candidates[1].Candidate)
	require.NotNil(t, d.Gate)
	assert.True(t, d.Gate.Pass)
	require.NotNil(t, d.FiltersDiffer)
	assert.True(t, *d.FiltersDiffer)
	require.NotNil(t, d.Dropped)
	assert.Equal(t, []string{"gamma"}, d.Dropped.OnlyInA)
	assert.Empty(t, d.Dropped.OnlyInB)
	assert.Contains(t, se, "gamma")
	assert.Contains(t, se, "only in")
}

func TestComparePartial_FullVsFiltered_GateFailsOnIntersection(t *testing.T) {
	ben := buildBen(t)
	dd := t.TempDir()
	idA := partialRun(t, ben, dd, partialSuite("true", "true"))
	idB := partialRun(t, ben, dd, partialSuite("false", "true"), "alpha", "beta")

	so, se, err := partialCompare(t, ben, dd, append([]string{idA, idB}, gateArgs()...)...)
	require.Error(t, err)
	assert.Contains(t, so+se, "BEN_REGRESSION")
	assert.Contains(t, so+se, "beta")
}

func TestComparePartial_QuietSuppressesWarningKeepsJSON(t *testing.T) {
	ben := buildBen(t)
	dd := t.TempDir()
	idA := partialRun(t, ben, dd, partialSuite("true", "true"))
	idB := partialRun(t, ben, dd, partialSuite("true", "true"), "alpha", "beta")

	so, se, err := partialCompare(t, ben, dd, idA, idB, "--quiet", "--format", "json")
	require.NoError(t, err)
	assert.NotContains(t, se, "gamma")
	var d partialDiff
	require.NoError(t, json.Unmarshal([]byte(so), &d))
	require.NotNil(t, d.Dropped)
	assert.Equal(t, []string{"gamma"}, d.Dropped.OnlyInA)
}

func TestComparePartial_DisjointFiltersError(t *testing.T) {
	ben := buildBen(t)
	dd := t.TempDir()
	idA := partialRun(t, ben, dd, partialSuite("true", "true"), "alpha")
	idB := partialRun(t, ben, dd, partialSuite("true", "true"), "beta")

	so, se, err := partialCompare(t, ben, dd, idA, idB, "--format", "json")
	require.Error(t, err)
	out := so + se
	assert.Contains(t, out, "BEN_NO_COMMON_CANDIDATES")
	assert.Contains(t, out, `"exit_code": 2`)
}

func TestComparePartial_IdenticalFilters_NoWarning(t *testing.T) {
	ben := buildBen(t)
	dd := t.TempDir()
	idA := partialRun(t, ben, dd, partialSuite("true", "true"), "alpha", "beta")
	idB := partialRun(t, ben, dd, partialSuite("true", "true"), "alpha", "beta")

	so, se, err := partialCompare(t, ben, dd, idA, idB, "--format", "json")
	require.NoError(t, err)
	assert.NotContains(t, se, "only in")
	assert.NotContains(t, so, "filters_differ")
	assert.NotContains(t, so, "dropped_candidates")
}

func TestComparePartial_FullVsFull_FieldsOmitted(t *testing.T) {
	ben := buildBen(t)
	dd := t.TempDir()
	idA := partialRun(t, ben, dd, partialSuite("true", "true"))
	idB := partialRun(t, ben, dd, partialSuite("true", "true"))

	so, se, err := partialCompare(t, ben, dd, idA, idB, "--format", "json")
	require.NoError(t, err)
	assert.Empty(t, se)
	assert.NotContains(t, so, "filters_differ")
	assert.NotContains(t, so, "dropped_candidates")
}

func TestComparePartial_StrictCandidatesRestoresFailure(t *testing.T) {
	ben := buildBen(t)
	dd := t.TempDir()
	idA := partialRun(t, ben, dd, partialSuite("true", "true"))
	idB := partialRun(t, ben, dd, partialSuite("true", "true"), "alpha", "beta")

	args := append([]string{idA, idB, "--strict-candidates"}, gateArgs()...)
	so, se, err := partialCompare(t, ben, dd, args...)
	require.Error(t, err)
	assert.Contains(t, so+se, "BEN_REGRESSION")
	assert.Contains(t, so+se, "absent")
}

func TestComparePartial_OnlyInB_Reported(t *testing.T) {
	ben := buildBen(t)
	dd := t.TempDir()
	idA := partialRun(t, ben, dd, partialSuite("true", "true"), "alpha")
	idB := partialRun(t, ben, dd, partialSuite("true", "true"), "alpha", "beta")

	so, _, err := partialCompare(t, ben, dd, idA, idB, "--format", "json")
	require.NoError(t, err)
	var d partialDiff
	require.NoError(t, json.Unmarshal([]byte(so), &d))
	require.NotNil(t, d.Dropped)
	assert.Equal(t, []string{"beta"}, d.Dropped.OnlyInB)
	assert.Empty(t, d.Dropped.OnlyInA)
}

func TestSpec_ListsStrictCandidatesFlag(t *testing.T) {
	ben := buildBen(t)
	out, err := exec.Command(ben, "spec", "--format", "json").Output()
	require.NoError(t, err)
	assert.Contains(t, string(out), "strict-candidates")
}
