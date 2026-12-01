package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CCSkillsFile is a cc-skills evals.json, lowered to ben's types. The
// upstream file is read unmodified. Accepted shapes (all seen in the wild):
//
//	{"skill_name": "...", "metadata": {...}, "evals": [ <eval>... ]}
//	[ <eval>... ]
//
// <eval> = {id (number|string), prompt, [name], [trap], [expected_output],
// [files (list|null)], assertions: [ string | {id, description|text, ...} ]}.
// Unknown fields are ignored so upstream can grow the schema.
type CCSkillsFile struct {
	SkillName string
	Evals     []EvalCase
}

// LoadCCSkills reads and structurally validates a cc-skills evals.json. The
// validation is hand-written (no JSON Schema dependency): every error names
// the offending path, e.g. "evals[3].assertions[1]: ...".
func LoadCCSkills(path string) (*CCSkillsFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("evals.json: read %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var top any
	if err := dec.Decode(&top); err != nil {
		return nil, fmt.Errorf("evals.json: parse %s: %w", path, err)
	}
	f, err := lowerCCSkills(top)
	if err != nil {
		return nil, fmt.Errorf("evals.json: %s: %w", path, err)
	}
	return f, nil
}

func lowerCCSkills(top any) (*CCSkillsFile, error) {
	f := &CCSkillsFile{}
	var list any
	switch t := top.(type) {
	case []any:
		list = t
	case map[string]any:
		if v, ok := t["skill_name"]; ok && v != nil {
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("skill_name: must be a string")
			}
			f.SkillName = s
		}
		v, ok := t["evals"]
		if !ok {
			return nil, fmt.Errorf("evals: missing")
		}
		list = v
	default:
		return nil, fmt.Errorf("top level must be an object or a list")
	}
	items, ok := list.([]any)
	if !ok {
		return nil, fmt.Errorf("evals: must be a list")
	}
	for i, it := range items {
		e, err := lowerCCEval(it)
		if err != nil {
			return nil, fmt.Errorf("evals[%d]%s", i, err)
		}
		f.Evals = append(f.Evals, e)
	}
	return f, nil
}

// lowerCCEval errors are suffix-style: ": msg" or ".field: msg", so the
// caller prepends the evals[i] path.
func lowerCCEval(v any) (EvalCase, error) {
	var e EvalCase
	m, ok := v.(map[string]any)
	if !ok {
		return e, fmt.Errorf(": must be an object")
	}
	raw, ok := m["id"]
	if !ok {
		return e, fmt.Errorf(".id: missing")
	}
	switch id := raw.(type) {
	case json.Number:
		e.ID = id.String()
	case string:
		e.ID = id
	default:
		return e, fmt.Errorf(".id: must be a number or string")
	}
	str := func(key string, required bool) (string, error) {
		raw, ok := m[key]
		if !ok || raw == nil {
			if required {
				return "", fmt.Errorf(".%s: missing", key)
			}
			return "", nil
		}
		s, ok := raw.(string)
		if !ok {
			return "", fmt.Errorf(".%s: must be a string", key)
		}
		return s, nil
	}
	var err error
	if e.Prompt, err = str("prompt", true); err != nil {
		return e, err
	}
	if e.Name, err = str("name", false); err != nil {
		return e, err
	}
	if e.Trap, err = str("trap", false); err != nil {
		return e, err
	}
	if e.ExpectedOutput, err = str("expected_output", false); err != nil {
		return e, err
	}
	if raw, ok := m["files"]; ok && raw != nil {
		l, ok := raw.([]any)
		if !ok {
			return e, fmt.Errorf(".files: must be a list of strings")
		}
		for j, f := range l {
			s, ok := f.(string)
			if !ok {
				return e, fmt.Errorf(".files[%d]: must be a string", j)
			}
			e.Files = append(e.Files, s)
		}
	}
	raw, ok = m["assertions"]
	if !ok || raw == nil {
		return e, fmt.Errorf(".assertions: missing")
	}
	l, ok := raw.([]any)
	if !ok {
		return e, fmt.Errorf(".assertions: must be a list")
	}
	for j, a := range l {
		as, err := lowerCCAssertion(e.ID, j, a)
		if err != nil {
			return e, fmt.Errorf(".assertions[%d]: %w", j, err)
		}
		e.Assertions = append(e.Assertions, as)
	}
	return e, nil
}

// lowerCCAssertion accepts a bare string or an object with description
// (cc-skills) or text, plus an optional id. A missing id becomes
// "<evalID>.<n>".
func lowerCCAssertion(evalID string, j int, v any) (Assertion, error) {
	var a Assertion
	switch t := v.(type) {
	case string:
		a.Text = t
	case map[string]any:
		for _, k := range []string{"description", "text"} {
			if s, ok := t[k].(string); ok && strings.TrimSpace(s) != "" {
				a.Text = s
				break
			}
		}
		if a.Text == "" {
			return a, fmt.Errorf("object needs description or text")
		}
		switch id := t["id"].(type) {
		case string:
			a.ID = id
		case json.Number:
			a.ID = id.String()
		}
	default:
		return a, fmt.Errorf("must be a string or an object")
	}
	if a.ID == "" {
		a.ID = fmt.Sprintf("%s.%d", evalID, j+1)
	}
	return a, nil
}

// loadEvalsFile lowers Spec.EvalsFile (path relative to baseDir) into
// Spec.Evals, and defaults skill.name to the file's skill_name.
func (s *Spec) loadEvalsFile(baseDir string) error {
	if s.EvalsFile == "" {
		return nil
	}
	if len(s.Evals) > 0 {
		return fmt.Errorf("set either evals_file or inline evals, not both")
	}
	p := s.EvalsFile
	if !filepath.IsAbs(p) {
		p = filepath.Join(baseDir, p)
	}
	f, err := LoadCCSkills(p)
	if err != nil {
		return err
	}
	s.Evals = f.Evals
	if s.Skill != nil && s.Skill.Name == "" {
		s.Skill.Name = f.SkillName
	}
	return nil
}

// evalsBaseDir is the pack dir eval `files` resolve against: the directory
// of evals_file, else the suite dir.
func (s *Spec) evalsBaseDir(suiteDir string) string {
	if s.EvalsFile == "" {
		return suiteDir
	}
	p := s.EvalsFile
	if !filepath.IsAbs(p) {
		p = filepath.Join(suiteDir, p)
	}
	return filepath.Dir(p)
}
