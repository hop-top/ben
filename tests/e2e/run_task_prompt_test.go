package e2e_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// promptServer is an OpenAI-compatible endpoint that records the user
// message of every request.
func promptServer(t *testing.T) (url string, prompts func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) == 0 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		got = append(got, body.Messages[len(body.Messages)-1].Content)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1", func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

// TestRunCommand_TaskPromptReachesCandidates — task.prompt is the prompt of
// an llm candidate without cmd, and {{input.prompt}} in any cmd. An explicit
// task.input.prompt wins.
func TestRunCommand_TaskPromptReachesCandidates(t *testing.T) {
	ben := buildBen(t)
	runSuite := func(t *testing.T, task string) (sent []string, cliOutput string) {
		t.Helper()
		url, prompts := promptServer(t)
		suite := filepath.Join(t.TempDir(), "s.yaml")
		require.NoError(t, os.WriteFile(suite, []byte(`name: s
version: 1
task:
`+task+`
candidates:
  - name: model
    adapter: llm
    endpoint: {provider: openai, base_url: "`+url+`", model: m}
  - name: tool
    adapter: cli
    cmd: echo
    args: ["{{input.prompt}}"]
metrics: [latency_ms]
scorer: {strategy: "single:latency_ms"}
`), 0o600))
		cmd := exec.Command(ben, "run", "--suite", suite, "--format", "json", "--quiet")
		cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+t.TempDir())
		out, err := cmd.Output()
		require.NoError(t, err, "ben run failed: %s", out)
		var r struct {
			Candidates []struct {
				Name      string `json:"name"`
				RawOutput string `json:"raw_output"`
			} `json:"candidates"`
		}
		require.NoError(t, json.Unmarshal(out, &r))
		for _, c := range r.Candidates {
			if c.Name == "tool" {
				cliOutput = c.RawOutput
			}
		}
		return prompts(), cliOutput
	}

	t.Run("task.prompt", func(t *testing.T) {
		sent, tool := runSuite(t, `  prompt: "name three moons"`)
		assert.Equal(t, []string{"name three moons"}, sent)
		assert.Contains(t, tool, "name three moons")
	})
	t.Run("explicit input.prompt wins", func(t *testing.T) {
		sent, tool := runSuite(t, "  prompt: \"label\"\n  input: {prompt: \"the real question\"}")
		assert.Equal(t, []string{"the real question"}, sent)
		assert.Contains(t, tool, "the real question")
	})
}
