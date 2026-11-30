package unit_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/spec"
)

func TestCCSkills_LoadObjectShape(t *testing.T) {
	f, err := spec.LoadCCSkills("testdata/ccskills/evals.json")
	require.NoError(t, err)
	assert.Equal(t, "conventional-commit", f.SkillName)
	require.Len(t, f.Evals, 3)

	e1 := f.Evals[0]
	assert.Equal(t, "1", e1.ID)
	assert.Equal(t, "worktree echoed into branch name", e1.Name)
	assert.Contains(t, e1.Trap, "echoes 'worktree'")
	assert.Contains(t, e1.ExpectedOutput, "feat/oauth-login")
	assert.Equal(t, []spec.Assertion{
		{ID: "1.1", Text: "branch name does NOT contain 'worktree'"},
		{ID: "1.2", Text: "branch name starts with 'feat/'"},
	}, e1.Assertions)

	// Mixed shapes: bare string, {id,text,type}; ids synthesised for strings.
	assert.Equal(t, []spec.Assertion{
		{ID: "2.1", Text: "type is 'build'"},
		{ID: "2.x", Text: "subject has no trailing period"},
		{ID: "2.3", Text: "description starts with a lowercase letter"},
	}, f.Evals[1].Assertions)

	assert.Empty(t, f.Evals[2].Files, "files: null tolerated")
	assert.Empty(t, f.Evals[2].Trap, "trap optional")
}

func TestCCSkills_LoadBareListShape(t *testing.T) {
	f, err := spec.LoadCCSkills("testdata/ccskills/evals-list.json")
	require.NoError(t, err)
	assert.Equal(t, "", f.SkillName)
	require.Len(t, f.Evals, 1)
	assert.Equal(t, []string{"fixtures/a.txt"}, f.Evals[0].Files)
}

func TestCCSkills_StructuralErrors(t *testing.T) {
	cases := map[string]struct{ json, want string }{
		"not json":        {`{`, "evals.json"},
		"wrong top":       {`"x"`, "top level must be an object or a list"},
		"no evals":        {`{"skill_name":"s"}`, "evals: missing"},
		"evals not list":  {`{"evals":{}}`, "evals: must be a list"},
		"eval not object": {`{"evals":[1]}`, "evals[0]: must be an object"},
		"missing id":      {`{"evals":[{"prompt":"p","assertions":["a"]}]}`, "evals[0].id: missing"},
		"id wrong type":   {`{"evals":[{"id":true,"prompt":"p","assertions":["a"]}]}`, "evals[0].id: must be a number or string"},
		"missing prompt":  {`{"evals":[{"id":1,"assertions":["a"]}]}`, "evals[0].prompt: missing"},
		"prompt type":     {`{"evals":[{"id":1,"prompt":3,"assertions":["a"]}]}`, "evals[0].prompt: must be a string"},
		"trap type":       {`{"evals":[{"id":1,"prompt":"p","trap":[],"assertions":["a"]}]}`, "evals[0].trap: must be a string"},
		"no assertions":   {`{"evals":[{"id":1,"prompt":"p"}]}`, "evals[0].assertions: missing"},
		"assertions type": {`{"evals":[{"id":1,"prompt":"p","assertions":"a"}]}`, "evals[0].assertions: must be a list"},
		"assertion shape": {`{"evals":[{"id":1,"prompt":"p","assertions":[{"id":"1.1"}]}]}`, "evals[0].assertions[0]: object needs description or text"},
		"assertion type":  {`{"evals":[{"id":1,"prompt":"p","assertions":[5]}]}`, "evals[0].assertions[0]: must be a string or an object"},
		"files type":      {`{"evals":[{"id":1,"prompt":"p","files":"x","assertions":["a"]}]}`, "evals[0].files: must be a list of strings"},
		"files elem":      {`{"evals":[{"id":1,"prompt":"p","files":[1],"assertions":["a"]}]}`, "evals[0].files[0]: must be a string"},
		"skill_name type": {`{"skill_name":3,"evals":[]}`, "skill_name: must be a string"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "evals.json")
			require.NoError(t, os.WriteFile(p, []byte(c.json), 0o644))
			_, err := spec.LoadCCSkills(p)
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.want)
		})
	}
}

func TestCCSkills_SuiteEvalsFileLowersToSkillEval(t *testing.T) {
	dir := t.TempDir()
	data, err := os.ReadFile("testdata/ccskills/evals.json")
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "evals"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "evals", "evals.json"), data, 0o644))
	y := `kind: skill-eval
name: cc
skill: {content: "RULES"}
evals_file: evals/evals.json
candidates:
  - {name: m, adapter: skill-prompt, model: x}
`
	p := filepath.Join(dir, "s.yaml")
	require.NoError(t, os.WriteFile(p, []byte(y), 0o644))
	s, err := spec.Load(p)
	require.NoError(t, err)
	assert.Equal(t, "conventional-commit", s.Skill.Name, "skill.name defaults to skill_name")
	require.Len(t, s.Evals, 3)
	assert.Equal(t, "1.2", s.Evals[0].Assertions[1].ID)
}

func TestCCSkills_SuiteEvalsFileErrors(t *testing.T) {
	dir := t.TempDir()
	base := "kind: skill-eval\nname: cc\nskill: {name: s, content: R}\n%s\ncandidates:\n  - {name: m, adapter: skill-prompt}\n"
	write := func(extra string) string {
		p := filepath.Join(dir, "s.yaml")
		require.NoError(t, os.WriteFile(p, []byte(sprintf(base, extra)), 0o644))
		return p
	}
	_, err := spec.Load(write("evals_file: missing.json"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing.json")

	_, err = spec.Load(write("evals_file: x.json\nevals:\n  - {id: a, prompt: p, assertions: [x]}"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not both")
}

func sprintf(f string, a ...any) string { return fmt.Sprintf(f, a...) }
