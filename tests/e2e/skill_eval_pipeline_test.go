package e2e_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ccSkillsEvals is a cc-skills evals.json (object shape, mixed assertion
// shapes, files null) the suite loads unmodified through evals_file.
const ccSkillsEvals = `{
  "skill_name": "echo",
  "evals": [
    {"id": 1, "name": "marker", "prompt": "say the marker",
     "trap": "model forgets the marker", "expected_output": "contains the marker",
     "files": null,
     "assertions": [
       {"id": "1.1", "description": "response contains 'RULEBOOK-MARKER'"},
       "response contains 'say the marker'"
     ]},
    {"id": 2, "prompt": "second",
     "assertions": [{"id": "2.1", "text": "response contains 'second'", "type": "programmatic"}]}
  ]
}`

const pipelineSuite = `
kind: skill-eval
name: pipeline
skill:
  version: v2
  content: "RULEBOOK-MARKER"
evals_file: evals/evals.json
candidates:
  - name: echoer
    adapter: skill-prompt
    inner: cli
    cmd: echo
    args: ["{{input.skill_prompt}}"]
metrics: [accuracy]
scorer:
  strategy: single:accuracy:desc
`

// TestSkillEvalPipeline_SuiteToLockfile drives the whole chain: suite YAML ->
// cc-skills loader -> skill-prompt cells -> fake eva -> EVALUATIONS.md and
// evals.lock.json, twice, asserting byte-identical artifacts.
func TestSkillEvalPipeline_SuiteToLockfile(t *testing.T) {
	files := map[string]string{"evals/evals.json": ccSkillsEvals}
	read := func(dir, name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		return string(b)
	}

	_, d1 := runSkillEvalIn(t, t.TempDir(), pipelineSuite, files, "--evals-dir", "out")
	_, d2 := runSkillEvalIn(t, t.TempDir(), pipelineSuite, files, "--evals-dir", "out")

	md1, md2 := read(d1, "out/EVALUATIONS.md"), read(d2, "out/EVALUATIONS.md")
	lk1, lk2 := read(d1, "out/evals.lock.json"), read(d2, "out/evals.lock.json")

	// Loader: skill.name defaulted from the file; both eval cases present.
	assert.Contains(t, md1, "## `echo` — v2")
	assert.Contains(t, md1, "### Eval 1: marker")
	assert.Contains(t, md1, "### Eval 2")
	assert.Contains(t, md1, "**Trap:** model forgets the marker")
	// Cells: control misses the marker, skill finds it.
	assert.Contains(t, md1, "| 1.1 | response contains 'RULEBOOK-MARKER' | ✓ | ✗ missing |")
	assert.Contains(t, md1, "| 1.2 | response contains 'say the marker' | ✓ | ✓ |")
	assert.Contains(t, md1, "| `echoer` | 100% | 67% | +33pp |")

	// Lockfile: version, verdicts, hash.
	assert.Contains(t, lk1, `"lock_version": 1`)
	assert.Contains(t, lk1, `"content_hash": "sha256:`)
	assert.Equal(t, 1, strings.Count(lk1, `"candidate": "echoer/skill"`))

	// Determinism: two independent runs, identical bytes.
	assert.Equal(t, lk1, lk2, "evals.lock.json must be byte-identical across runs")
	assert.Equal(t, md1, md2, "EVALUATIONS.md must be byte-identical across runs")
}

// TestSkillEvalPipeline_ShippedExampleDryRun checks the shipped example plans
// the full (model x skill-state) matrix without calling any model.
func TestSkillEvalPipeline_ShippedExampleDryRun(t *testing.T) {
	ben := sharedBen(t)
	suite, err := filepath.Abs(filepath.Join("..", "..", "suites", "conventional-commit.yaml"))
	require.NoError(t, err)
	cmd := exec.Command(ben, "run", "--suite", suite, "--dry-run", "--format", "json")
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+t.TempDir())
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	for _, n := range []string{"haiku/skill", "haiku/control", "gpt-mini/skill", "gpt-mini/control"} {
		assert.Contains(t, string(out), "candidate/"+n)
	}
}
