// Package spec loads and validates ben suite spec files.
package spec

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
	"hop.top/ben/internal/clierr"
)

// Spec is a ben suite specification.
type Spec struct {
	// Kind selects the suite flavour: "" or "benchmark" (default) or
	// "skill-eval". See EffectiveKind.
	Kind        string         `yaml:"kind"`
	Name        string         `yaml:"name"`
	Description string         `yaml:"description"`
	Version     int            `yaml:"version"`
	Task        Task           `yaml:"task"`
	Candidates  []Candidate    `yaml:"candidates"`
	Metrics     []string       `yaml:"metrics"`
	Scorer      Scorer         `yaml:"scorer"`
	Registry    RegistryConfig `yaml:"registry"`

	// Repetition. Repeat is measured runs per candidate (0/absent = 1), Warmup
	// is discarded runs before them, Aggregate picks the value candidates are
	// kept per metric: mean (default), median or p95. Candidates run sequentially.
	Repeat    int    `yaml:"repeat"`
	Warmup    int    `yaml:"warmup"`
	Aggregate string `yaml:"aggregate"`

	// Skill-eval kind only: the skill under test and its adversarial cases.
	Skill *Skill     `yaml:"skill"`
	Evals []EvalCase `yaml:"evals"`
	// EvalsFile is a cc-skills evals.json (path relative to the suite
	// file), lowered into Evals at Load. Exclusive with inline evals.
	EvalsFile string `yaml:"evals_file"`
}

// Task describes the benchmark prompt and its inputs.
type Task struct {
	Prompt string            `yaml:"prompt"`
	Input  map[string]string `yaml:"input"`
}

// Inputs returns the values candidates see as {{input.<key>}}: Input plus
// Prompt (its own placeholders expanded) under the key "prompt", unless
// Input sets that key itself. The result is a copy.
func (t Task) Inputs() map[string]string {
	in := make(map[string]string, len(t.Input)+1)
	if t.Prompt != "" {
		in["prompt"] = Template(t.Prompt, t.Input)
	}
	for k, v := range t.Input {
		in[k] = v
	}
	return in
}

// Candidate is one approach being benchmarked.
type Candidate struct {
	Name    string `yaml:"name"`
	Adapter string `yaml:"adapter"`
	Cmd     string `yaml:"cmd"`
	Model   string `yaml:"model"`

	// Args, when non-nil (cli adapter), switches to argv form: Cmd is the
	// program, run directly with these args and no shell.
	Args []string `yaml:"args"`

	// Prepare (cli adapter) is a shell command run before every run,
	// warmups included, and not timed. A non-zero exit aborts the candidate.
	Prepare string `yaml:"prepare"`
	// InputFile (cli adapter) is a path whose contents are piped to the
	// command's stdin. {{input.*}} is expanded.
	InputFile string `yaml:"input_file"`

	// Env (cli and plugin adapters) sets environment variables on the child
	// (and on prepare). Values are {{input.*}}-expanded, keys are not. By
	// default they overlay ben's own environment and win on conflict.
	Env map[string]string `yaml:"env"`
	// ClearEnv makes the child's environment exactly Env: nothing is
	// inherited from ben and nothing is added (PATH included). Command lookup
	// still uses ben's PATH.
	ClearEnv bool `yaml:"clear_env"`

	// Eva adapter: chat/agent target configuration. Each maps to the
	// matching `eva run` flag and is emitted only when set.
	Target    string `yaml:"target"`      // --target (agent URL)
	Provider  string `yaml:"provider"`    // --provider (openai|anthropic)
	BaseURL   string `yaml:"base_url"`    // --base-url
	APIKeyEnv string `yaml:"api_key_env"` // --api-key-env (env var name)
	// Plugin is a path to an eva plugin file (--plugin).
	Plugin string `yaml:"plugin"`

	// skill-prompt adapter. Inner names the model adapter that receives the
	// prefixed prompt (default "llm"). SkillStates is the matrix axis
	// (skill, control; default both): Load expands one candidate into one
	// per state, named "<name>/<state>", and consumes the field. SkillState
	// and SkillPrefix are set on those expanded candidates.
	Inner       string   `yaml:"inner"`
	SkillStates []string `yaml:"skill_states"`
	SkillState  string   `yaml:"-"`
	SkillPrefix string   `yaml:"-"`

	// Endpoint (llm adapter) names the provider, URL and model explicitly.
	// Absent: the provider is guessed from the model prefix (claude*, gpt*)
	// and the public cloud URLs are used.
	Endpoint *Endpoint `yaml:"endpoint"`
	// Generation parameters (llm adapter). Nil = default (max_tokens 4096;
	// temperature and top_p are left to the server).
	MaxTokens   *int     `yaml:"max_tokens"`
	Temperature *float64 `yaml:"temperature"`
	TopP        *float64 `yaml:"top_p"`
	// Timeout (llm adapter) bounds one request incl. the whole stream, as a
	// Go duration ("90s", "10m"). Empty = 120s.
	Timeout string `yaml:"timeout"`
}

// Endpoint locates an LLM API for the llm adapter.
type Endpoint struct {
	// Provider is the wire protocol: "openai" (chat completions) or
	// "anthropic" (messages). Required.
	Provider string `yaml:"provider"`
	// BaseURL: openai => {base_url}/chat/completions; anthropic =>
	// {base_url}/v1/messages, or {base_url}/messages when base_url already
	// ends in /v1. Empty = the provider's public cloud URL.
	BaseURL string `yaml:"base_url"`
	// Model is the model id sent to the server. Empty = candidate model, then
	// candidate name.
	Model string `yaml:"model"`
	// APIKeyEnv names the env var holding the key. Empty: cloud default URL
	// uses the provider's usual var (ANTHROPIC_API_KEY / OPENAI_API_KEY);
	// a custom base_url sends no credentials.
	APIKeyEnv string `yaml:"api_key_env"`
}

// Scorer configures how candidates are ranked.
type Scorer struct {
	Strategy string             `yaml:"strategy"`
	Weights  map[string]float64 `yaml:"weights"`
}

// RegistryConfig controls optional push/pull to shared registry.
type RegistryConfig struct {
	Push bool `yaml:"push"`
}

// Load reads a YAML spec file from path and validates required fields.
func Load(path string) (*Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("spec: read %s: %w", path, err)
	}
	var s Spec
	if err := yaml.Unmarshal(data, &s); err != nil {
		if strings.Contains(err.Error(), yamlColonMsg) {
			line, text := yamlErrLine(err, data)
			return nil, clierr.YAMLColon(path, line, text, err.Error())
		}
		return nil, fmt.Errorf("spec: parse %s: %w", path, err)
	}
	if err := s.resolveSkill(filepath.Dir(path)); err != nil {
		return nil, fmt.Errorf("spec: %w", err)
	}
	if err := s.loadEvalsFile(filepath.Dir(path)); err != nil {
		return nil, fmt.Errorf("spec: %w", err)
	}
	if err := s.resolveEvalFiles(s.evalsBaseDir(filepath.Dir(path))); err != nil {
		return nil, fmt.Errorf("spec: %w", err)
	}
	if err := s.expandSkillPrompt(); err != nil {
		return nil, fmt.Errorf("spec: %w", err)
	}
	if err := validate(&s); err != nil {
		return nil, fmt.Errorf("spec: %w", err)
	}
	return &s, nil
}

// yamlColonMsg is yaml.v3's error text for an unquoted ": " inside a plain
// scalar, e.g. `cmd: echo foo: bar`.
const yamlColonMsg = "mapping values are not allowed in this context"

var yamlLineRe = regexp.MustCompile(`line (\d+):`)

// yamlErrLine extracts the 1-based line from a yaml error and returns it
// with that source line's text; (0, "") when absent.
func yamlErrLine(err error, data []byte) (int, string) {
	m := yamlLineRe.FindStringSubmatch(err.Error())
	if m == nil {
		return 0, ""
	}
	n, _ := strconv.Atoi(m[1])
	lines := strings.Split(string(data), "\n")
	if n < 1 || n > len(lines) {
		return n, ""
	}
	return n, lines[n-1]
}

func validate(s *Spec) error {
	if err := s.validateKind(); err != nil {
		return err
	}
	if s.Name == "" {
		return fmt.Errorf("missing required field: name")
	}
	if len(s.Candidates) == 0 {
		return fmt.Errorf("missing required field: candidates (must have at least one)")
	}
	if s.Repeat < 0 {
		return fmt.Errorf("repeat must be >= 0, got %d", s.Repeat)
	}
	if s.Warmup < 0 {
		return fmt.Errorf("warmup must be >= 0, got %d", s.Warmup)
	}
	switch s.Aggregate {
	case "", "median", "mean", "p95":
	default:
		return fmt.Errorf("aggregate must be median, mean or p95, got %q", s.Aggregate)
	}
	for i, c := range s.Candidates {
		if c.Name == "" {
			return fmt.Errorf("candidate[%d]: missing name", i)
		}
		if c.Adapter == "" {
			return fmt.Errorf("candidate %q: missing adapter", c.Name)
		}
		if err := c.validateEnv(); err != nil {
			return fmt.Errorf("candidate %q: %w", c.Name, err)
		}
		if err := validateLLM(c); err != nil {
			return err
		}
	}
	return nil
}

func validateLLM(c Candidate) error {
	if c.Endpoint != nil && c.Endpoint.Provider == "" {
		return fmt.Errorf("candidate %q: endpoint.provider is required", c.Name)
	}
	if c.Timeout != "" {
		d, err := time.ParseDuration(c.Timeout)
		if err != nil || d <= 0 {
			return fmt.Errorf("candidate %q: timeout must be a positive duration like 90s, got %q", c.Name, c.Timeout)
		}
	}
	if c.MaxTokens != nil && *c.MaxTokens <= 0 {
		return fmt.Errorf("candidate %q: max_tokens must be > 0, got %d", c.Name, *c.MaxTokens)
	}
	if c.TopP != nil && (*c.TopP < 0 || *c.TopP > 1) {
		return fmt.Errorf("candidate %q: top_p must be in [0,1], got %g", c.Name, *c.TopP)
	}
	if c.Temperature != nil && *c.Temperature < 0 {
		return fmt.Errorf("candidate %q: temperature must be >= 0, got %g", c.Name, *c.Temperature)
	}
	return nil
}

// validateEnv checks env keys/values and that the adapter honours env.
func (c Candidate) validateEnv() error {
	if len(c.Env) == 0 && !c.ClearEnv {
		return nil
	}
	if c.Adapter == "eva" || c.Adapter == "llm" || (c.Adapter == AdapterSkillPrompt && c.Inner != "cli" && !isPluginInner(c.Inner)) {
		return fmt.Errorf("env/clear_env are not supported by the %s adapter", c.Adapter)
	}
	for k, v := range c.Env {
		switch {
		case k == "":
			return fmt.Errorf("env: empty key")
		case strings.ContainsAny(k, "=\x00"):
			return fmt.Errorf("env: invalid key %q (must not contain '=' or NUL)", k)
		case strings.Contains(v, "\x00"):
			return fmt.Errorf("env: value of %q contains NUL", k)
		}
	}
	return nil
}

// ChildEnv returns the environment for the candidate's child process, built
// from parent (os.Environ form) and Env with values template-expanded. It
// returns nil (inherit) when the candidate sets neither env nor clear_env.
// With ClearEnv the result is non-nil even when empty.
func (c Candidate) ChildEnv(parent []string, input map[string]string) []string {
	if len(c.Env) == 0 && !c.ClearEnv {
		return nil
	}
	env := make([]string, 0, len(parent)+len(c.Env))
	if !c.ClearEnv {
		for _, kv := range parent {
			k, _, _ := strings.Cut(kv, "=")
			if _, over := c.Env[k]; !over {
				env = append(env, kv)
			}
		}
	}
	keys := make([]string, 0, len(c.Env))
	for k := range c.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, k+"="+Template(c.Env[k], input))
	}
	return env
}

// Template expands {{input.KEY}} placeholders in tmpl using the provided input map.
func Template(tmpl string, input map[string]string) string {
	pairs := make([]string, 0, 2*len(input))
	for k, v := range input {
		pairs = append(pairs, "{{input."+k+"}}", v)
	}
	// One pass: a placeholder inside a value stays literal.
	return strings.NewReplacer(pairs...).Replace(tmpl)
}

// FromFlags holds values supplied via inline CLI flags (--task, --candidates, etc.).
type FromFlags struct {
	Task       string
	Candidates []string // name=adapter:cmd or just name for path-based lookup
	Metrics    []string
	Scorer     string
	Input      map[string]string
	Repeat     int
	Warmup     int
	Aggregate  string
}

// ToSpec converts inline flag values into a Spec. Candidates format:
// "name,adapter,cmd" or simple "name" (adapter defaults to "cli", cmd = name).
func (f *FromFlags) ToSpec() (*Spec, error) {
	if f.Task == "" && len(f.Candidates) == 0 {
		return nil, fmt.Errorf("fromflags: --task or --candidates required")
	}

	candidates := make([]Candidate, 0, len(f.Candidates))
	for _, raw := range f.Candidates {
		parts := strings.SplitN(raw, ",", 3)
		c := Candidate{
			Name:    parts[0],
			Adapter: "cli",
			Cmd:     parts[0],
		}
		if len(parts) >= 2 {
			c.Adapter = parts[1]
		}
		if len(parts) >= 3 {
			c.Cmd = parts[2]
		}
		candidates = append(candidates, c)
	}

	scorerStrategy := f.Scorer
	scorerWeights := map[string]float64{}
	if pairs, ok := strings.CutPrefix(f.Scorer, "weighted:"); ok {
		scorerStrategy = "weighted"
		for pair := range strings.SplitSeq(pairs, ",") {
			kv := strings.SplitN(pair, "=", 2)
			if len(kv) != 2 {
				continue
			}
			var w float64
			if _, err := fmt.Sscanf(kv[1], "%f", &w); err == nil {
				scorerWeights[kv[0]] = w
			}
		}
	}

	input := f.Input
	if input == nil {
		input = map[string]string{}
	}

	s := &Spec{
		Name: "inline",
		Task: Task{
			Prompt: f.Task,
			Input:  input,
		},
		Candidates: candidates,
		Metrics:    f.Metrics,
		Scorer: Scorer{
			Strategy: scorerStrategy,
			Weights:  scorerWeights,
		},
		Version:   1,
		Repeat:    f.Repeat,
		Warmup:    f.Warmup,
		Aggregate: f.Aggregate,
	}

	if len(s.Candidates) == 0 {
		return nil, fmt.Errorf("fromflags: no candidates specified")
	}

	return s, nil
}
