package metrics

import (
	"math"

	"hop.top/ben/internal/adapter"
)

// Streaming LLM metrics. The adapter stores them in Result.Metadata as
// float64 only when measured, so an unmeasured one reads NaN and is omitted
// from the run rather than reported as 0.

func init() {
	Register(metaFloat{"ttft_ms", LowerIsBetter})
	Register(metaFloat{"ttfa_ms", LowerIsBetter})
	Register(metaFloat{"completion_tokens", LowerIsBetter})
	Register(metaFloat{"tokens_per_s", HigherIsBetter})
}

// metaFloat reads one float64 Metadata key under its own name.
type metaFloat struct {
	name string
	dir  Direction
}

func (m metaFloat) Name() string         { return m.name }
func (m metaFloat) Direction() Direction { return m.dir }
func (m metaFloat) Collect(r *adapter.Result) float64 {
	if r.Metadata != nil {
		if v, ok := r.Metadata[m.name].(float64); ok {
			return v
		}
	}
	return math.NaN()
}
