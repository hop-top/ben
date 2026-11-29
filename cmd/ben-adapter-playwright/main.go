package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	defaultMode  = "fixtures"
	defaultRepo  = "octo-org/platform"
	defaultKind  = "issues"
	defaultPages = 3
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
	Metrics map[string]float64 `json:"metrics"`
	Output  string             `json:"output"`
}

type benchmarkOptions struct {
	Mode  string
	Repo  string
	Kind  string
	Pages int
}

type benchmarkResult struct {
	Mode         string             `json:"mode"`
	PagesScraped int                `json:"pages_scraped"`
	Metrics      map[string]float64 `json:"metrics"`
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

	exampleDir, err := resolveExampleDir(cwd, os.Getenv("BEN_PLAYWRIGHT_EXAMPLE_DIR"))
	if err != nil {
		failf("resolve example dir: %v", err)
	}

	outputBase, cleanup, err := newOutputBase()
	if err != nil {
		failf("create output dir: %v", err)
	}
	defer cleanup()

	if err := runBenchmark(exampleDir, opts, outputBase, os.Getenv("BEN_PLAYWRIGHT_NODE_BIN")); err != nil {
		failf("%v", err)
	}

	resultJSON, result, err := readBenchmarkResult(outputBase)
	if err != nil {
		failf("read benchmark result: %v", err)
	}

	resp := adapterResponse{
		Metrics: cloneMetrics(result.Metrics),
		Output:  string(resultJSON),
	}
	resp.Metrics["pages_scraped"] = float64(result.PagesScraped)

	if err := json.NewEncoder(os.Stdout).Encode(resp); err != nil {
		failf("encode response: %v", err)
	}
}

func decodeRequest(r *os.File) (*adapterRequest, error) {
	var req adapterRequest
	if err := json.NewDecoder(r).Decode(&req); err != nil {
		return nil, err
	}
	return &req, nil
}

func requestOptions(req *adapterRequest) (benchmarkOptions, error) {
	opts := benchmarkOptions{
		Mode:  defaultMode,
		Repo:  defaultRepo,
		Kind:  defaultKind,
		Pages: defaultPages,
	}

	applyInputMap(&opts, req.Input)
	if err := applyCandidateFlags(&opts, req.Candidate.Cmd); err != nil {
		return benchmarkOptions{}, err
	}

	if opts.Mode != "fixtures" && opts.Mode != "live" {
		return benchmarkOptions{}, fmt.Errorf("mode must be fixtures or live, got %q", opts.Mode)
	}
	if opts.Kind != "issues" && opts.Kind != "pulls" {
		return benchmarkOptions{}, fmt.Errorf("kind must be issues or pulls, got %q", opts.Kind)
	}
	if opts.Pages < 1 {
		return benchmarkOptions{}, fmt.Errorf("pages must be >= 1")
	}

	return opts, nil
}

func applyInputMap(opts *benchmarkOptions, input map[string]any) {
	for key, raw := range input {
		switch key {
		case "mode":
			if value, ok := stringValue(raw); ok && value != "" {
				opts.Mode = value
			}
		case "repo":
			if value, ok := stringValue(raw); ok && value != "" {
				opts.Repo = value
			}
		case "kind":
			if value, ok := stringValue(raw); ok && value != "" {
				opts.Kind = value
			}
		case "pages":
			if value, ok := intValue(raw); ok {
				opts.Pages = value
			}
		}
	}
}

func applyCandidateFlags(opts *benchmarkOptions, cmd string) error {
	if strings.TrimSpace(cmd) == "" {
		return nil
	}

	tokens := strings.Fields(cmd)
	for index := 0; index < len(tokens); index += 1 {
		token := tokens[index]
		if !strings.HasPrefix(token, "--") {
			return fmt.Errorf("candidate cmd must contain only --flag args, got %q", token)
		}

		key, value, hasInlineValue := strings.Cut(token, "=")
		if !hasInlineValue {
			if index+1 >= len(tokens) {
				return fmt.Errorf("flag %q missing value", key)
			}
			value = tokens[index+1]
			index += 1
		}

		switch key {
		case "--mode":
			opts.Mode = value
		case "--repo":
			opts.Repo = value
		case "--kind":
			opts.Kind = value
		case "--pages":
			pages, err := strconv.Atoi(value)
			if err != nil {
				return fmt.Errorf("parse --pages %q: %w", value, err)
			}
			opts.Pages = pages
		default:
			return fmt.Errorf("unsupported flag %q", key)
		}
	}

	return nil
}

func stringValue(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	default:
		return "", false
	}
}

func intValue(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return int(parsed), true
	case string:
		parsed, err := strconv.Atoi(typed)
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func resolveExampleDir(startDir, envOverride string) (string, error) {
	if envOverride != "" {
		return validateExampleDir(envOverride)
	}
	if validated, err := validateExampleDir(startDir); err == nil {
		return validated, nil
	}

	dir := startDir
	for {
		candidateDir := filepath.Join(dir, "examples", "playwright", "github_issues_multi_pages")
		if validated, err := validateExampleDir(candidateDir); err == nil {
			return validated, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	return "", errors.New("examples/playwright/github_issues_multi_pages not found from cwd; set BEN_PLAYWRIGHT_EXAMPLE_DIR")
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
	if _, err := os.Stat(filepath.Join(abs, "src", "benchmark.ts")); err != nil {
		return "", err
	}
	return abs, nil
}

func newOutputBase() (string, func(), error) {
	tempDir, err := os.MkdirTemp("", "ben-playwright-adapter-*")
	if err != nil {
		return "", nil, err
	}

	cleanup := func() {
		if os.Getenv("BEN_PLAYWRIGHT_KEEP_OUTPUT") != "" {
			return
		}
		_ = os.RemoveAll(tempDir)
	}

	return filepath.Join(tempDir, "benchmark-output"), cleanup, nil
}

func runBenchmark(exampleDir string, opts benchmarkOptions, outputBase, nodeBinOverride string) error {
	nodeBin := nodeBinOverride
	if nodeBin == "" {
		nodeBin = "node"
	}

	args := []string{
		"--experimental-strip-types",
		"src/benchmark.ts",
		"--mode", opts.Mode,
		"--repo", opts.Repo,
		"--kind", opts.Kind,
		"--pages", strconv.Itoa(opts.Pages),
		"--output", outputBase,
	}

	cmd := exec.Command(nodeBin, args...)
	cmd.Dir = exampleDir
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("run playwright benchmark: %w\n%s", err, strings.TrimSpace(string(output)))
	}

	return nil
}

func readBenchmarkResult(outputBase string) ([]byte, *benchmarkResult, error) {
	jsonPath := outputBase + ".json"
	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		return nil, nil, err
	}

	var result benchmarkResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, nil, err
	}

	if result.Metrics == nil {
		result.Metrics = map[string]float64{}
	}

	return raw, &result, nil
}

func cloneMetrics(metrics map[string]float64) map[string]float64 {
	cloned := make(map[string]float64, len(metrics)+1)
	for key, value := range metrics {
		cloned[key] = value
	}
	return cloned
}

func failf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "ben-adapter-playwright: "+format+"\n", args...)
	os.Exit(1)
}
