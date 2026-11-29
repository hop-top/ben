// Package ghbench holds the result shape shared by the GitHub list
// benchmark adapters (playwright, ibr). The TypeScript mirror lives in
// examples/playwright/github_issues_multi_pages/src/schema.ts.
package ghbench

import (
	"encoding/json"
	"fmt"
)

// Item is the normalized list row every extractor must emit.
type Item struct {
	SourceID  string   `json:"source_id"`
	Title     string   `json:"title"`
	URL       string   `json:"url"`
	Author    string   `json:"author"`
	State     string   `json:"state"`
	Timestamp string   `json:"timestamp"`
	Labels    []string `json:"labels"`
}

// Valid reports whether every required field is present and non-empty.
// Labels must be a list (possibly empty).
func (i Item) Valid() bool {
	return i.SourceID != "" && i.Title != "" && i.URL != "" &&
		i.Author != "" && i.State != "" && i.Timestamp != "" &&
		i.Labels != nil
}

// RequiredMetrics are emitted by every harness.
var RequiredMetrics = []string{
	"items_count",
	"latency_ms",
	"schema_match_rate",
	"token_input",
	"token_output",
	"token_total",
	"map_created",
	"map_reused",
	"cache_hit_rate",
}

// Result is the harness JSON document. Unknown extra fields are ignored.
type Result struct {
	Mode         string             `json:"mode"`
	PagesScraped int                `json:"pages_scraped"`
	Items        []Item             `json:"items"`
	Metrics      map[string]float64 `json:"metrics"`
}

// DecodeResult parses a harness result and checks that all required
// metrics are present.
func DecodeResult(raw []byte) (*Result, error) {
	var res Result
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	if res.Metrics == nil {
		res.Metrics = map[string]float64{}
	}
	for _, key := range RequiredMetrics {
		if _, ok := res.Metrics[key]; !ok {
			return nil, fmt.Errorf("result missing required metric %q", key)
		}
	}
	return &res, nil
}

// Directions declares lower-is-better metrics for the plugin protocol;
// undeclared metrics default to higher-is-better.
func Directions() map[string]string {
	return map[string]string{
		"latency_ms":   "lower",
		"token_input":  "lower",
		"token_output": "lower",
		"token_total":  "lower",
	}
}
