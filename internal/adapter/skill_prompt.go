package adapter

import (
	"context"
	"fmt"
	"strings"

	"hop.top/ben/internal/spec"
)

// SkillPrompt implements adapter: skill-prompt. It holds the model constant
// and varies only the prompt prefix: the candidate's SkillPrefix (skill
// content, or empty for the control state) is prepended to the prompt, and
// the call is delegated to the inner model adapter.
//
// The prompt body is Template(c.Cmd) when Cmd is set and the inner is llm
// (where Cmd is the prompt), else input["prompt"].
// The prefixed prompt is exposed to the inner adapter as the input keys
// "skill_prompt" (prefix + "\n\n" + body, or just body for control) and
// "skill_prefix". For an llm inner with no Cmd, Cmd becomes
// "{{input.skill_prompt}}". For any other inner (cli, plugin) Cmd is left
// alone and may reference {{input.skill_prompt}} itself.
type SkillPrompt struct {
	// Resolve maps an inner adapter name to its implementation.
	Resolve func(name string) (Adapter, bool)
}

// NewSkillPrompt returns a SkillPrompt using resolve to find inner adapters.
func NewSkillPrompt(resolve func(name string) (Adapter, bool)) *SkillPrompt {
	return &SkillPrompt{Resolve: resolve}
}

const skillPromptKey = "{{input.skill_prompt}}"

// Run delegates to the inner adapter with the prefixed prompt. The caller's
// input map is not modified.
func (a *SkillPrompt) Run(ctx context.Context, c spec.Candidate, input map[string]string) (*Result, error) {
	innerName := c.Inner
	if innerName == "" {
		innerName = "llm"
	}
	inner, ok := a.Resolve(innerName)
	if !ok {
		err := fmt.Errorf("skill-prompt: unknown inner adapter %q for candidate %q", innerName, c.Name)
		return &Result{ExitCode: 1, Err: err}, err
	}

	body := input["prompt"]
	if c.Cmd != "" && innerName == "llm" {
		body = spec.Template(c.Cmd, input)
	}
	if innerName == "llm" && strings.TrimSpace(body) == "" {
		err := fmt.Errorf("skill-prompt: candidate %q: empty prompt (set task.prompt, task.input.prompt or cmd)", c.Name)
		return &Result{ExitCode: 1, Err: err}, err
	}
	full := body
	if c.SkillPrefix != "" {
		full = c.SkillPrefix + "\n\n" + body
	}

	in := make(map[string]string, len(input)+2)
	for k, v := range input {
		in[k] = v
	}
	in["skill_prompt"] = full
	in["skill_prefix"] = c.SkillPrefix

	ic := c
	ic.Adapter = innerName
	if innerName == "llm" {
		ic.Cmd = skillPromptKey
	}
	return inner.Run(ctx, ic, in)
}
