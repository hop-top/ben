package unit_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/scorer"
	"hop.top/ben/internal/spec"
)

// TestShippedSuites_LoadAndParse guards every suite the repo ships
// (suites/*.yaml, discovered by glob so new suites are covered): each must load, carry candidates, and declare a scorer strategy that
// scorer.Parse accepts. This is the test that would have caught the
// "strategy: single" (metric-less) shape the suites shipped with.
func TestShippedSuites_LoadAndParse(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "suites", "*.yaml"))
	require.NoError(t, err)
	require.NotEmpty(t, paths, "no shipped suites found")
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			s, err := spec.Load(path)
			require.NoError(t, err, "suite must load")
			assert.NotEmpty(t, s.Candidates, "suite must declare candidates")

			sc, err := scorer.Parse(s.Scorer.Strategy, s.Scorer.Weights)
			require.NoError(t, err, "scorer strategy must parse: %q", s.Scorer.Strategy)
			assert.NotNil(t, sc)

			// The scored metric must be one the suite collects.
			if m, ok := scorer.SingleMetric(s.Scorer.Strategy); ok {
				assert.Contains(t, s.Metrics, m,
					"scored metric %q must be in the suite's metrics list", m)
			}
		})
	}
}

// TestShippedSuites_SkillEvalExample pins the shipped skill-eval example:
// it loads offline (no network, no model), lowers its cc-skills evals file,
// and expands to a (model x skill-state) matrix.
func TestShippedSuites_SkillEvalExample(t *testing.T) {
	s, err := spec.Load(filepath.Join("..", "..", "suites", "conventional-commit.yaml"))
	require.NoError(t, err)
	assert.Equal(t, spec.KindSkillEval, s.EffectiveKind())
	assert.Len(t, s.Evals, 3)
	assert.Contains(t, s.Skill.Content, "Conventional Commits")
	var names []string
	for _, c := range s.Candidates {
		names = append(names, c.Name)
	}
	assert.Equal(t, "claude-haiku-5-5", s.Candidates[0].Model)
	assert.Equal(t, "gpt-4o-mini", s.Candidates[2].Model)
	assert.Equal(t, []string{"haiku/skill", "haiku/control", "gpt-mini/skill", "gpt-mini/control"}, names)
}
