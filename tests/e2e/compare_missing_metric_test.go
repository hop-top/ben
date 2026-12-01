package e2e_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func missingMetricSuite(metrics string) string {
	return `
name: missing-metric-suite
version: 1
task:
  prompt: "echo test"
candidates:
  - name: alpha
    adapter: cli
    cmd: "true"
metrics:
` + metrics + `
scorer:
  strategy: raw
`
}

type nullableMetric struct {
	Metric string   `json:"metric"`
	RunA   *float64 `json:"run_a"`
	RunB   *float64 `json:"run_b"`
	Delta  *float64 `json:"delta"`
}

// A metric present on one side only has null for the absent side and a null
// delta, never a 0 placeholder or a fabricated delta.
func TestCompare_MissingMetric_NullNotZero(t *testing.T) {
	ben := buildBen(t)
	dd := t.TempDir()
	idA := partialRun(t, ben, dd, missingMetricSuite("  - exit_code\n  - latency_ms"))
	idB := partialRun(t, ben, dd, missingMetricSuite("  - exit_code"))

	out, _, err := partialCompare(t, ben, dd, idA, idB, "--format", "json")
	require.NoError(t, err)
	var d struct {
		Candidates []struct {
			Metrics []nullableMetric `json:"metrics"`
		} `json:"candidates"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &d))
	require.Len(t, d.Candidates, 1)
	got := map[string]nullableMetric{}
	for _, m := range d.Candidates[0].Metrics {
		got[m.Metric] = m
	}
	lat := got["latency_ms"]
	require.NotNil(t, lat.RunA)
	assert.Nil(t, lat.RunB, "absent side must be null, not 0")
	assert.Nil(t, lat.Delta, "delta must be null when a side is missing")
	ec := got["exit_code"]
	require.NotNil(t, ec.RunA)
	require.NotNil(t, ec.RunB)
	require.NotNil(t, ec.Delta, "present on both sides keeps a delta")

	// Reverse: missing on run-a.
	out, _, err = partialCompare(t, ben, dd, idB, idA, "--format", "json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(out), &d))
	for _, m := range d.Candidates[0].Metrics {
		if m.Metric == "latency_ms" {
			assert.Nil(t, m.RunA)
			assert.NotNil(t, m.RunB)
			assert.Nil(t, m.Delta)
		}
	}
}

func TestCompare_MissingMetric_TableDash(t *testing.T) {
	ben := buildBen(t)
	dd := t.TempDir()
	idA := partialRun(t, ben, dd, missingMetricSuite("  - exit_code\n  - latency_ms"))
	idB := partialRun(t, ben, dd, missingMetricSuite("  - exit_code"))

	out, _, err := partialCompare(t, ben, dd, idA, idB, "--format", "table")
	require.NoError(t, err)
	t.Log(out)
	var lat string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "latency_ms") {
			lat = l
		}
	}
	f := strings.Fields(lat)
	require.Len(t, f, 4, "row: %q", lat)
	assert.NotEqual(t, "-", f[1])
	assert.Equal(t, "-", f[2], "absent Run-B")
	assert.Equal(t, "-", f[3], "delta with a missing side")
	assert.NotContains(t, out, "<nil>")
	assert.NotContains(t, out, "0xc0")
}

// Gate keeps failing a metric missing on either side (not read as 0).
func TestCompare_MissingMetric_GateStillRegresses(t *testing.T) {
	ben := buildBen(t)
	dd := t.TempDir()
	idA := partialRun(t, ben, dd, missingMetricSuite("  - exit_code\n  - latency_ms"))
	idB := partialRun(t, ben, dd, missingMetricSuite("  - exit_code"))
	_, _, err := partialCompare(t, ben, dd, idA, idB,
		"--fail-on-regression", "--threshold", "latency_ms=1000000", "--format", "json")
	require.Error(t, err)
}
