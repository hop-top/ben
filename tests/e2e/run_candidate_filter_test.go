package e2e_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const candidateFilterSuite = `
name: filter-suite
version: 1
task:
  prompt: "echo test"
candidates:
  - name: alpha
    adapter: cli
    cmd: echo alpha
  - name: beta
    adapter: cli
    cmd: echo beta
  - name: gamma
    adapter: cli
    cmd: echo gamma
metrics:
  - latency_ms
scorer:
  strategy: raw
`

type filterResult struct {
	Winner     *string `json:"winner"`
	Candidates []struct {
		Name string `json:"name"`
		Rank *int   `json:"rank"`
	} `json:"candidates"`
	Metadata struct {
		CandidatesFilter []string `json:"candidates_filter"`
	} `json:"metadata"`
}

func runFilter(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	return runFilterSuite(t, candidateFilterSuite, args...)
}

func runFilterSuite(t *testing.T, body string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	ben := buildBen(t)
	suite := filepath.Join(t.TempDir(), "suite.yaml")
	require.NoError(t, os.WriteFile(suite, []byte(body), 0o644))
	full := append([]string{"run", "--format", "json"}, args...)
	for i, a := range full {
		if a == "@suite" {
			full[i] = suite
		}
	}
	cmd := exec.Command(ben, full...)
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+t.TempDir())
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err = cmd.Run()
	return so.String(), se.String(), err
}

func names(r filterResult) []string {
	out := []string{}
	for _, c := range r.Candidates {
		out = append(out, c.Name)
	}
	return out
}

func TestRunCandidate_One(t *testing.T) {
	ranked := strings.Replace(candidateFilterSuite, "strategy: raw", "strategy: single:latency_ms", 1)
	out, se, err := runFilterSuite(t, ranked, "--suite", "@suite", "--candidate", "beta")
	require.NoError(t, err, "stdout=%s stderr=%s", out, se)
	var r filterResult
	require.NoError(t, json.Unmarshal([]byte(out), &r))
	assert.Equal(t, []string{"beta"}, names(r))
	assert.Equal(t, []string{"beta"}, r.Metadata.CandidatesFilter)
	// Ranking applies to the subset only.
	require.NotNil(t, r.Winner)
	assert.Equal(t, "beta", *r.Winner)
	require.NotNil(t, r.Candidates[0].Rank)
	assert.Equal(t, 1, *r.Candidates[0].Rank)
}

func TestRunCandidate_ManyOrderPreserved(t *testing.T) {
	// Flag order, comma form and duplicates must not matter.
	out, se, err := runFilter(t, "--suite", "@suite",
		"--candidate", "gamma", "--candidate", "alpha,gamma")
	require.NoError(t, err, "stdout=%s stderr=%s", out, se)
	var r filterResult
	require.NoError(t, json.Unmarshal([]byte(out), &r))
	assert.Equal(t, []string{"alpha", "gamma"}, names(r), "suite order, deduped")
	assert.Equal(t, []string{"alpha", "gamma"}, r.Metadata.CandidatesFilter)
}

func TestRunCandidate_FullRunOmitsFilter(t *testing.T) {
	out, se, err := runFilter(t, "--suite", "@suite")
	require.NoError(t, err, "stdout=%s stderr=%s", out, se)
	var raw struct {
		Metadata map[string]any `json:"metadata"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &raw))
	assert.NotContains(t, raw.Metadata, "candidates_filter")
}

func TestRunCandidate_UnknownListsValid(t *testing.T) {
	out, se, err := runFilter(t, "--suite", "@suite", "--candidate", "alpha,nope")
	require.Error(t, err)
	combined := out + se
	assert.Contains(t, combined, "nope")
	assert.Contains(t, combined, "alpha, beta, gamma")
	assert.Contains(t, combined, `"exit_code": 2`, "usage error family")
}

func TestRunCandidate_ConflictsAndEmpty(t *testing.T) {
	cases := map[string][]string{
		"task":       {"--task", "x", "--candidate", "alpha"},
		"inline":     {"--candidates", "a=cli=true", "--candidate", "a"},
		"no suite":   {"--candidate", "alpha"},
		"empty":      {"--suite", "@suite", "--candidate", ""},
		"empty elem": {"--suite", "@suite", "--candidate", "alpha,,beta"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			out, se, err := runFilter(t, args...)
			require.Error(t, err)
			assert.Contains(t, out+se, `"exit_code": 2`, "usage error: %s", out+se)
		})
	}
}

func TestRunCandidate_DryRunHonorsFilter(t *testing.T) {
	out, se, err := runFilter(t, "--suite", "@suite", "--candidate", "gamma,alpha", "--dry-run")
	require.NoError(t, err, "stdout=%s stderr=%s", out, se)
	assert.Contains(t, out, "candidate/alpha")
	assert.Contains(t, out, "candidate/gamma")
	assert.NotContains(t, out, "candidate/beta")

	out, se, err = runFilter(t, "--suite", "@suite", "--candidate", "nope", "--dry-run")
	require.Error(t, err)
	assert.Contains(t, out+se, "alpha, beta, gamma")
}

func TestSpec_ListsCandidateFlag(t *testing.T) {
	ben := buildBen(t)
	out, err := exec.Command(ben, "spec", "--format", "json").CombinedOutput()
	require.NoError(t, err, "%s", out)
	assert.Contains(t, string(out), `"name": "candidate"`)
}
