package unit_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/spec"
)

// recorder is an inner adapter capturing what skill-prompt hands it.
type recorder struct {
	c  spec.Candidate
	in map[string]string
}

func (r *recorder) Run(_ context.Context, c spec.Candidate, in map[string]string) (*adapter.Result, error) {
	r.c, r.in = c, in
	return &adapter.Result{Output: "ok", Metadata: map[string]any{}}, nil
}

func skillPromptWith(inner adapter.Adapter) *adapter.SkillPrompt {
	return adapter.NewSkillPrompt(func(name string) (adapter.Adapter, bool) {
		if name == "llm" || name == "cli" {
			return inner, true
		}
		return nil, false
	})
}

func TestSkillPrompt_SkillStatePrefixesPrompt(t *testing.T) {
	rec := &recorder{}
	c := spec.Candidate{Name: "m/skill", Adapter: "skill-prompt", Inner: "llm", Model: "claude-x",
		SkillState: spec.StateSkill, SkillPrefix: "RULES"}
	r, err := skillPromptWith(rec).Run(context.Background(), c, map[string]string{"prompt": "do it"})
	require.NoError(t, err)
	assert.Equal(t, "ok", r.Output)
	assert.Equal(t, "llm", rec.c.Adapter)
	assert.Equal(t, "claude-x", rec.c.Model, "model held constant")
	assert.Equal(t, "{{input.skill_prompt}}", rec.c.Cmd)
	assert.Equal(t, "RULES\n\ndo it", rec.in["skill_prompt"])
	assert.Equal(t, "RULES", rec.in["skill_prefix"])
	assert.Equal(t, "do it", rec.in["prompt"], "caller input untouched")
}

func TestSkillPrompt_ControlLeavesPromptUnchanged(t *testing.T) {
	rec := &recorder{}
	c := spec.Candidate{Name: "m/control", Adapter: "skill-prompt", SkillState: spec.StateControl}
	_, err := skillPromptWith(rec).Run(context.Background(), c, map[string]string{"prompt": "do it"})
	require.NoError(t, err)
	assert.Equal(t, "do it", rec.in["skill_prompt"])
	assert.Equal(t, "", rec.in["skill_prefix"])
}

func TestSkillPrompt_CmdTemplateBecomesBody(t *testing.T) {
	rec := &recorder{}
	c := spec.Candidate{Name: "m/skill", Adapter: "skill-prompt", Cmd: "Q: {{input.topic}}",
		SkillState: spec.StateSkill, SkillPrefix: "RULES"}
	_, err := skillPromptWith(rec).Run(context.Background(), c, map[string]string{"topic": "x"})
	require.NoError(t, err)
	assert.Equal(t, "RULES\n\nQ: x", rec.in["skill_prompt"])
}

func TestSkillPrompt_NonLLMInnerKeepsCmdAndGetsInputKeys(t *testing.T) {
	rec := &recorder{}
	c := spec.Candidate{Name: "t/skill", Adapter: "skill-prompt", Inner: "cli", Cmd: `run "{{input.skill_prompt}}"`,
		SkillState: spec.StateSkill, SkillPrefix: "RULES"}
	_, err := skillPromptWith(rec).Run(context.Background(), c, map[string]string{"prompt": "p"})
	require.NoError(t, err)
	assert.Equal(t, "cli", rec.c.Adapter)
	assert.Equal(t, `run "{{input.skill_prompt}}"`, rec.c.Cmd)
	assert.Equal(t, "RULES\n\np", rec.in["skill_prompt"])
}

func TestSkillPrompt_UnknownInnerIsError(t *testing.T) {
	c := spec.Candidate{Name: "m/skill", Adapter: "skill-prompt", Inner: "nope", SkillState: spec.StateSkill}
	r, err := skillPromptWith(&recorder{}).Run(context.Background(), c, nil)
	require.Error(t, err)
	assert.NotNil(t, r)
	assert.Contains(t, err.Error(), "nope")
}

const matrixYAML = `
kind: skill-eval
name: m
skill: {name: s, content: "RULES"}
evals:
  - {id: a, prompt: p, assertions: [x]}
candidates:
  - {name: haiku, adapter: skill-prompt, model: claude-haiku-4-5}
  - {name: sonnet, adapter: skill-prompt, model: claude-sonnet-4-6, skill_states: [control]}
`

func TestSkillPrompt_MatrixExpansion(t *testing.T) {
	s, err := spec.Load(writeSuite(t, matrixYAML))
	require.NoError(t, err)
	var names []string
	for _, c := range s.Candidates {
		names = append(names, c.Name)
	}
	assert.Equal(t, []string{"haiku/skill", "haiku/control", "sonnet/control"}, names)
	assert.Equal(t, "RULES", s.Candidates[0].SkillPrefix)
	assert.Equal(t, "", s.Candidates[1].SkillPrefix)
	assert.Equal(t, spec.StateControl, s.Candidates[2].SkillState)
	assert.Equal(t, "claude-haiku-4-5", s.Candidates[1].Model, "model carried to every cell")
	assert.Equal(t, "llm", s.Candidates[0].Inner, "inner defaults to llm")
	assert.Empty(t, s.Candidates[0].SkillStates, "matrix field consumed")
}

func TestSkillPrompt_ExpansionErrors(t *testing.T) {
	cases := map[string]struct{ from, to, want string }{
		"bad state":   {"skill_states: [control]", "skill_states: [skil]", `skill_states: unknown state "skil"`},
		"dup state":   {"skill_states: [control]", "skill_states: [control, control]", "duplicate state"},
		"bad inner":   {"model: claude-sonnet-4-6,", "inner: eva, model: claude-sonnet-4-6,", `inner adapter "eva"`},
		"bad inner 2": {"model: claude-sonnet-4-6,", "inner: skill-prompt, model: claude-sonnet-4-6,", "inner adapter"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := spec.Load(writeSuite(t, replaceOnce(matrixYAML, c.from, c.to)))
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.want)
		})
	}
}

func TestSkillPrompt_BenchmarkKindNeedsSkillBlock(t *testing.T) {
	_, err := spec.Load(writeSuite(t, "name: x\ncandidates:\n  - {name: a, adapter: skill-prompt}\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "skill-prompt")
	assert.Contains(t, err.Error(), "skill")
}

func TestSkillPrompt_WorksInBenchmarkKind(t *testing.T) {
	s, err := spec.Load(writeSuite(t, "name: x\nskill: {name: s, content: R}\ncandidates:\n  - {name: a, adapter: skill-prompt, inner: cli, cmd: echo}\n"))
	require.NoError(t, err)
	require.Len(t, s.Candidates, 2)
	assert.Equal(t, "a/skill", s.Candidates[0].Name)
}
