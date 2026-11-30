// Package reporter formats a run.Run for human or machine consumption.
package reporter

import (
	"fmt"
	"io"

	"hop.top/ben/internal/run"
)

// Reporter writes a Run result to w.
//
// Contract for Report:
//   - All formatted output MUST go to w; nothing is written to stdout.
//   - Diagnostic or debug messages MAY be written to stderr (os.Stderr).
//   - Return a non-nil error only when writing to w fails; encoding errors
//     that produce partial output must also return a non-nil error.
//   - A nil error guarantees that w received a complete, valid document.
type Reporter interface {
	Report(w io.Writer, r *run.Run) error
}

// Options tunes a Reporter. The zero value is the default behavior.
type Options struct {
	// KeepOrder renders candidates in the order of Run.Candidates instead
	// of re-sorting by rank (table only; json/yaml always keep the slice
	// order).
	KeepOrder bool
}

// New returns a Reporter for the given format string.
// Valid values: "json", "yaml", "table".
func New(format string) (Reporter, error) { return NewWithOptions(format, Options{}) }

// NewWithOptions is New with Options.
func NewWithOptions(format string, opt Options) (Reporter, error) {
	switch format {
	case "json":
		return &jsonReporter{}, nil
	case "yaml":
		return &yamlReporter{}, nil
	case "table":
		return &tableReporter{keepOrder: opt.KeepOrder}, nil
	default:
		return nil, fmt.Errorf("reporter: unknown format %q (valid: json, yaml, table)", format)
	}
}
