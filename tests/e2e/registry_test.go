package e2e_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/run"
)

// writeConfig writes a minimal ben.yaml to cfgDir and returns the file path.
func writeConfig(t *testing.T, cfgDir string, registryURL string) string {
	t.Helper()
	content := "registry:\n  url: " + registryURL + "\n"
	path := filepath.Join(cfgDir, "ben.yaml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func TestRegistryPush_HappyPath(t *testing.T) {
	ben := buildBen(t)
	dataDir := t.TempDir()

	// Produce a real run.
	runID := runCapturingID(t, ben, dataDir)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"remote-push-001"}`))
	}))
	defer srv.Close()

	cfgDir := t.TempDir()
	cfgPath := writeConfig(t, cfgDir, srv.URL)

	cmd := exec.Command(ben, "registry", "push", runID, "--config", cfgPath)
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+dataDir)
	combined, err := cmd.CombinedOutput()
	require.NoError(t, err, "ben registry push failed: %s", combined)
	// Human messages go to stderr (and so to combined output);
	// the run id is logged on completion.
	assert.Contains(t, string(combined), "registry push complete")
	assert.Contains(t, string(combined), runID)
}

func TestRegistryPull_HappyPath(t *testing.T) {
	ben := buildBen(t)
	dataDir := t.TempDir()

	// Build a fake run to be returned by the mock server.
	fakeRun := &run.Run{
		RunID:        ulid.Make().String(),
		Suite:        "pull-e2e-suite",
		SuiteVersion: 1,
		Timestamp:    time.Now().UTC().Truncate(time.Second),
		Scorer:       run.ScorerConfig{Strategy: "raw"},
		Candidates: []run.CandidateResult{
			{Name: "cand-a", Metrics: map[string]float64{"latency_ms": 100}},
		},
		Winner:   nil,
		Metadata: run.Metadata{Host: "remote-host", BenVersion: "0.1.0"},
	}

	payload, err := json.Marshal(struct {
		Runs []*run.Run `json:"runs"`
	}{Runs: []*run.Run{fakeRun}})
	require.NoError(t, err)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	cfgDir := t.TempDir()
	cfgPath := writeConfig(t, cfgDir, srv.URL)

	cmd := exec.Command(ben, "registry", "pull", "--suite", "pull-e2e-suite", "--config", cfgPath)
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+dataDir)
	combined, err := cmd.CombinedOutput()
	require.NoError(t, err, "ben registry pull failed: %s", combined)
	s := string(combined)
	assert.Contains(t, s, "registry pull complete")
	assert.True(t, strings.Contains(s, "pull-e2e-suite") || strings.Contains(s, "count=1"))
}

func TestRegistryPush_NoConfig_ExitsUsage(t *testing.T) {
	ben := buildBen(t)
	dataDir := t.TempDir()

	// Run to get a real run ID.
	runID := runCapturingID(t, ben, dataDir)

	// No config means no registry.url → should error.
	cmd := exec.Command(ben, "registry", "push", runID)
	cmd.Env = append(os.Environ(),
		"XDG_DATA_HOME="+dataDir,
		// Point config to nonexistent path so no default config is loaded.
		"HOME="+t.TempDir(),
	)
	err := cmd.Run()
	require.Error(t, err)
	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr)
	assert.Equal(t, 2, exitErr.ExitCode(), "missing registry.url is a USAGE error")
}

func TestRegistryPush_FormatJSON_ResultDocument(t *testing.T) {
	ben := buildBen(t)
	dataDir := t.TempDir()
	runID := runCapturingID(t, ben, dataDir)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"remote-push-002"}`))
	}))
	defer srv.Close()
	cfgPath := writeConfig(t, t.TempDir(), srv.URL)

	cmd := exec.Command(ben, "registry", "push", runID, "--config", cfgPath, "--format", "json")
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+dataDir)
	out, err := cmd.Output()
	require.NoError(t, err)

	var doc map[string]any
	require.NoError(t, json.Unmarshal(out, &doc), "stdout must be one JSON document: %s", out)
	assert.Equal(t, runID, doc["run_id"])
	assert.Equal(t, "remote-push-002", doc["remote_id"])
	assert.Equal(t, srv.URL, doc["registry_url"])
}

func TestRegistryPull_FormatJSON_ResultDocument(t *testing.T) {
	ben := buildBen(t)
	dataDir := t.TempDir()

	fakeRun := &run.Run{
		RunID:        ulid.Make().String(),
		Suite:        "pull-json-suite",
		SuiteVersion: 1,
		Timestamp:    time.Now().UTC().Truncate(time.Second),
		Scorer:       run.ScorerConfig{Strategy: "raw"},
		Candidates: []run.CandidateResult{
			{Name: "cand-a", Metrics: map[string]float64{"latency_ms": 100}},
		},
		Metadata: run.Metadata{Host: "remote-host", BenVersion: "0.1.0"},
	}
	payload, err := json.Marshal(struct {
		Runs []*run.Run `json:"runs"`
	}{Runs: []*run.Run{fakeRun}})
	require.NoError(t, err)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	cfgPath := writeConfig(t, t.TempDir(), srv.URL)

	cmd := exec.Command(ben, "registry", "pull", "--suite", "pull-json-suite",
		"--config", cfgPath, "--format", "json")
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+dataDir)
	out, err := cmd.Output()
	require.NoError(t, err)

	var doc map[string]any
	require.NoError(t, json.Unmarshal(out, &doc), "stdout must be one JSON document: %s", out)
	assert.Equal(t, "pull-json-suite", doc["suite"])
	assert.EqualValues(t, 1, doc["count"])
	assert.Equal(t, []any{fakeRun.RunID}, doc["run_ids"])
}
