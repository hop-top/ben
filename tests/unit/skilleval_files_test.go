package unit_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/skilleval"
	"hop.top/ben/internal/spec"
)

// filesPack writes a pack: suite.yaml, skill.md and evals/evals.json whose
// single eval (id "7") lists files; extra maps pack-relative path -> bytes.
func filesPack(t *testing.T, files string, extra map[string]string) string {
	t.Helper()
	d := t.TempDir()
	put := func(rel, body string) {
		p := filepath.Join(d, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}
	put("suite.yaml", "kind: skill-eval\nname: fx\nskill: {name: s, file: skill.md}\nevals_file: evals/evals.json\n"+
		"candidates:\n  - {name: m, adapter: skill-prompt, model: x}\n")
	put("skill.md", "RULES")
	put("evals/evals.json", `{"skill_name":"s","evals":[{"id":7,"prompt":"review it","files":`+files+`,"assertions":["ok"]}]}`)
	for k, v := range extra {
		put(k, v)
	}
	return filepath.Join(d, "suite.yaml")
}

func loadErr(t *testing.T, files string, extra map[string]string) string {
	t.Helper()
	_, err := spec.Load(filesPack(t, files, extra))
	require.Error(t, err)
	return err.Error()
}

func TestEvalFiles_LoadAndFullPrompt(t *testing.T) {
	s, err := spec.Load(filesPack(t, `["fx/a.go","fx/b.md"]`, map[string]string{
		"evals/fx/a.go": "package a\n",
		"evals/fx/b.md": "```go\nx\n```", // contains a 3-backtick run, no trailing newline
	}))
	require.NoError(t, err)
	e := s.Evals[0]
	require.Len(t, e.Resolved, 2)
	assert.Equal(t, "fx/a.go", e.Resolved[0].Path)
	assert.Regexp(t, `^sha256:[0-9a-f]{64}$`, e.Resolved[0].SHA256)
	want := "review it\n\nFile: fx/a.go\n```\npackage a\n```\n\nFile: fx/b.md\n````\n```go\nx\n```\n````"
	assert.Equal(t, want, e.FullPrompt(), "listed order, fence longer than inner backticks")
}

func TestEvalFiles_NoFilesPromptUnchanged(t *testing.T) {
	for _, f := range []string{`null`, `[]`} {
		s, err := spec.Load(filesPack(t, f, nil))
		require.NoError(t, err)
		assert.Equal(t, "review it", s.Evals[0].FullPrompt())
	}
}

func TestEvalFiles_Errors(t *testing.T) {
	m := loadErr(t, `["fx/nope.go"]`, nil)
	assert.Contains(t, m, "eval 7")
	assert.Contains(t, m, "fx/nope.go")
	assert.Contains(t, m, "not found")

	m = loadErr(t, `["../outside.txt"]`, map[string]string{"outside.txt": "x"})
	assert.Contains(t, m, "eval 7")
	assert.Contains(t, m, "escapes")

	m = loadErr(t, `["/etc/hosts"]`, nil)
	assert.Contains(t, m, "eval 7")
	assert.Contains(t, m, "absolute")

	m = loadErr(t, `["fx/bin"]`, map[string]string{"evals/fx/bin": "a\x00b"})
	assert.Contains(t, m, "eval 7")
	assert.Contains(t, m, "binary")

	m = loadErr(t, `["fx/bad"]`, map[string]string{"evals/fx/bad": "a\xffb"})
	assert.Contains(t, m, "binary", "invalid UTF-8")

	m = loadErr(t, `["fx/big"]`, map[string]string{"evals/fx/big": strings.Repeat("a", spec.MaxEvalFileBytes+1)})
	assert.Contains(t, m, "eval 7")
	assert.Contains(t, m, "per-file cap")

	big := strings.Repeat("a", spec.MaxEvalFileBytes)
	m = loadErr(t, `["f1","f2","f3","f4","f5"]`, map[string]string{
		"evals/f1": big, "evals/f2": big, "evals/f3": big, "evals/f4": big, "evals/f5": "z"})
	assert.Contains(t, m, "total size")
	assert.Contains(t, m, "f5")

	m = loadErr(t, `["a","a"]`, map[string]string{"evals/a": "x"})
	assert.Contains(t, m, "listed twice")
}

func TestEvalFiles_SymlinkEscapeRejected(t *testing.T) {
	p := filesPack(t, `["link.txt"]`, nil)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	require.NoError(t, os.WriteFile(outside, []byte("s"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(filepath.Dir(p), "evals", "link.txt")))
	_, err := spec.Load(p)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "escapes")
}

func TestEvalFiles_RunnerInjectsIdenticallyInBothStates(t *testing.T) {
	s, err := spec.Load(filesPack(t, `["fx/a.go"]`, map[string]string{"evals/fx/a.go": "package a\n"}))
	require.NoError(t, err)
	for _, state := range []string{spec.StateSkill, spec.StateControl} {
		rec := &recorder{}
		inner := skillPromptWith(rec)
		r := &skilleval.Runner{Spec: s, Model: inner, Eval: containsEval{}}
		c := spec.Candidate{Name: "m/" + state, Adapter: spec.AdapterSkillPrompt, Inner: "cli",
			Cmd: "run {{input.skill_prompt}}", SkillState: state}
		if state == spec.StateSkill {
			c.SkillPrefix = "RULES"
		}
		_, err := r.Run(context.Background(), c, nil)
		require.NoError(t, err)
		body := "review it\n\nFile: fx/a.go\n```\npackage a\n```"
		want := body
		if state == spec.StateSkill {
			want = "RULES\n\n" + body
		}
		assert.Equal(t, want, rec.in["skill_prompt"], state)
		assert.Contains(t, rec.in["prompt"], "package a", state)
	}
}

func lockFor(t *testing.T, content string) (string, map[string]any) {
	t.Helper()
	s, err := spec.Load(filesPack(t, `["fx/a.go"]`, map[string]string{"evals/fx/a.go": content}))
	require.NoError(t, err)
	s.Candidates = reportSpec().Candidates
	rp, err := skilleval.NewReport(s, reportRun(t))
	require.NoError(t, err)
	b, err := rp.Lock()
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(b, &doc))
	return string(b), doc
}

func TestEvalFiles_LockPinsFileHashes(t *testing.T) {
	b1, d1 := lockFor(t, "package a\n")
	b2, d2 := lockFor(t, "package a\n")
	b3, d3 := lockFor(t, "package b\n")
	assert.Equal(t, b1, b2, "deterministic")
	assert.NotEqual(t, b1, b3, "file content change changes the lock")
	assert.NotEqual(t, d1["content_hash"], d3["content_hash"])
	assert.EqualValues(t, 1, d1["lock_version"])
	assert.Equal(t, d2["content_hash"], d1["content_hash"])
	f := d1["evals"].([]any)[0].(map[string]any)["files"].([]any)[0].(map[string]any)
	assert.Equal(t, "fx/a.go", f["path"])
	assert.Regexp(t, `^sha256:[0-9a-f]{64}$`, f["sha256"])
}

func TestEvalFiles_LockWithoutFilesOmitsField(t *testing.T) {
	assert.NotContains(t, string(lockOf(t)), `"files"`, "locks of file-less suites keep their bytes")
}

func TestEvalFiles_ReportListsFileNames(t *testing.T) {
	s, err := spec.Load(filesPack(t, `["fx/a.go","fx/b.md"]`, map[string]string{"evals/fx/a.go": "A", "evals/fx/b.md": "B"}))
	require.NoError(t, err)
	s.Candidates = reportSpec().Candidates
	rp, err := skilleval.NewReport(s, reportRun(t))
	require.NoError(t, err)
	md := string(rp.Markdown())
	assert.Contains(t, md, "**Files:** `fx/a.go`, `fx/b.md`")
	assert.NotContains(t, md, "package", "names only, never content")
}
