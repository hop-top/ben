// Package clierr exposes ben-specific structured error helpers that
// satisfy kit's AsCLIError() interface. Errors returned from a cobra
// RunE are picked up by kit's wrapRunE middleware (kit/cli §6.4) and
// rendered to stderr as an output.Error envelope when --format is
// json|yaml. Plain mode keeps a human-readable shape.
//
// kit ships the cross-tool codes (OK, GENERIC, USAGE, NOT_FOUND,
// CONFLICT, UNAUTHORIZED, ...) in hop.top/kit/go/console/output. This
// package adds the ben-specific subtype codes the conventions doc
// (§6.4 + §8.1) calls out:
//
//	BEN_NO_RUN   — referenced run-id not present in the local store.
//	             Maps to exit 3 (the NOT_FOUND family) so scripts can
//	             still grep "rc=3" the same way.
//	BEN_NO_SUITE — referenced suite name not found in any scan dir.
//	             Same exit mapping rationale.
//
// Adopters call NoRun / NoSuite from a RunE; everything else is the
// middleware's job.
package clierr

import (
	"fmt"
	"strings"

	"hop.top/kit/go/console/output"
)

// Ben-specific subtype codes. Suffix the §8.1 numeric exit code in the
// trailing comment to keep the table grep-able alongside kit's own
// CodeNotFound / CodeConflict constants.
const (
	CodeBenNoRun   = "BEN_NO_RUN"   // exit 3 — NOT_FOUND family
	CodeBenNoSuite = "BEN_NO_SUITE" // exit 3 — NOT_FOUND family
)

// NoRun returns an *output.Error for a missing run-id. The Code field
// uses the ben-specific subtype so agents can disambiguate "no such
// run" from generic NOT_FOUND noise, while the ExitCode stays 3 so
// shell scripts can keep grepping the cross-tool table.
func NoRun(runID string) *output.Error {
	return &output.Error{
		Code:         CodeBenNoRun,
		Message:      fmt.Sprintf("run %q not found", runID),
		SuggestedFix: "list available runs with `ben list`",
		ExitCode:     3,
	}
}

// NoSuite returns an *output.Error for a missing suite. Same mapping
// rationale as NoRun.
func NoSuite(suite string) *output.Error {
	return &output.Error{
		Code:         CodeBenNoSuite,
		Message:      fmt.Sprintf("suite %q not found", suite),
		SuggestedFix: "list available suites with `ben suite list`",
		ExitCode:     3,
	}
}

// CodeBenRegression flags a failed regression gate from
// `ben compare --fail-on-regression`. Exit 4 (the CONFLICT family):
// the candidate run's state conflicts with the baseline expectation.
// Distinct from NOT_FOUND (3) and generic failure (1) so CI scripts can
// branch on "regression detected" specifically.
const CodeBenRegression = "BEN_REGRESSION" // exit 4 — CONFLICT family

// Regression returns an *output.Error for a failed regression gate.
// detail should name the first offending (candidate, metric) pair.
func Regression(detail string) *output.Error {
	return &output.Error{
		Code:         CodeBenRegression,
		Message:      fmt.Sprintf("regression gate failed: %s", detail),
		SuggestedFix: "inspect deltas with `ben compare <a> <b> --format json`",
		ExitCode:     4,
	}
}

// CodeBenNoCommonCandidates flags `ben compare` on two runs that share no
// candidate name. Exit 2 (USAGE family): the argument pair is not
// comparable. Deliberately not 4, which scripts read as "regression".
const CodeBenNoCommonCandidates = "BEN_NO_COMMON_CANDIDATES" // exit 2 — USAGE family

// NoCommonCandidates returns an *output.Error for two runs with an empty
// candidate intersection.
func NoCommonCandidates(idA, idB string, onlyA, onlyB []string) *output.Error {
	return &output.Error{
		Code: CodeBenNoCommonCandidates,
		Message: fmt.Sprintf("runs %s and %s share no candidates (a: [%s], b: [%s])",
			idA, idB, strings.Join(onlyA, ", "), strings.Join(onlyB, ", ")),
		SuggestedFix: "compare runs with overlapping candidates; see `ben show <run-id>`",
		ExitCode:     2,
	}
}

// CodeBenYAMLColon flags a spec whose YAML failed to parse because an
// unquoted scalar contains ": " (e.g. `cmd: echo foo: bar`). Exit 2
// (USAGE family): the spec file needs editing.
const CodeBenYAMLColon = "BEN_YAML_UNQUOTED_COLON" // exit 2 — USAGE family

// YAMLColon wraps a yaml "mapping values are not allowed" failure with the
// file:line and a quoting hint. cause is the original yaml message and is
// kept verbatim in Message and Cause. lineText is the offending source
// line, or "" when unknown; when it reads `key: value` the hint shows the
// quoted form.
func YAMLColon(path string, line int, lineText, cause string) *output.Error {
	loc := path
	if line > 0 {
		loc = fmt.Sprintf("%s:%d", path, line)
	}
	example := `cmd: "echo foo: bar"`
	if k, v, ok := strings.Cut(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lineText), "- ")), ": "); ok && k != "" && v != "" {
		v = strings.TrimSpace(v)
		example = fmt.Sprintf("%s: %q", k, v)
	}
	return &output.Error{
		Code:         CodeBenYAMLColon,
		Message:      fmt.Sprintf("%s: %s (unquoted value containing \": \"?)", loc, cause),
		Cause:        cause,
		SuggestedFix: fmt.Sprintf("quote the value, e.g. %s", example),
		ExitCode:     2,
	}
}
