package unit_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/spec"
)

const skillEvalYAML = `
kind: skill-eval
name: cg
skill:
  name: conventional-git
  version: v1.0.0
  content: "Use Conventional Commits."
evals:
  - id: 1
    prompt: "branch for oauth"
    trap: "echoes worktree"
    expected_output: "feat/oauth-login"
    assertions:
      - "starts with 'feat/'"
      - id: 1.2
        text: "does NOT contain 'worktree'"
candidates:
  - name: m
    adapter: skill-prompt
    model: claude-haiku-4-5
`

func writeSuite(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.yaml")
	require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	return p
}

func TestSkillEval_LoadsValid(t *testing.T) {
	s, err := spec.Load(writeSuite(t, skillEvalYAML))
	require.NoError(t, err)
	assert.Equal(t, spec.KindSkillEval, s.EffectiveKind())
	assert.Equal(t, "conventional-git", s.Skill.Name)
	require.Len(t, s.Evals, 1)
	assert.Equal(t, "1", s.Evals[0].ID)
	require.Len(t, s.Evals[0].Assertions, 2)
	assert.Equal(t, "starts with 'feat/'", s.Evals[0].Assertions[0].Text)
	assert.Equal(t, "1.2", s.Evals[0].Assertions[1].ID)
	assert.Equal(t, "does NOT contain 'worktree'", s.Evals[0].Assertions[1].Text)
}

func TestSkillEval_AbsentKindIsDefault(t *testing.T) {
	s, err := spec.Load("testdata/valid.yaml")
	require.NoError(t, err)
	assert.Equal(t, spec.KindBenchmark, s.EffectiveKind())
	assert.Empty(t, s.Kind)
}

func TestSkillEval_ExplicitBenchmarkKind(t *testing.T) {
	s, err := spec.Load(writeSuite(t, "kind: benchmark\nname: x\ncandidates:\n  - {name: a, adapter: cli, cmd: echo}\n"))
	require.NoError(t, err)
	assert.Equal(t, spec.KindBenchmark, s.EffectiveKind())
}

func TestSkillEval_Malformed(t *testing.T) {
	cases := []struct {
		name, mutate, from, to, wantErr string
	}{
		{"unknown kind", "", "kind: skill-eval", "kind: skill-evl", `unknown kind "skill-evl"`},
		{"no skill", "", "skill:\n  name: conventional-git\n  version: v1.0.0\n  content: \"Use Conventional Commits.\"\n", "", "skill"},
		{"no evals", "", "evals:", "evalz:", "evals"},
		{"empty prompt", "", `prompt: "branch for oauth"`, `prompt: ""`, "evals[0]: missing prompt"},
		{"no assertions", "", "assertions:\n      - \"starts with 'feat/'\"\n      - id: 1.2\n        text: \"does NOT contain 'worktree'\"\n", "assertions: []\n", "evals[0]: no assertions"},
		{"empty assertion", "", `- "starts with 'feat/'"`, `- "  "`, "evals[0].assertions[0]: empty"},
		{"dup assertion id", "", "id: 1.2", "id: assertion-0", "duplicate"},
		{"wrong adapter", "", "adapter: skill-prompt", "adapter: cli", "adapter skill-prompt"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body := skillEvalYAML
			if c.name == "dup assertion id" {
				body = replaceOnce(body, `- "starts with 'feat/'"`, `- {id: assertion-0, text: "starts with 'feat/'"}`)
			}
			_, err := spec.Load(writeSuite(t, replaceOnce(body, c.from, c.to)))
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.wantErr)
		})
	}
}

func TestSkillEval_DuplicateEvalID(t *testing.T) {
	body := replaceOnce(skillEvalYAML, "candidates:", "  - id: 1\n    prompt: p\n    assertions: [a]\ncandidates:")
	_, err := spec.Load(writeSuite(t, body))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate eval id")
}

func TestSkillEval_SkillFileResolvedRelativeToSuite(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# skill body\n"), 0o644))
	body := replaceOnce(skillEvalYAML, "  content: \"Use Conventional Commits.\"", "  file: SKILL.md")
	p := filepath.Join(dir, "s.yaml")
	require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	s, err := spec.Load(p)
	require.NoError(t, err)
	assert.Equal(t, "# skill body\n", s.Skill.Content)

	missing := replaceOnce(skillEvalYAML, "  content: \"Use Conventional Commits.\"", "  file: nope.md")
	require.NoError(t, os.WriteFile(p, []byte(missing), 0o644))
	_, err = spec.Load(p)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nope.md")
}

func TestSkillEval_SkillFileAndContentConflict(t *testing.T) {
	body := replaceOnce(skillEvalYAML, "  content:", "  file: x.md\n  content:")
	_, err := spec.Load(writeSuite(t, body))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not both")
}

func replaceOnce(s, from, to string) string {
	i := indexOf(s, from)
	if i < 0 {
		panic("replaceOnce: not found: " + from)
	}
	return s[:i] + to + s[i+len(from):]
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
