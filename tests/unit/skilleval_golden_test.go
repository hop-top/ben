package unit_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/skilleval"
)

// golden pins report and lock bytes for repeat == 1 (generated from the logic
// before repeat aggregation existed). BEN_UPDATE_GOLDEN=1 rewrites them.
func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	p := filepath.Join("testdata", "skilleval", name)
	if os.Getenv("BEN_UPDATE_GOLDEN") != "" {
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, got, 0o644))
	}
	want, err := os.ReadFile(p)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
}

func TestSkillEvalRepeat1_ReportAndLockBytesUnchanged(t *testing.T) {
	rep, err := skilleval.NewReport(reportSpec(), reportRun(t))
	require.NoError(t, err)
	golden(t, "repeat1.EVALUATIONS.md", rep.Markdown())
	lock, err := rep.Lock()
	require.NoError(t, err)
	golden(t, "repeat1.evals.lock.json", lock)
}
