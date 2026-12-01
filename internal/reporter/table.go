package reporter

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"hop.top/ben/internal/run"
	"hop.top/kit/go/console/output"
)

// tableRow is a single row in the ranked candidate table.
// Metric values are flattened into a formatted string for display.
type tableRow struct {
	Rank    int    `table:"Rank"`
	Name    string `table:"Name"`
	Score   string `table:"Score"`
	Metrics string `table:"Metrics"`
	Error   string `table:"Error"`
}

// tableReporter renders a ranked candidate table.
type tableReporter struct{ keepOrder bool }

func (t *tableReporter) Report(w io.Writer, r *run.Run) error {
	rows := make([]tableRow, 0, len(r.Candidates))
	for _, c := range r.Candidates {
		rows = append(rows, toTableRow(c))
	}
	// Sort by rank; unranked (raw mode, rank==0) goes last sorted by name.
	// keepOrder leaves rows in Run.Candidates order (ben run --order suite).
	if !t.keepOrder {
		sortRows(rows)
	}
	if len(rows) == 0 {
		_, err := fmt.Fprintln(w, "no candidates")
		return err
	}
	return output.Render(w, output.Table, rows)
}

func sortRows(rows []tableRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		ri, rj := rows[i].Rank, rows[j].Rank
		if ri == 0 && rj == 0 {
			return rows[i].Name < rows[j].Name
		}
		if ri == 0 {
			return false
		}
		if rj == 0 {
			return true
		}
		return ri < rj
	})
}

func toTableRow(c run.CandidateResult) tableRow {
	// Format metrics as "key=val key=val" sorted by key.
	keys := make([]string, 0, len(c.Metrics))
	for k := range c.Metrics {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	n := 0
	for _, k := range keys {
		// Repeated runs: show the ranked aggregate (median by default) ± stddev.
		if agg, ok := c.MetricStats[k]; ok && agg.N > 1 {
			parts = append(parts, fmt.Sprintf("%s=%.4g±%.3g", k, c.Metrics[k], agg.Stddev))
			n = max(n, agg.N)
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%.4g", k, c.Metrics[k]))
	}
	// A weighted metric the candidate did not report is absent, not zero.
	for _, k := range c.MissingMetrics {
		if _, ok := c.Metrics[k]; !ok {
			parts = append(parts, k+"=-")
		}
	}
	if n > 1 {
		parts = append(parts, fmt.Sprintf("n=%d", n))
	}
	rank := 0
	score := "-"
	if c.Rank != nil {
		rank = *c.Rank
	}
	// An incomplete candidate has no meaningful score (placeholder 0).
	if c.Score != nil && len(c.MissingMetrics) == 0 {
		score = fmt.Sprintf("%.4f", *c.Score)
	}
	errCell := c.Error
	if errCell == "" && c.StoppedEarly {
		errCell = StopNote(c.StopReason, c.NotRun)
	}
	if errCell == "" && len(c.MissingMetrics) > 0 {
		errCell = "missing " + strings.Join(c.MissingMetrics, ", ") + "; ranked last"
	}
	if errCell == "" && len(c.SkippedCategories) > 0 {
		errCell = SkipNote(c.SkippedCategories)
	}
	return tableRow{
		Rank:    rank,
		Name:    c.Name,
		Score:   score,
		Metrics: strings.Join(parts, " "),
		Error:   errCell,
	}
}

// SkipNote is the one-line description of categories an adapter skipped
// without being asked to: "eva skipped categories not requested: a, b".
func SkipNote(names []string) string {
	return "eva skipped categories not requested: " + strings.Join(names, ", ")
}

// StopNote is the one-line description of an early-stopped candidate:
// "stopped early (<reason>): N cases not run; not scored".
func StopNote(reason string, notRun int) string {
	note := "stopped early"
	if reason != "" {
		note += " (" + reason + ")"
	}
	if notRun > 0 {
		note += fmt.Sprintf(": %d cases not run", notRun)
	}
	return note + "; not scored"
}
