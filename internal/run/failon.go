package run

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
)

// FailOn is one parsed --fail-on expression.
//
// Grammar (whitespace around tokens ignored):
//
//	expr     = metric op number        absolute: FAIL when the run value satisfies it
//	         | metric ":" [sign] number  baseline-relative: allowed slack
//	op       = "<" | "<=" | ">" | ">=" | "==" | "!="
//
// The absolute form states the failing condition ("accuracy<0.9" fails
// when accuracy is below 0.9). The relative form reuses compare's
// --threshold semantics: slack is movement vs the baseline run in the
// WORSE direction (see Direction) that is still tolerated. An optional
// sign documents the worse direction and must agree with it.
type FailOn struct {
	Raw    string
	Metric string
	// Op is empty for a baseline-relative expression.
	Op    string
	Limit float64 // absolute limit (Op != "")
	Slack float64 // non-negative slack (Op == "")
	// Sign is -1 or +1 when the relative form carried an explicit sign, else 0.
	Sign int
}

// Relative reports whether the expression needs a baseline run.
func (f FailOn) Relative() bool { return f.Op == "" }

var failOnRe = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_.-]*)\s*(<=|>=|==|!=|<|>|:)\s*(\S.*?)\s*$`)

// ParseFailOn parses one expression. Errors are syntax errors only;
// metric existence is checked by the caller.
func ParseFailOn(raw string) (FailOn, error) {
	m := failOnRe.FindStringSubmatch(raw)
	if m == nil {
		return FailOn{}, fmt.Errorf("--fail-on %q: want metric<op>value (op: < <= > >= == !=) or metric:slack", raw)
	}
	f := FailOn{Raw: raw, Metric: m[1]}
	numStr := m[3]
	if m[2] == ":" {
		switch numStr[0] {
		case '-':
			f.Sign = -1
		case '+':
			f.Sign = 1
		}
	} else {
		f.Op = m[2]
	}
	n, err := strconv.ParseFloat(numStr, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return FailOn{}, fmt.Errorf("--fail-on %q: %q is not a finite number", raw, numStr)
	}
	if f.Relative() {
		f.Slack = math.Abs(n)
	} else {
		f.Limit = n
	}
	return f, nil
}

// ParseFailOnAll parses every expression, failing on the first bad one.
func ParseFailOnAll(raws []string) ([]FailOn, error) {
	out := make([]FailOn, 0, len(raws))
	for _, r := range raws {
		f, err := ParseFailOn(r)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// Violates reports whether v trips the absolute expression.
func (f FailOn) violates(v float64) bool {
	switch f.Op {
	case "<":
		return v < f.Limit
	case "<=":
		return v <= f.Limit
	case ">":
		return v > f.Limit
	case ">=":
		return v >= f.Limit
	case "==":
		return v == f.Limit
	case "!=":
		return v != f.Limit
	}
	return false
}

// BaselineSpec folds the relative expressions into a GateSpec for Gate.
// Several expressions on one metric keep the tightest slack. An explicit
// sign must match the metric's worse direction (negative when higher is
// better, positive when lower is better). dirs overrides
// DefaultDirection per metric. Returns nil when there are none.
func BaselineSpec(rules []FailOn, dirs map[string]Direction) (*GateSpec, error) {
	var spec *GateSpec
	for _, f := range rules {
		if !f.Relative() {
			continue
		}
		dir := DefaultDirection(f.Metric)
		if d, ok := dirs[f.Metric]; ok {
			dir = d
		}
		if f.Sign != 0 {
			worse := -1
			if dir == DirectionMin {
				worse = 1
			}
			if f.Sign != worse {
				return nil, fmt.Errorf("--fail-on %q: %s is %s-is-better, so the tolerated worse movement is %s; flip the sign or drop it",
					f.Raw, f.Metric, map[Direction]string{DirectionMax: "higher", DirectionMin: "lower"}[dir], map[int]string{-1: "negative", 1: "positive"}[worse])
			}
		}
		if spec == nil {
			spec = &GateSpec{Thresholds: map[string]float64{}, Directions: map[string]Direction{}}
		}
		if cur, ok := spec.Thresholds[f.Metric]; !ok || f.Slack < cur {
			spec.Thresholds[f.Metric] = f.Slack
		}
		if d, ok := dirs[f.Metric]; ok {
			spec.Directions[f.Metric] = d
		}
	}
	return spec, nil
}

// GateAbsolute evaluates the absolute expressions against every
// candidate of r. A candidate lacking the metric fails, as in Gate.
func GateAbsolute(r *Run, rules []FailOn) GateResult {
	res := GateResult{Pass: true}
	for _, c := range r.Candidates {
		for _, f := range rules {
			if f.Relative() {
				continue
			}
			chk := GateCheck{
				Candidate: c.Name,
				Metric:    f.Metric,
				Direction: DefaultDirection(f.Metric),
				Threshold: f.Limit,
			}
			v, ok := c.Metrics[f.Metric]
			switch {
			case !ok:
				chk.Regression = true
				chk.Reason = fmt.Sprintf("metric %q missing on candidate side", f.Metric)
			default:
				chk.Value = v
				if f.violates(v) {
					chk.Regression = true
					chk.Reason = fmt.Sprintf("%s=%.4g violates fail-on %s%s%.4g", f.Metric, v, f.Metric, f.Op, f.Limit)
				}
			}
			if chk.Regression {
				res.Pass = false
			}
			res.Checks = append(res.Checks, chk)
		}
	}
	return res
}

// MergeGates concatenates results; Pass only if all pass.
func MergeGates(rs ...GateResult) GateResult {
	out := GateResult{Pass: true}
	for _, r := range rs {
		out.Checks = append(out.Checks, r.Checks...)
		if !r.Pass {
			out.Pass = false
		}
	}
	return out
}

// FailOnMetrics lists the distinct metric names in rules, sorted.
func FailOnMetrics(rules []FailOn) []string {
	seen := map[string]bool{}
	for _, f := range rules {
		seen[f.Metric] = true
	}
	out := make([]string, 0, len(seen))
	for m := range seen {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}
