package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestOptionsDefaults(t *testing.T) {
	opts, err := requestOptions(&adapterRequest{
		Action: "run",
		Input:  map[string]any{},
	})
	require.NoError(t, err)

	assert.Equal(t, defaultMode, opts.Mode)
	assert.Equal(t, defaultRepo, opts.Repo)
	assert.Equal(t, defaultKind, opts.Kind)
	assert.Equal(t, defaultPages, opts.Pages)
}

func TestRequestOptionsInputAndCmdOverrides(t *testing.T) {
	opts, err := requestOptions(&adapterRequest{
		Action: "run",
		Candidate: candidate{
			Cmd: "--mode live --kind pulls --pages 5",
		},
		Input: map[string]any{
			"repo":  "cli/cli",
			"pages": "2",
		},
	})
	require.NoError(t, err)

	assert.Equal(t, "live", opts.Mode)
	assert.Equal(t, "cli/cli", opts.Repo)
	assert.Equal(t, "pulls", opts.Kind)
	assert.Equal(t, 5, opts.Pages)
}

func TestRequestOptionsRejectsUnsupportedFlag(t *testing.T) {
	_, err := requestOptions(&adapterRequest{
		Candidate: candidate{Cmd: "--output some/path"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported flag")
}

func TestResolveExampleDirFindsRepoPath(t *testing.T) {
	root := t.TempDir()
	exampleDir := filepath.Join(root, "examples", "playwright", "github_issues_multi_pages")
	require.NoError(t, os.MkdirAll(filepath.Join(exampleDir, "src"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(exampleDir, "package.json"), []byte("{}"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(exampleDir, "src", "benchmark.ts"), []byte(""), 0o644))

	startDir := filepath.Join(root, "internal", "adapter")
	require.NoError(t, os.MkdirAll(startDir, 0o755))

	resolved, err := resolveExampleDir(startDir, "")
	require.NoError(t, err)
	assert.Equal(t, exampleDir, resolved)
}

func TestResolveExampleDirUsesEnvOverride(t *testing.T) {
	root := t.TempDir()
	exampleDir := filepath.Join(root, "custom-example")
	require.NoError(t, os.MkdirAll(filepath.Join(exampleDir, "src"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(exampleDir, "package.json"), []byte("{}"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(exampleDir, "src", "benchmark.ts"), []byte(""), 0o644))

	resolved, err := resolveExampleDir(t.TempDir(), exampleDir)
	require.NoError(t, err)
	assert.Equal(t, exampleDir, resolved)
}

func TestReadBenchmarkResultRequiresSharedMetrics(t *testing.T) {
	base := filepath.Join(t.TempDir(), "out")
	require.NoError(t, os.WriteFile(base+".json",
		[]byte(`{"mode":"fixtures","pages_scraped":1,"items":[],"metrics":{"items_count":1}}`), 0o644))

	_, _, err := readBenchmarkResult(base)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing required metric")
}
