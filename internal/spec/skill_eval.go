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
	ID             string      `yaml:"id"`
	Name           string      `yaml:"name"`
	Prompt         string      `yaml:"prompt"`
	Trap           string      `yaml:"trap"`
	ExpectedOutput string      `yaml:"expected_output"`
	Files          []string    `yaml:"files"`
	Assertions     []Assertion `yaml:"assertions"`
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
	for _, c := range s.Candidates {
		if c.Adapter != AdapterSkillPrompt {
			return fmt.Errorf("candidate %q: kind skill-eval needs adapter skill-prompt, got %q", c.Name, c.Adapter)
		}
	}
	return nil
}
