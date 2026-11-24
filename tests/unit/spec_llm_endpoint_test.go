package unit_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/spec"
)

func loadInline(t *testing.T, yaml string) (*spec.Spec, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.yaml")
	require.NoError(t, os.WriteFile(p, []byte(yaml), 0o644))
	return spec.Load(p)
}

func TestSpecEndpoint_Parses(t *testing.T) {
	s, err := loadInline(t, `
name: s
candidates:
  - name: local
    adapter: llm
    endpoint:
      provider: openai
      base_url: http://localhost:12000/v1
      model: qwen3
      api_key_env: LOCAL_KEY
    max_tokens: 512
    temperature: 0
    top_p: 0.8
    timeout: 10m
  - name: legacy
    adapter: llm
    model: claude-sonnet-4-6
`)
	require.NoError(t, err)
	c := s.Candidates[0]
	require.NotNil(t, c.Endpoint)
	assert.Equal(t, "openai", c.Endpoint.Provider)
	assert.Equal(t, "http://localhost:12000/v1", c.Endpoint.BaseURL)
	assert.Equal(t, "qwen3", c.Endpoint.Model)
	assert.Equal(t, "LOCAL_KEY", c.Endpoint.APIKeyEnv)
	require.NotNil(t, c.MaxTokens)
	assert.Equal(t, 512, *c.MaxTokens)
	require.NotNil(t, c.Temperature, "explicit 0 must be distinguishable from absent")
	assert.Equal(t, 0.0, *c.Temperature)
	assert.Equal(t, "10m", c.Timeout)
	assert.Nil(t, s.Candidates[1].Endpoint)
	assert.Nil(t, s.Candidates[1].MaxTokens)
}

func TestSpecEndpoint_Invalid(t *testing.T) {
	for name, body := range map[string]string{
		"no provider": "endpoint: {base_url: http://x/v1}",
		"bad timeout": "timeout: soon",
		"neg timeout": "timeout: -5s",
		"max_tokens":  "max_tokens: 0",
		"top_p":       "top_p: 1.5",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadInline(t, "name: s\ncandidates:\n  - name: c\n    adapter: llm\n    "+body+"\n")
			require.Error(t, err)
			assert.Contains(t, err.Error(), `"c"`)
		})
	}
}

func TestSpecEndpoint_ExampleSuiteLoads(t *testing.T) {
	s, err := spec.Load(filepath.Join("..", "..", "docs", "examples", "llm-endpoints.yaml"))
	require.NoError(t, err)
	require.Len(t, s.Candidates, 3)
	assert.Equal(t, "openai", s.Candidates[0].Endpoint.Provider)
	assert.Equal(t, "anthropic", s.Candidates[2].Endpoint.Provider)
}
