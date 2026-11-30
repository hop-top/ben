package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"hop.top/ben/internal/ghbench"
	"hop.top/ben/internal/spec"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestOptionsDefaults(t *testing.T) {
	opts, err := requestOptions(&adapterRequest{Action: "run", Input: map[string]any{}})
	require.NoError(t, err)

	assert.Equal(t, defaultRunClass, opts.RunClass)
	assert.Equal(t, defaultRepo, opts.Repo)
	assert.Equal(t, defaultKind, opts.Kind)
	assert.Equal(t, defaultPages, opts.Pages)
	assert.Equal(t, defaultRepeat, opts.Repeat)
}

func TestRequestOptionsInputAndCmdOverrides(t *testing.T) {
	opts, err := requestOptions(&adapterRequest{
		Candidate: candidate{Cmd: "--run-class repeat-n --repeat=7 --pages 2"},
		Input:     map[string]any{"repo": "cli/cli", "pages": "3", "kind": "pulls"},
	})
	require.NoError(t, err)

	assert.Equal(t, "repeat-n", opts.RunClass)
	assert.Equal(t, 7, opts.Repeat)
	assert.Equal(t, 2, opts.Pages) // cmd wins over input
	assert.Equal(t, "cli/cli", opts.Repo)
	assert.Equal(t, "pulls", opts.Kind)
}

func TestRequestOptionsRejectsBadValues(t *testing.T) {
	for name, cmd := range map[string]string{
		"run class": "--run-class hot",
		"live mode": "--mode live",
		"flag":      "--output x",
		"bare":      "oops",
		"pages":     "--pages 0",
		"repeat":    "--repeat 0",
		"kind":      "--kind prs",
		"missing":   "--pages",
	} {
		_, err := requestOptions(&adapterRequest{Candidate: candidate{Cmd: cmd}})
		assert.Error(t, err, name)
	}
}

func writeExample(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "examples", "ibr", "github_issues_multi_pages")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "src"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "src", "ibr-benchmark.ts"), []byte(""), 0o644))
	return dir
}

func TestResolveExampleDirFindsRepoPath(t *testing.T) {
	root := t.TempDir()
	dir := writeExample(t, root)
	start := filepath.Join(root, "internal", "x")
	require.NoError(t, os.MkdirAll(start, 0o755))

	got, err := resolveExampleDir(start, "")
	require.NoError(t, err)
	assert.Equal(t, dir, got)
}

func TestResolveExampleDirEnvOverrideAndMissing(t *testing.T) {
	dir := writeExample(t, t.TempDir())
	got, err := resolveExampleDir(t.TempDir(), dir)
	require.NoError(t, err)
	assert.Equal(t, dir, got)

	_, err = resolveExampleDir(t.TempDir(), "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "BEN_IBR_EXAMPLE_DIR")
}

func TestHarnessArgs(t *testing.T) {
	args := harnessArgs(benchmarkOptions{RunClass: "warm", Repo: "o/r", Kind: "issues", Pages: 3, Repeat: 5}, "/out/base", "/bin/ibr", "")
	assert.Equal(t, []string{
		"--experimental-strip-types", "src/ibr-benchmark.ts",
		"--mode", "fixtures", "--run-class", "warm", "--repeat", "5",
		"--repo", "o/r", "--kind", "issues", "--pages", "3",
		"--output", "/out/base", "--ibr-bin", "/bin/ibr",
	}, args)
}

func TestHarnessArgsOmitsIbrBinWhenUnset(t *testing.T) {
	args := harnessArgs(benchmarkOptions{RunClass: "cold", Repo: "o/r", Kind: "issues", Pages: 1, Repeat: 1}, "/out/base", "", "")
	assert.NotContains(t, args, "--ibr-bin")
}

func TestExtraMetricsAreCarriedThrough(t *testing.T) {
	base := filepath.Join(t.TempDir(), "out")
	raw := `{"mode":"fixtures","pages_scraped":3,"items":[],"metrics":{` +
		`"items_count":9,"latency_ms":1,"schema_match_rate":1,"token_input":2,"token_output":3,` +
		`"token_total":5,"map_created":3,"map_reused":0,"cache_hit_rate":0,"token_total_per_run":5}}`
	require.NoError(t, os.WriteFile(base+".json", []byte(raw), 0o644))

	_, res, err := readBenchmarkResult(base)
	require.NoError(t, err)
	assert.Equal(t, 5.0, res.Metrics["token_total_per_run"])
}

// End to end: real node harness driving a fake ibr binary (canned stats).
func TestRunBenchmarkWithFakeIbr(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	exampleDir, err := resolveExampleDir(repoRoot, "")
	require.NoError(t, err)

	t.Setenv("FAKE_IBR_ITEMS", filepath.Join(repoRoot, "examples", "playwright", "github_issues_multi_pages", "fixtures", "expected-items.json"))
	fake := filepath.Join(exampleDir, "test", "fake-ibr.mjs")

	base := filepath.Join(t.TempDir(), "bench")
	opts := benchmarkOptions{RunClass: "warm", Repo: defaultRepo, Kind: defaultKind, Pages: 3, Repeat: 5}
	require.NoError(t, runBenchmark(exampleDir, opts, base, node, fake, ""))

	_, res, err := readBenchmarkResult(base)
	require.NoError(t, err)
	assert.Equal(t, 9.0, res.Metrics["items_count"])
	assert.Equal(t, 3.0, res.Metrics["map_reused"])
	assert.Equal(t, 0.0, res.Metrics["token_total"])
}

func TestRunBenchmarkSurfacesHarnessFailure(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	exampleDir, err := resolveExampleDir(repoRoot, "")
	require.NoError(t, err)

	t.Setenv("FAKE_IBR_FAIL", "1")
	fake := filepath.Join(exampleDir, "test", "fake-ibr.mjs")
	err = runBenchmark(exampleDir, benchmarkOptions{RunClass: "cold", Repo: defaultRepo, Kind: defaultKind, Pages: 1, Repeat: 1},
		filepath.Join(t.TempDir(), "b"), node, fake, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ibr exited")
}

func TestShippedSuiteParsesAndCandidatesAreValid(t *testing.T) {
	s, err := spec.Load(filepath.Join("..", "..", "examples", "ibr", "github_issues_multi_pages", "suite.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "raw", s.Scorer.Strategy)
	assert.Equal(t, ghbench.RequiredMetrics, s.Metrics)

	seen := map[string]bool{}
	for _, c := range s.Candidates {
		if c.Adapter != "ibr" {
			continue
		}
		opts, err := requestOptions(&adapterRequest{Candidate: candidate{Cmd: c.Cmd}})
		require.NoError(t, err, c.Name)
		seen[opts.RunClass] = true
	}
	assert.Equal(t, map[string]bool{"cold": true, "warm": true, "repeat-n": true}, seen)
}

func TestValueAttrsAndCommitFlow(t *testing.T) {
	opts, err := requestOptions(&adapterRequest{Candidate: candidate{Cmd: "--value-attrs"}})
	require.NoError(t, err)
	assert.True(t, opts.ValueAttrs)

	opts, err = requestOptions(&adapterRequest{Input: map[string]any{"value_attrs": "true"}})
	require.NoError(t, err)
	assert.True(t, opts.ValueAttrs)

	opts, err = requestOptions(&adapterRequest{})
	require.NoError(t, err)
	assert.False(t, opts.ValueAttrs)

	args := harnessArgs(benchmarkOptions{RunClass: "cold", Repo: "o/r", Kind: "issues", Pages: 1, Repeat: 1, ValueAttrs: true}, "/o", "/bin/ibr", "93cadd2")
	assert.Contains(t, args, "--value-attrs")
	assert.Contains(t, args, "--ibr-commit")
	assert.Contains(t, args, "93cadd2")

	args = harnessArgs(benchmarkOptions{RunClass: "cold", Repo: "o/r", Kind: "issues", Pages: 1, Repeat: 1}, "/o", "/bin/ibr", "")
	assert.NotContains(t, args, "--value-attrs")
	assert.NotContains(t, args, "--ibr-commit")
}

func TestMaxLLMCallsFlowsToHarness(t *testing.T) {
	opts, err := requestOptions(&adapterRequest{Candidate: candidate{Cmd: "--max-llm-calls 30"}})
	require.NoError(t, err)
	assert.Equal(t, 30, opts.MaxLLMCalls)

	opts, err = requestOptions(&adapterRequest{Input: map[string]any{"max_llm_calls": "12"}})
	require.NoError(t, err)
	assert.Equal(t, 12, opts.MaxLLMCalls)

	_, err = requestOptions(&adapterRequest{Candidate: candidate{Cmd: "--max-llm-calls 0"}})
	require.Error(t, err)

	args := harnessArgs(benchmarkOptions{RunClass: "cold", Repo: "o/r", Kind: "issues", Pages: 1, Repeat: 1, MaxLLMCalls: 30}, "/o", "", "")
	assert.Contains(t, args, "--max-llm-calls")
	assert.Contains(t, args, "30")

	args = harnessArgs(benchmarkOptions{RunClass: "cold", Repo: "o/r", Kind: "issues", Pages: 1, Repeat: 1}, "/o", "", "")
	assert.NotContains(t, args, "--max-llm-calls")
}
