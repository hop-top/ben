package unit_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/spec"
)

// fakeEva writes a shell script named "eva" into dir and returns the updated PATH
// that prepends dir so the script shadows any real eva.
func fakeEva(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "eva")
	err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script), 0o755)
	require.NoError(t, err)
	return dir + string(os.PathListSeparator) + os.Getenv("PATH")
}

func withPath(t *testing.T, p string) func() {
	t.Helper()
	orig := os.Getenv("PATH")
	require.NoError(t, os.Setenv("PATH", p))
	return func() { _ = os.Setenv("PATH", orig) }
}

func TestEva_SuccessExitZero(t *testing.T) {
	path := fakeEva(t, `echo '{"accuracy":0.75}'; exit 0`)
	defer withPath(t, path)()

	a := adapter.NewEva()
	c := spec.Candidate{Name: "mmlu", Adapter: "eva", Cmd: "some/dataset.yaml"}
	r, err := a.Run(context.Background(), c, nil)
	require.NoError(t, err)
	assert.Equal(t, 0, r.ExitCode)
	// Sub-millisecond runs truncate to 0 on fast runners; the adapter
	// contract is non-negative, not strictly positive.
	assert.GreaterOrEqual(t, r.DurationMs, int64(0))
	assert.NotEmpty(t, r.Output)
}

func TestEva_NonZeroExitNotError(t *testing.T) {
	path := fakeEva(t, `echo "something failed"; exit 1`)
	defer withPath(t, path)()

	a := adapter.NewEva()
	c := spec.Candidate{Name: "fail", Adapter: "eva", Cmd: "dataset.yaml"}
	r, err := a.Run(context.Background(), c, nil)
	require.NoError(t, err, "non-zero exit must not be returned as error")
	assert.Equal(t, 1, r.ExitCode)
}

func TestEva_AccuracyFromJSON(t *testing.T) {
	path := fakeEva(t, `echo '{"accuracy":0.82,"total":100}'; exit 0`)
	defer withPath(t, path)()

	a := adapter.NewEva()
	c := spec.Candidate{Name: "mmlu", Adapter: "eva", Cmd: "dataset.yaml"}
	r, err := a.Run(context.Background(), c, nil)
	require.NoError(t, err)
	require.NotNil(t, r.Metadata)
	acc, ok := r.Metadata["accuracy"]
	require.True(t, ok, "accuracy key must be present")
	assert.InDelta(t, 0.82, acc.(float64), 1e-9)
}

func TestEva_AccuracyFromText(t *testing.T) {
	path := fakeEva(t, `echo "accuracy: 0.91"; exit 0`)
	defer withPath(t, path)()

	a := adapter.NewEva()
	c := spec.Candidate{Name: "mmlu", Adapter: "eva", Cmd: "dataset.yaml"}
	r, err := a.Run(context.Background(), c, nil)
	require.NoError(t, err)
	acc, ok := r.Metadata["accuracy"]
	require.True(t, ok)
	assert.InDelta(t, 0.91, acc.(float64), 1e-9)
}

func TestEva_AccuracyNotFound(t *testing.T) {
	path := fakeEva(t, `echo "no useful output here"; exit 0`)
	defer withPath(t, path)()

	a := adapter.NewEva()
	c := spec.Candidate{Name: "mmlu", Adapter: "eva", Cmd: "dataset.yaml"}
	r, err := a.Run(context.Background(), c, nil)
	require.NoError(t, err)
	acc, ok := r.Metadata["accuracy"]
	require.True(t, ok, "accuracy key must always be present")
	assert.Equal(t, 0.0, acc.(float64))
}

func TestEva_TargetConfigFlags(t *testing.T) {
	path := fakeEva(t, `echo "args: $@"; exit 0`)
	defer withPath(t, path)()

	a := adapter.NewEva()
	c := spec.Candidate{Name: "x", Adapter: "eva", Cmd: "dataset.yaml",
		Target: "http://agent", Provider: "openai", BaseURL: "http://gw/v1",
		Model: "m1", APIKeyEnv: "KEY_ENV"}
	r, err := a.Run(context.Background(), c, nil)
	require.NoError(t, err)
	for _, want := range []string{"--target http://agent", "--provider openai",
		"--base-url http://gw/v1", "--model m1", "--api-key-env KEY_ENV"} {
		assert.Contains(t, r.Output, want)
	}
}

func TestEva_ModelIsNotTarget(t *testing.T) {
	path := fakeEva(t, `echo "args: $@"; exit 0`)
	defer withPath(t, path)()

	a := adapter.NewEva()
	c := spec.Candidate{Name: "x", Adapter: "eva", Cmd: "dataset.yaml", Model: "claude-sonnet-4-6"}
	r, err := a.Run(context.Background(), c, nil)
	require.NoError(t, err)
	assert.Contains(t, r.Output, "--model claude-sonnet-4-6")
	assert.NotContains(t, r.Output, "--target")
	assert.NotContains(t, r.Output, "--provider")
	assert.NotContains(t, r.Output, "--base-url")
	assert.NotContains(t, r.Output, "--api-key-env")
}

func TestEva_PluginPassedAbsolute(t *testing.T) {
	path := fakeEva(t, `echo "pwd: $(pwd -P)"; echo "args: $@"; exit 0`)
	defer withPath(t, path)()

	wd, err := os.Getwd()
	require.NoError(t, err)
	wdReal, err := filepath.EvalSymlinks(wd)
	require.NoError(t, err)

	a := adapter.NewEva()
	c := spec.Candidate{Name: "x", Adapter: "eva", Cmd: "rel/dataset.yaml", Plugin: "plug/plugins.py"}
	r, err := a.Run(context.Background(), c, nil)
	require.NoError(t, err)
	assert.Contains(t, r.Output, "--plugin "+filepath.Join(wd, "plug/plugins.py"))
	assert.Contains(t, r.Output, "--dataset rel/dataset.yaml")
	assert.Contains(t, r.Output, "pwd: "+wdReal)
}

func TestEva_NoPluginNoFlag(t *testing.T) {
	path := fakeEva(t, `echo "args: $@"; exit 0`)
	defer withPath(t, path)()

	a := adapter.NewEva()
	r, err := a.Run(context.Background(), spec.Candidate{Name: "x", Adapter: "eva", Cmd: "d.yaml"}, nil)
	require.NoError(t, err)
	assert.NotContains(t, r.Output, "--plugin")
}

func TestEva_TemplateExpansion(t *testing.T) {
	path := fakeEva(t, `echo "args: $@"; exit 0`)
	defer withPath(t, path)()

	a := adapter.NewEva()
	c := spec.Candidate{Name: "mmlu", Adapter: "eva", Cmd: "{{input.dataset}}"}
	input := map[string]string{"dataset": "suites/testdata/mmlu-sample.yaml"}
	r, err := a.Run(context.Background(), c, input)
	require.NoError(t, err)
	assert.Contains(t, r.Output, "suites/testdata/mmlu-sample.yaml")
}
