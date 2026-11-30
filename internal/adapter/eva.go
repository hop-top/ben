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
// when set. Plugin maps to --plugin with an absolute path.
type EvaAdapter struct{}

// NewEva returns a new EvaAdapter.
func NewEva() *EvaAdapter { return &EvaAdapter{} }

// Run expands {{input.*}} in c.Cmd and runs eva against the dataset,
// preferring machine-readable output: it first invokes
// `eva run --dataset <cmd> --no-tui --format json`; eva builds that
// predate --format on dataset runs reject the flag with a usage error,
// in which case Run retries without it and emits a one-line deprecation
// note on stderr (the regex text-scrape era ends when those builds do).
// Accuracy is the case pass rate (passed cases / scored cases; a case
// passes when all its evaluators pass); see parseAccuracy for the source
// precedence. It lands in Metadata["accuracy"] AND Metadata["plugin_metrics"]
// so the run pipeline scores it like any plugin-reported metric.
// A non-zero exit code is NOT returned as an error — contract matches CLI adapter.
// A run eva stopped early (JSON stopped_early, or exit 4) is the exception to
// scoring: Metadata carries stopped_early, stop_reason and not_run instead of
// accuracy / plugin_metrics, because the pass counts cover only the cases that ran.
func (a *EvaAdapter) Run(ctx context.Context, c spec.Candidate, input map[string]string) (*Result, error) {
	dataset := spec.Template(c.Cmd, input)

	args := []string{"run", "--dataset", dataset, "--no-tui"}
	if c.Plugin != "" {
		plugin, err := filepath.Abs(c.Plugin)
		if err != nil {
			return nil, fmt.Errorf("eva: resolve plugin %q: %w", c.Plugin, err)
		}
		args = append(args, "--plugin", plugin)
	}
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

	// A run eva stopped early (preflight gate or target-error breaker) holds
	// a partial score: passed/categories cover only the cases that ran. It
	// is surfaced in metadata and never scored, so it cannot be stored or
	// gated as if it were complete. eva exits 4 for exactly this case.
	exitCode := -1
	if exitErr, ok := runErr.(*exec.ExitError); ok {
		exitCode = exitErr.ExitCode()
	}
	if stop, ok := parseStopInfo(stdout.Bytes()); ok || exitCode == evaStoppedEarlyExit {
		result.Metadata["stopped_early"] = true
		result.Metadata["stop_reason"] = stop.Reason
		result.Metadata["not_run"] = stop.NotRun
		delete(result.Metadata, "accuracy")
	} else {
		a.scoreOutput(result, stdout.Bytes())
		// A complete run that skipped categories at the preflight gate is
		// still scored; the names are surfaced so ben can warn (see
		// parseSkippedCategories for the "requested" rule).
		if skipped := parseSkippedCategories(stdout.Bytes()); len(skipped) > 0 {
			result.Metadata["skipped_categories"] = skipped
		}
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

// evaStoppedEarlyExit is the exit code eva uses when it stops a dataset
// run early (cli/main.py: preflight gate or target-error breaker).
const evaStoppedEarlyExit = 4

// stopInfo is the stop block of an eva run JSON.
type stopInfo struct {
	Reason string
	NotRun int
}

// parseStopInfo reads eva's top-level "stopped_early", "stop_reason" and
// "not_run" fields. ok is true only when stopped_early is true; a complete
// gated run (false), an ungated run (fields absent) or non-JSON output
// yields ok=false. stopped_early is distinct from skipped_categories: a run
// that skipped categories after preflight is complete for what it ran and
// exits 0/1, so it is not flagged here.
func parseStopInfo(data []byte) (stopInfo, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var top struct {
			StoppedEarly bool    `json:"stopped_early"`
			StopReason   *string `json:"stop_reason"`
			NotRun       *int    `json:"not_run"`
		}
		if err := dec.Decode(&top); err != nil {
			return stopInfo{}, false
		}
		if !top.StoppedEarly {
			continue
		}
		var info stopInfo
		if top.StopReason != nil {
			info.Reason = *top.StopReason
		}
		if top.NotRun != nil {
			info.NotRun = *top.NotRun
		}
		return info, true
	}
	return stopInfo{}, false
}

// parseSkippedCategories reads eva's top-level "skipped_categories" list.
//
// Rule for "requested": eva fills skipped_categories only from the preflight
// gate (core/preflight.py: with on_category_zero=skip, categories with no
// passing preflight case are dropped); it holds names only, no per-category
// reason. The --category, --since and --missing filters never populate it,
// and ben forwards none of them (only --target/--provider/--base-url/--model/
// --api-key-env/--plugin). ben therefore never asks eva to skip a category:
// every name listed is an unrequested skip, and the caller warns on it.
// A missing, empty or malformed field yields nil.
func parseSkippedCategories(data []byte) []string {
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var top struct {
			Skipped []string `json:"skipped_categories"`
		}
		if err := dec.Decode(&top); err != nil {
			return nil
		}
		if len(top.Skipped) > 0 {
			return top.Skipped
		}
	}
	return nil
}

// scoreOutput parses accuracy and per-category metrics out of a complete
// run's stdout into result.Metadata. It never errors on parse failure.
func (a *EvaAdapter) scoreOutput(result *Result, stdout []byte) {
	if acc, ok := parseAccuracy(stdout); ok {
		result.Metadata["accuracy"] = acc
	}
	// Route accuracy through the plugin-metrics channel so `ben run`
	// scores it like any adapter-reported metric (same path binary
	// plugin adapters use).
	if acc, ok := result.Metadata["accuracy"].(float64); ok {
		result.Metadata["plugin_metric_accuracy"] = acc
		pm := map[string]float64{"accuracy": acc}
		for k, v := range parseCategoryAccuracy(stdout) {
			pm[k] = v
		}
		result.Metadata["plugin_metrics"] = pm
	}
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
// Tries JSON first, per top-level object, in this order:
//  1. an explicit top-level "accuracy" number (not emitted by current eva;
//     kept for other producers and older fixtures);
//  2. cases[]: scored cases passed / scored cases (caseFraction);
//  3. categories: sum of passed / sum of total (categoryFraction);
//  4. results[]: passed evaluator results / all evaluator results
//     (passFraction; legacy shape with no case-level data).
//
// A case passes in eva only when all its evaluators pass, so 2-4 are
// case-level and 1-3 agree with the per-category metrics: the weighted sum
// of "accuracy.<category>" equals the overall figure. Falls back to a text
// scan for "accuracy: <float>".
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
		if acc, ok := caseFraction(m); ok {
			return acc, true
		}
		if acc, ok := categoryFraction(m); ok {
			return acc, true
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

// caseFraction derives case-level accuracy from eva's "cases" list, one
// entry per case: {"scored": bool, "passed": bool, ...}. Unscored cases
// (no evaluator applied) are excluded. Returns false when the list is
// absent, malformed or holds no scored case.
func caseFraction(m map[string]any) (float64, bool) {
	list, ok := m["cases"].([]any)
	if !ok {
		return 0, false
	}
	total, passed := 0, 0
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			return 0, false
		}
		scored, ok := entry["scored"].(bool)
		if !ok {
			return 0, false
		}
		p, ok := entry["passed"].(bool)
		if !ok {
			return 0, false
		}
		if !scored {
			continue
		}
		total++
		if p {
			passed++
		}
	}
	if total == 0 {
		return 0, false
	}
	return float64(passed) / float64(total), true
}

// categoryFraction derives case-level accuracy from the "categories"
// counts (the same entries parseCategoryAccuracy turns into per-category
// metrics): total passed over total cases. Entries that metric would skip
// (non-numeric, negative, passed>total, zero total) are skipped here too,
// so the overall stays the weighted sum of the exposed categories.
func categoryFraction(m map[string]any) (float64, bool) {
	cats, ok := m["categories"].(map[string]any)
	if !ok {
		return 0, false
	}
	total, passed := 0, 0
	for name, raw := range cats {
		entry, ok := raw.(map[string]any)
		if !ok || categoryToken(name) == "" {
			continue
		}
		p, pok := toInt(entry["passed"])
		t, tok := toInt(entry["total"])
		if !pok || !tok || t <= 0 || p < 0 || p > t {
			continue
		}
		total += t
		passed += p
	}
	if total == 0 {
		return 0, false
	}
	return float64(passed) / float64(total), true
}

// toInt converts a decoded JSON number holding a whole value to int.
func toInt(v any) (int, bool) {
	f, ok := v.(float64)
	if !ok || f != float64(int(f)) {
		return 0, false
	}
	return int(f), true
}

// passFraction derives accuracy from an eva Run dump: a "results" list
// whose entries carry a boolean "passed". One entry is one evaluator
// result, not one case, so with several evaluators per case this is NOT
// the case pass rate; it is the last resort for output with no case-level
// data. Returns false when the shape does not match or the list is empty.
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
