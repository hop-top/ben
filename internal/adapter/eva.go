package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"hop.top/ben/internal/spec"
)

// EvaAdapter implements Adapter by wrapping `eva run`.
// c.Cmd is the path to the eva dataset YAML (--dataset flag value).
// Target, Provider, BaseURL, Model and APIKeyEnv map to --target,
// --provider, --base-url, --model and --api-key-env; each is emitted only
// when set. Plugin sets the eva process's working directory to the plugin
// file's parent dir (eva loads plugins.py from its CWD); pass --plugin
// once eva supports it.
type EvaAdapter struct{}

// NewEva returns a new EvaAdapter.
func NewEva() *EvaAdapter { return &EvaAdapter{} }

// Run expands {{input.*}} in c.Cmd and runs eva against the dataset,
// preferring machine-readable output: it first invokes
// `eva run --dataset <cmd> --no-tui --format json`; eva builds that
// predate --format on dataset runs reject the flag with a usage error,
// in which case Run retries without it and emits a one-line deprecation
// note on stderr (the regex text-scrape era ends when those builds do).
// Accuracy lands in Metadata["accuracy"] AND Metadata["plugin_metrics"]
// so the run pipeline scores it like any plugin-reported metric.
// A non-zero exit code is NOT returned as an error — contract matches CLI adapter.
func (a *EvaAdapter) Run(ctx context.Context, c spec.Candidate, input map[string]string) (*Result, error) {
	dataset := spec.Template(c.Cmd, input)

	dir := ""
	if c.Plugin != "" {
		plugin, err := filepath.Abs(c.Plugin)
		if err != nil {
			return nil, fmt.Errorf("eva: resolve plugin %q: %w", c.Plugin, err)
		}
		dir = filepath.Dir(plugin)
		// The process CWD changes; keep the dataset path valid.
		abs, err := filepath.Abs(dataset)
		if err != nil {
			return nil, fmt.Errorf("eva: resolve dataset %q: %w", dataset, err)
		}
		dataset = abs
	}

	args := []string{"run", "--dataset", dataset, "--no-tui"}
	for _, f := range []struct{ flag, val string }{
		{"--target", c.Target},
		{"--provider", c.Provider},
		{"--base-url", c.BaseURL},
		{"--model", c.Model},
		{"--api-key-env", c.APIKeyEnv},
	} {
		if f.val != "" {
			args = append(args, f.flag, f.val)
		}
	}

	var stdout, stderr bytes.Buffer
	runOnce := func(extra ...string) error {
		stdout.Reset()
		stderr.Reset()
		cmd := exec.CommandContext(ctx, "eva", append(append([]string{}, args...), extra...)...)
		cmd.Dir = dir
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		return cmd.Run()
	}

	start := time.Now()
	runErr := runOnce("--format", "json")
	if runErr != nil && ctx.Err() == nil && looksLikeUsageRejection(runErr, stderr.Bytes(), stdout.Bytes()) {
		fmt.Fprintln(os.Stderr, "ben: eva build predates --format json on dataset runs; falling back to text parsing (deprecated)")
		runErr = runOnce()
	}
	elapsed := time.Since(start)

	result := &Result{
		DurationMs: elapsed.Milliseconds(),
		Duration:   elapsed,
		Metadata:   map[string]any{"accuracy": 0.0},
	}

	// Combine stdout + stderr as output, stdout first.
	var out strings.Builder
	out.Write(stdout.Bytes())
	if stderr.Len() > 0 {
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.Write(stderr.Bytes())
	}
	result.Output = out.String()

	// Parse accuracy — never error on parse failure.
	if acc, ok := parseAccuracy(stdout.Bytes()); ok {
		result.Metadata["accuracy"] = acc
	}
	// Route accuracy through the plugin-metrics channel so `ben run`
	// scores it like any adapter-reported metric (same path binary
	// plugin adapters use).
	if acc, ok := result.Metadata["accuracy"].(float64); ok {
		result.Metadata["plugin_metric_accuracy"] = acc
		pm := map[string]float64{"accuracy": acc}
		for k, v := range parseCategoryAccuracy(stdout.Bytes()) {
			pm[k] = v
		}
		result.Metadata["plugin_metrics"] = pm
	}

	if runErr != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
			return result, nil
		}
		// Binary not found or exec error — infrastructure failure.
		return result, runErr
	}

	result.ExitCode = 0
	return result, nil
}

// parseCategoryAccuracy reads eva's optional per-category pass counts,
// a top-level JSON object
//
//	"categories": {"<category>": {"passed": <int>, "total": <int>}}
//
// and returns one "accuracy.<category>" metric (passed/total, 0..1) per
// category. Category names are normalised by categoryToken. This is the
// only place that knows the shape; adjust here if eva's output changes.
// An absent, empty or malformed field yields nil (never an error); an
// entry with non-numeric, negative, passed>total or zero-total counts is
// skipped.
func parseCategoryAccuracy(data []byte) map[string]float64 {
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var top struct {
			Categories map[string]struct {
				Passed *int `json:"passed"`
				Total  *int `json:"total"`
			} `json:"categories"`
		}
		if err := dec.Decode(&top); err != nil {
			// Malformed field or non-JSON stream: ignore it.
			return nil
		}
		if len(top.Categories) == 0 {
			continue
		}
		out := map[string]float64{}
		for name, c := range top.Categories {
			tok := categoryToken(name)
			if tok == "" || c.Passed == nil || c.Total == nil ||
				*c.Total <= 0 || *c.Passed < 0 || *c.Passed > *c.Total {
				continue
			}
			out["accuracy."+tok] = float64(*c.Passed) / float64(*c.Total)
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// categoryToken lowercases a category name and maps every character
// outside [a-z0-9_-] to "_", so the metric name stays free of the
// separators ben itself uses ("." namespacing, ":" in single:<metric>:dir).
func categoryToken(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// looksLikeUsageRejection reports whether a failed eva invocation reads
// as "unknown flag" rather than an evaluation failure — the retry-without
// --format trigger. Typer/click builds print a usage error mentioning the
// offending option on stderr (sometimes stdout) and exit 2.
func looksLikeUsageRejection(runErr error, streams ...[]byte) bool {
	exitErr, ok := runErr.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 2 {
		return false
	}
	for _, b := range streams {
		lower := strings.ToLower(string(b))
		if strings.Contains(lower, "--format") &&
			(strings.Contains(lower, "no such option") ||
				strings.Contains(lower, "unrecognized") ||
				strings.Contains(lower, "unexpected") ||
				strings.Contains(lower, "usage")) {
			return true
		}
	}
	return false
}

// parseAccuracy scans eva stdout for an accuracy value.
// Tries JSON first: a top-level "accuracy" field wins; failing that, a
// results[] list of {passed: bool} objects yields the pass fraction
// (the shape of eva's Run dump). Falls back to a text scan for
// "accuracy: <float>".
func parseAccuracy(data []byte) (float64, bool) {
	// Try JSON: look for {"accuracy": <float>} anywhere in the output.
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			break
		}
		if v, ok := m["accuracy"]; ok {
			if f, ok := toFloat64(v); ok {
				return f, true
			}
		}
		if acc, ok := passFraction(m); ok {
			return acc, true
		}
	}

	// Try text scan: line containing "accuracy" followed by a number.
	for line := range strings.SplitSeq(string(data), "\n") {
		lower := strings.ToLower(line)
		idx := strings.Index(lower, "accuracy")
		if idx < 0 {
			continue
		}
		rest := lower[idx+len("accuracy"):]
		// Strip leading non-numeric chars (": ", "=", " ", etc.)
		rest = strings.TrimLeft(rest, ": =\t ")
		var f float64
		if n, err := parseFloat(rest); err == nil {
			return n, true
		} else {
			_ = f
		}
	}
	return 0, false
}

// passFraction derives accuracy from an eva Run dump: a "results" list
// whose entries carry a boolean "passed". Returns false when the shape
// does not match or the list is empty.
func passFraction(m map[string]any) (float64, bool) {
	raw, ok := m["results"]
	if !ok {
		return 0, false
	}
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return 0, false
	}
	total, passed := 0, 0
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			return 0, false
		}
		p, ok := entry["passed"].(bool)
		if !ok {
			return 0, false
		}
		total++
		if p {
			passed++
		}
	}
	return float64(passed) / float64(total), true
}

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case json.Number:
		if f, err := n.Float64(); err == nil {
			return f, true
		}
	}
	return 0, false
}

// parseFloat parses a leading float from s (stops at first non-numeric char).
func parseFloat(s string) (float64, error) {
	// Collect digits, dot, optional sign.
	end := 0
	for end < len(s) {
		ch := s[end]
		if (ch >= '0' && ch <= '9') || ch == '.' || ch == '-' || ch == '+' || ch == 'e' || ch == 'E' {
			end++
		} else {
			break
		}
	}
	if end == 0 {
		return 0, &parseFloatError{s}
	}
	var f float64
	_, err := jsonUnmarshalFloat(s[:end], &f)
	return f, err
}

type parseFloatError struct{ s string }

func (e *parseFloatError) Error() string { return "parseFloat: no number in " + e.s }

func jsonUnmarshalFloat(s string, f *float64) (int, error) {
	return 0, json.Unmarshal([]byte(s), f)
}
