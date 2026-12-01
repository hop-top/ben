package spec

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Suite kinds. The zero value (kind absent) is the benchmark kind, so
// suites written before kinds existed load unchanged.
const (
	KindBenchmark = "benchmark"
	KindSkillEval = "skill-eval"
)

// AdapterSkillPrompt is the built-in adapter that varies the prompt prefix
// (skill injected vs control) around an inner model adapter.
const AdapterSkillPrompt = "skill-prompt"

// Skill is the skill under evaluation (kind: skill-eval). Exactly one of
// File (path relative to the suite file) or Content gives the text injected
// ahead of each eval prompt in the "skill" state. Load resolves File into
// Content.
type Skill struct {
	Name    string `yaml:"name"`
	Version string `yaml:"version"`
	File    string `yaml:"file"`
	Content string `yaml:"content"`
}

// EvalCase is one adversarial case: a prompt, the trap it sets, the prose
// description of the expected output, and the assertions checked against the
// model's response. Shape follows cc-skills' evals.json.
type EvalCase struct {
	ID             string   `yaml:"id"`
	Name           string   `yaml:"name"`
	Prompt         string   `yaml:"prompt"`
	Trap           string   `yaml:"trap"`
	ExpectedOutput string   `yaml:"expected_output"`
	Files          []string `yaml:"files"`
	// Resolved holds Files read at load (not part of the YAML); see
	// FullPrompt.
	Resolved   []EvalFile  `yaml:"-"`
	Assertions []Assertion `yaml:"assertions"`
}

// Assertion is one prose assertion about a response. In YAML it is either a
// bare string or a mapping {id, text}. A missing ID is filled in as
// "<evalID>.<n>" (1-based) at validation.
type Assertion struct {
	ID   string `yaml:"id"`
	Text string `yaml:"text"`
}

// UnmarshalYAML accepts a scalar string or a {id, text} mapping.
func (a *Assertion) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		a.Text = n.Value
		return nil
	}
	type plain Assertion
	var p plain
	if err := n.Decode(&p); err != nil {
		return err
	}
	*a = Assertion(p)
	return nil
}

// EffectiveKind returns the suite kind, defaulting to KindBenchmark.
func (s *Spec) EffectiveKind() string {
	if s.Kind == "" {
		return KindBenchmark
	}
	return s.Kind
}

// resolveSkill reads Skill.File (relative to baseDir) into Skill.Content.
func (s *Spec) resolveSkill(baseDir string) error {
	if s.Skill == nil || s.Skill.File == "" {
		return nil
	}
	if s.Skill.Content != "" {
		return fmt.Errorf("skill: set either file or content, not both")
	}
	p := s.Skill.File
	if !filepath.IsAbs(p) {
		p = filepath.Join(baseDir, p)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return fmt.Errorf("skill: read %s: %w", s.Skill.File, err)
	}
	s.Skill.Content = string(b)
	return nil
}

// validateKind checks the kind field and, for skill-eval, the pack.
func (s *Spec) validateKind() error {
	switch s.Kind {
	case "", KindBenchmark:
		return nil
	case KindSkillEval:
		return s.validateSkillEval()
	}
	return fmt.Errorf("unknown kind %q (valid: %s, %s)", s.Kind, KindBenchmark, KindSkillEval)
}

func (s *Spec) validateSkillEval() error {
	if s.Skill == nil || s.Skill.Name == "" {
		return fmt.Errorf("kind skill-eval: missing required field: skill.name")
	}
	if s.Skill.Content == "" && s.Skill.File == "" {
		return fmt.Errorf("kind skill-eval: skill needs file or content")
	}
	if len(s.Evals) == 0 {
		return fmt.Errorf("kind skill-eval: missing required field: evals (must have at least one)")
	}
	seen := map[string]bool{}
	for i := range s.Evals {
		e := &s.Evals[i]
		if strings.TrimSpace(e.ID) == "" {
			return fmt.Errorf("evals[%d]: missing id", i)
		}
		if seen[e.ID] {
			return fmt.Errorf("evals[%d]: duplicate eval id %q", i, e.ID)
		}
		seen[e.ID] = true
		if strings.TrimSpace(e.Prompt) == "" {
			return fmt.Errorf("evals[%d]: missing prompt", i)
		}
		if len(e.Assertions) == 0 {
			return fmt.Errorf("evals[%d]: no assertions (need at least one)", i)
		}
		ids := map[string]bool{}
		for j := range e.Assertions {
			a := &e.Assertions[j]
			if strings.TrimSpace(a.Text) == "" {
				return fmt.Errorf("evals[%d].assertions[%d]: empty assertion text", i, j)
			}
			if a.ID == "" {
				a.ID = fmt.Sprintf("%s.%d", e.ID, j+1)
			}
			if ids[a.ID] {
				return fmt.Errorf("evals[%d].assertions[%d]: duplicate assertion id %q", i, j, a.ID)
			}
			ids[a.ID] = true
		}
	}
	// Defaults: a skill-eval suite is scored on accuracy, higher is better.
	if s.Scorer.Strategy == "" {
		s.Scorer.Strategy = "single:accuracy:desc"
	}
	if len(s.Metrics) == 0 {
		s.Metrics = []string{"accuracy", "latency_ms"}
	}
	for _, c := range s.Candidates {
		if c.Adapter != AdapterSkillPrompt {
			return fmt.Errorf("candidate %q: kind skill-eval needs adapter skill-prompt, got %q", c.Name, c.Adapter)
		}
	}
	return nil
}

// Skill states, the skill-prompt matrix axis.
const (
	StateSkill   = "skill"   // skill content injected as prompt prefix
	StateControl = "control" // empty prefix
)

// isPluginInner reports whether inner names something other than the
// built-in llm adapter (a cli or binary-plugin adapter, which honour env).
func isPluginInner(inner string) bool { return inner != "" && inner != "llm" }

// expandSkillPrompt replaces every adapter: skill-prompt candidate with one
// candidate per skill state, named "<name>/<state>", in declaration order
// (candidate-major, state-minor). Model, inner adapter and every other field
// carry to each cell, so a suite sweeps (model x skill-state) by listing
// models. Candidates of other adapters pass through untouched.
func (s *Spec) expandSkillPrompt() error {
	var out []Candidate
	for _, c := range s.Candidates {
		if c.Adapter != AdapterSkillPrompt {
			out = append(out, c)
			continue
		}
		if s.Skill == nil || (s.Skill.Content == "" && s.Skill.File == "") {
			return fmt.Errorf("candidate %q: adapter skill-prompt needs a top-level skill block (file or content)", c.Name)
		}
		if c.Inner == "" {
			c.Inner = "llm"
		}
		if c.Inner == "eva" || c.Inner == AdapterSkillPrompt {
			return fmt.Errorf("candidate %q: inner adapter %q is not allowed (use llm, cli or a plugin adapter)", c.Name, c.Inner)
		}
		states := c.SkillStates
		if len(states) == 0 {
			states = []string{StateSkill, StateControl}
		}
		seen := map[string]bool{}
		for _, st := range states {
			if st != StateSkill && st != StateControl {
				return fmt.Errorf("candidate %q: skill_states: unknown state %q (valid: %s, %s)", c.Name, st, StateSkill, StateControl)
			}
			if seen[st] {
				return fmt.Errorf("candidate %q: skill_states: duplicate state %q", c.Name, st)
			}
			seen[st] = true
			cell := c
			cell.Name = c.Name + "/" + st
			cell.SkillStates = nil
			cell.SkillState = st
			if st == StateSkill {
				cell.SkillPrefix = s.Skill.Content
			}
			out = append(out, cell)
		}
	}
	s.Candidates = out
	return nil
}
