// Command ben-adapter-ibr runs the ibr GitHub issues benchmark harness
// (examples/ibr/github_issues_multi_pages) and returns its normalized
// result over the ben plugin protocol.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"hop.top/ben/internal/ghbench"
)

const (
	defaultRunClass = "cold"
	defaultRepo     = "octo-org/platform"
	defaultKind     = "issues"
	defaultPages    = 3
	defaultRepeat   = 5
)

type candidate struct {
	Name    string `json:"name"`
	Adapter string `json:"adapter"`
	Cmd     string `json:"cmd"`
	Model   string `json:"model"`
}

type adapterRequest struct {
	Action    string         `json:"action"`
	Candidate candidate      `json:"candidate"`
	Input     map[string]any `json:"input"`
}

type adapterResponse struct {
	Metrics    map[string]float64 `json:"metrics"`
	Output     string             `json:"output"`
	Directions map[string]string  `json:"directions,omitempty"`
}

type benchmarkOptions struct {
	RunClass string
	Repo     string
	Kind     string
	Pages    int
	Repeat   int
	// ValueAttrs passes ibr --value-attrs (opt-in; datetime/value/data-* kept in the DOM view).
	ValueAttrs bool
	// MaxLLMCalls hard-caps plan + extract LLM calls in the harness; 0 = unlimited.
	MaxLLMCalls int
}

func main() {
	req, err := decodeRequest(os.Stdin)
	if err != nil {
		failf("decode request: %v", err)
	}
	if req.Action != "run" {
		failf("unsupported action %q", req.Action)
	}

	opts, err := requestOptions(req)
	if err != nil {
		failf("request options: %v", err)
	}

	cwd, err := os.Getwd()
	if err != nil {
		failf("getwd: %v", err)
	}
	exampleDir, err := resolveExampleDir(cwd, os.Getenv("BEN_IBR_EXAMPLE_DIR"))
	if err != nil {
		failf("resolve example dir: %v", err)
	}

	outputBase, cleanup, err := newOutputBase()
	if err != nil {
		failf("create output dir: %v", err)
	}
	defer cleanup()

	if err := runBenchmark(exampleDir, opts, outputBase, os.Getenv("BEN_IBR_NODE_BIN"), os.Getenv("BEN_IBR_BIN"), os.Getenv("BEN_IBR_COMMIT")); err != nil {
		failf("%v", err)
	}

	raw, result, err := readBenchmarkResult(outputBase)
	if err != nil {
		failf("read benchmark result: %v", err)
	}

	resp := adapterResponse{Metrics: cloneMetrics(result.Metrics), Output: string(raw)}
	resp.Metrics["pages_scraped"] = float64(result.PagesScraped)
	resp.Directions = ghbench.Directions()
	if err := json.NewEncoder(os.Stdout).Encode(resp); err != nil {
		failf("encode response: %v", err)
	}
}

func decodeRequest(r io.Reader) (*adapterRequest, error) {
	var req adapterRequest
	if err := json.NewDecoder(r).Decode(&req); err != nil {
		return nil, err
	}
	return &req, nil
}

func requestOptions(req *adapterRequest) (benchmarkOptions, error) {
	opts := benchmarkOptions{
		RunClass: defaultRunClass,
		Repo:     defaultRepo,
		Kind:     defaultKind,
		Pages:    defaultPages,
		Repeat:   defaultRepeat,
	}

	applyInputMap(&opts, req.Input)
	if err := applyCandidateFlags(&opts, req.Candidate.Cmd); err != nil {
		return benchmarkOptions{}, err
	}

	switch opts.RunClass {
	case "cold", "warm", "repeat-n":
	default:
		return benchmarkOptions{}, fmt.Errorf("run-class must be cold, warm or repeat-n, got %q", opts.RunClass)
	}
	if opts.Kind != "issues" && opts.Kind != "pulls" {
		return benchmarkOptions{}, fmt.Errorf("kind must be issues or pulls, got %q", opts.Kind)
	}
	if opts.Pages < 1 {
		return benchmarkOptions{}, errors.New("pages must be >= 1")
	}
	if opts.Repeat < 1 {
		return benchmarkOptions{}, errors.New("repeat must be >= 1")
	}
	return opts, nil
}

func applyInputMap(opts *benchmarkOptions, input map[string]any) {
	for key, raw := range input {
		switch key {
		case "run_class":
			if v, ok := raw.(string); ok && v != "" {
				opts.RunClass = v
			}
		case "repo":
			if v, ok := raw.(string); ok && v != "" {
				opts.Repo = v
			}
		case "kind":
			if v, ok := raw.(string); ok && v != "" {
				opts.Kind = v
			}
		case "pages":
			if v, ok := intValue(raw); ok {
				opts.Pages = v
			}
		case "repeat":
			if v, ok := intValue(raw); ok {
				opts.Repeat = v
			}
		case "max_llm_calls":
			if v, ok := intValue(raw); ok {
				opts.MaxLLMCalls = v
			}
		case "value_attrs":
			switch v := raw.(type) {
			case bool:
				opts.ValueAttrs = v
			case string:
				opts.ValueAttrs = v == "true" || v == "1"
			}
		}
	}
}

func applyCandidateFlags(opts *benchmarkOptions, cmd string) error {
	tokens := strings.Fields(cmd)
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		if !strings.HasPrefix(token, "--") {
			return fmt.Errorf("candidate cmd must contain only --flag args, got %q", token)
		}
		if token == "--value-attrs" {
			opts.ValueAttrs = true
			continue
		}
		key, value, inline := strings.Cut(token, "=")
		if !inline {
			if i+1 >= len(tokens) {
				return fmt.Errorf("flag %q missing value", key)
			}
			i++
			value = tokens[i]
		}

		switch key {
		case "--mode":
			if value != "fixtures" {
				return fmt.Errorf("mode must be fixtures (ibr harness has no live mode), got %q", value)
			}
		case "--run-class":
			opts.RunClass = value
		case "--repo":
			opts.Repo = value
		case "--kind":
			opts.Kind = value
		case "--pages", "--repeat", "--max-llm-calls":
			n, err := strconv.Atoi(value)
			if err != nil {
				return fmt.Errorf("parse %s %q: %w", key, value, err)
			}
			switch key {
			case "--pages":
				opts.Pages = n
			case "--repeat":
				opts.Repeat = n
			default:
				opts.MaxLLMCalls = n
				if n < 1 {
					return fmt.Errorf("--max-llm-calls must be >= 1, got %d", n)
				}
			}
		default:
			return fmt.Errorf("unsupported flag %q", key)
		}
	}
	return nil
}

func intValue(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case string:
		n, err := strconv.Atoi(v)
		return n, err == nil
	}
	return 0, false
}

func resolveExampleDir(startDir, envOverride string) (string, error) {
	if envOverride != "" {
		return validateExampleDir(envOverride)
	}
	if v, err := validateExampleDir(startDir); err == nil {
		return v, nil
	}
	dir := startDir
	for {
		if v, err := validateExampleDir(filepath.Join(dir, "examples", "ibr", "github_issues_multi_pages")); err == nil {
			return v, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", errors.New("examples/ibr/github_issues_multi_pages not found from cwd; set BEN_IBR_EXAMPLE_DIR")
}

func validateExampleDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(filepath.Join(abs, "package.json"))
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s/package.json is a directory", abs)
	}
	if _, err := os.Stat(filepath.Join(abs, "src", "ibr-benchmark.ts")); err != nil {
		return "", err
	}
	return abs, nil
}

func newOutputBase() (string, func(), error) {
	tempDir, err := os.MkdirTemp("", "ben-ibr-adapter-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() {
		if os.Getenv("BEN_IBR_KEEP_OUTPUT") != "" {
			return
		}
		_ = os.RemoveAll(tempDir)
	}
	return filepath.Join(tempDir, "benchmark-output"), cleanup, nil
}

func harnessArgs(opts benchmarkOptions, outputBase, ibrBin, ibrCommit string) []string {
	args := []string{
		"--experimental-strip-types",
		"src/ibr-benchmark.ts",
		"--mode", "fixtures",
		"--run-class", opts.RunClass,
		"--repeat", strconv.Itoa(opts.Repeat),
		"--repo", opts.Repo,
		"--kind", opts.Kind,
		"--pages", strconv.Itoa(opts.Pages),
		"--output", outputBase,
	}
	if ibrBin != "" {
		args = append(args, "--ibr-bin", ibrBin)
	}
	if opts.ValueAttrs {
		args = append(args, "--value-attrs")
	}
	if opts.MaxLLMCalls > 0 {
		args = append(args, "--max-llm-calls", strconv.Itoa(opts.MaxLLMCalls))
	}
	if ibrCommit != "" {
		args = append(args, "--ibr-commit", ibrCommit)
	}
	return args
}

func runBenchmark(exampleDir string, opts benchmarkOptions, outputBase, nodeBinOverride, ibrBin, ibrCommit string) error {
	nodeBin := nodeBinOverride
	if nodeBin == "" {
		nodeBin = "node"
	}
	cmd := exec.Command(nodeBin, harnessArgs(opts, outputBase, ibrBin, ibrCommit)...)
	cmd.Dir = exampleDir
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("run ibr benchmark: %w\n%s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func readBenchmarkResult(outputBase string) ([]byte, *ghbench.Result, error) {
	raw, err := os.ReadFile(outputBase + ".json")
	if err != nil {
		return nil, nil, err
	}
	result, err := ghbench.DecodeResult(raw)
	if err != nil {
		return nil, nil, err
	}
	return raw, result, nil
}

func cloneMetrics(metrics map[string]float64) map[string]float64 {
	cloned := make(map[string]float64, len(metrics)+1)
	for k, v := range metrics {
		cloned[k] = v
	}
	return cloned
}

func failf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "ben-adapter-ibr: "+format+"\n", args...)
	os.Exit(1)
}
