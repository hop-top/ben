package e2e_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	sharedBenOnce sync.Once
	sharedBenDir  string
	sharedBenBin  string
	sharedBenErr  error
)

// sharedBen builds ben once for all skill-eval e2e tests (buildBen links a
// fresh binary per call, which adds up under the full-suite time budget).
func sharedBen(t *testing.T) string {
	t.Helper()
	sharedBenOnce.Do(func() {
		sharedBenDir, sharedBenErr = os.MkdirTemp("", "ben-e2e-")
		if sharedBenErr != nil {
			return
		}
		sharedBenBin = filepath.Join(sharedBenDir, "ben")
		cmd := exec.Command("go", "build", "-buildvcs=false", "-o", sharedBenBin, "hop.top/ben/cmd/ben")
		cmd.Dir = filepath.Join("..", "..")
		if out, err := cmd.CombinedOutput(); err != nil {
			sharedBenErr = fmt.Errorf("go build: %w: %s", err, out)
		}
	})
	require.NoError(t, sharedBenErr)
	return sharedBenBin
}

// TestMain removes the shared binary after the package's tests.
func TestMain(m *testing.M) {
	code := m.Run()
	if sharedBenDir != "" {
		_ = os.RemoveAll(sharedBenDir)
	}
	os.Exit(code)
}

// fakeProseEva stands in for eva's prose-assertion contract mode: an
// assertion of the form "... contains 'X'" passes iff the --input file
// contains X. Report JSON goes to stdout on pass, stderr + exit 1 on fail.
const fakeProseEva = `#!/bin/sh
c=""; i=""
while [ $# -gt 0 ]; do
  case "$1" in --contract) c="$2"; shift;; --input) i="$2"; shift;; esac
  shift
done
pass=1; ev=""; sk=""
while IFS= read -r line; do
  case "$line" in *"- "*) text="${line#*- }";; *) continue;; esac
  case "$text" in *SKIPME*) sk="$sk\"prose_assertion: no judge configured\","; continue;; esac
  needle=$(printf '%s' "$text" | sed -n "s/.*'\([^']*\)'.*/\1/p")
  if grep -qF -- "$needle" "$i"; then p=true; s=1.0; r=null; else p=false; s=0.0; r='"missing"'; pass=0; fi
  ev="$ev{\"name\":\"prose_assertion\",\"mode\":\"binary\",\"min_score\":1.0,\"score\":$s,\"passed\":$p,\"applicable\":true,\"reason\":$r,\"duration_ms\":1},"
done < "$c"
out="{\"contract\":\"ben-skill-eval\",\"passed\":$([ $pass = 1 ] && echo true || echo false),\"duration_ms\":1,\"evaluators\":[${ev%,}],\"skipped\":[],\"skipped_judge\":[${sk%,}],\"judge_tokens\":0,\"judge_cost_usd\":null}"
if [ $pass = 1 ]; then echo "$out"; else echo "$out" >&2; exit 1; fi
`

// echoSkillSuite uses an argv-form cli "model" that echoes its prompt, so the
// skill-state response contains the skill text and the control one does not.
const echoSkillSuite = `
kind: skill-eval
name: echo-skill
skill:
  name: echo
  version: v0.1.0
  content: "RULEBOOK-MARKER"
evals:
  - id: 1
    prompt: "do the thing"
    trap: "model ignores the rules"
    expected_output: "mentions the rulebook"
    assertions:
      - "response contains 'RULEBOOK-MARKER'"
      - "response contains 'do the thing'"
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

type skillEvalRun struct {
	Winner     *string `json:"winner"`
	Candidates []struct {
		Name      string             `json:"name"`
		Metrics   map[string]float64 `json:"metrics"`
		RawOutput string             `json:"raw_output"`
		Error     string             `json:"error"`
	} `json:"candidates"`
}

func runSkillEval(t *testing.T, suiteBody string, extra ...string) (skillEvalRun, string) {
	t.Helper()
	return runSkillEvalIn(t, t.TempDir(), suiteBody, nil, extra...)
}

// runSkillEvalIn runs the suite from dir, first writing files (relative path
// to content) beside it, with a fake eva first on PATH.
func runSkillEvalIn(t *testing.T, dir, suiteBody string, files map[string]string, extra ...string) (skillEvalRun, string) {
	t.Helper()
	ben := sharedBen(t)
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}
	bin := filepath.Join(dir, "bin")
	require.NoError(t, os.MkdirAll(bin, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "eva"), []byte(fakeProseEva), 0o755))
	suite := filepath.Join(dir, "suite.yaml")
	require.NoError(t, os.WriteFile(suite, []byte(suiteBody), 0o644))

	args := append([]string{"run", "--suite", suite, "--format", "json"}, extra...)
	cmd := exec.Command(ben, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"XDG_DATA_HOME="+filepath.Join(dir, "data"),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	require.NoError(t, cmd.Run(), se.String())
	var r skillEvalRun
	require.NoError(t, json.Unmarshal(so.Bytes(), &r), so.String())
	return r, dir
}

func TestSkillEvalRun_MatrixCellsScoredViaEva(t *testing.T) {
	r, _ := runSkillEval(t, echoSkillSuite)
	require.Len(t, r.Candidates, 2)
	byName := map[string]float64{}
	for _, c := range r.Candidates {
		assert.Empty(t, c.Error)
		byName[c.Name] = c.Metrics["accuracy"]
	}
	// skill: response echoes marker + prompt = 2/2; control: prompt only = 1/2.
	assert.InDelta(t, 1.0, byName["echoer/skill"], 1e-9)
	assert.InDelta(t, 0.5, byName["echoer/control"], 1e-9)
	require.NotNil(t, r.Winner)
	assert.Equal(t, "echoer/skill", *r.Winner)
	for _, c := range r.Candidates {
		if c.Name == "echoer/control" {
			assert.True(t, strings.Contains(c.RawOutput, `"verdict":"fail"`), "detail kept in raw_output")
		}
	}
}

func TestSkillEvalRun_CandidateFilterSelectsCell(t *testing.T) {
	r, _ := runSkillEval(t, echoSkillSuite, "--candidate", "echoer/control")
	require.Len(t, r.Candidates, 1)
	assert.Equal(t, "echoer/control", r.Candidates[0].Name)
}

func TestSkillEvalRun_EvalsDirWritesReport(t *testing.T) {
	_, dir := runSkillEval(t, echoSkillSuite, "--evals-dir", "out")
	md, err := os.ReadFile(filepath.Join(dir, "out", "EVALUATIONS.md"))
	require.NoError(t, err)
	s := string(md)
	assert.Contains(t, s, "## `echo` — v0.1.0")
	assert.Contains(t, s, "**Trap:** model ignores the rules")
	assert.Contains(t, s, "| echoer/skill | echoer/control |")
	assert.Contains(t, s, "| 1.1 | response contains 'RULEBOOK-MARKER' | ✓ | ✗ missing |")
	assert.Contains(t, s, "> do the thing")

	lock, err := os.ReadFile(filepath.Join(dir, "out", "evals.lock.json"))
	require.NoError(t, err)
	assert.Contains(t, string(lock), `"lock_version": 1`)
	assert.Contains(t, string(lock), `"candidate": "echoer/control"`)
}

func TestSkillEvalRun_EvalsDirRejectedForBenchmarkKind(t *testing.T) {
	ben := sharedBen(t)
	suite := filepath.Join(t.TempDir(), "s.yaml")
	require.NoError(t, os.WriteFile(suite, []byte(testSuiteYAML), 0o644))
	cmd := exec.Command(ben, "run", "--suite", suite, "--evals-dir", t.TempDir())
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+t.TempDir())
	out, err := cmd.CombinedOutput()
	require.Error(t, err)
	assert.Contains(t, string(out), "kind: skill-eval")
}

const allSkipSuite = `
kind: skill-eval
name: allskip
skill: {name: s, content: "RULEBOOK-MARKER"}
evals:
  - {id: 1, prompt: "p", assertions: ["SKIPME needs a judge"]}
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

func TestSkillEvalRun_AllSkippedCellHasNoAccuracy(t *testing.T) {
	r, dir := runSkillEval(t, allSkipSuite, "--evals-dir", "out")
	require.Len(t, r.Candidates, 2)
	for _, c := range r.Candidates {
		_, has := c.Metrics["accuracy"]
		assert.False(t, has, "undefined accuracy omitted, not 0/1: %s", c.Name)
		assert.Empty(t, c.Error)
	}
	lock, err := os.ReadFile(filepath.Join(dir, "out", "evals.lock.json"))
	require.NoError(t, err)
	assert.Contains(t, string(lock), `"accuracy": null`)
	assert.Contains(t, string(lock), `"skipped": 1`)
	md, err := os.ReadFile(filepath.Join(dir, "out", "EVALUATIONS.md"))
	require.NoError(t, err)
	assert.Contains(t, string(md), "⊘ skip")
}
