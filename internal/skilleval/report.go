package skilleval

import (
	"fmt"
	"slices"
	"strings"

	"hop.top/ben/internal/run"
	"hop.top/ben/internal/spec"
)

// quoteMax is the longest response excerpt quoted under a failing group, in
// runes.
const quoteMax = 400

// Report is the renderable result of one skill-eval run: the suite's skill and
// cases plus one Cell per (model, skill-state) candidate, in suite candidate
// order. It is the single source for both EVALUATIONS.md and evals.lock.json,
// and holds nothing run-specific (no run id, no timestamps), so reports from
// repeated runs diff cleanly.
type Report struct {
	Suite string
	Skill spec.Skill // Content/File cleared: only name/version are reported
	// SkillText is the injected skill content; the lock pins it by hash.
	SkillText string
	Evals     []spec.EvalCase
	Cells     []*Cell
	// Aggregate is the run's --aggregate (mean when empty); it combines the
	// per-run accuracies of a repeated cell, as it does for the metric.
	Aggregate string
}

// NewReport assembles a Report from the suite and a finished run. Cells follow
// the suite's candidate order; candidates absent from the run (filtered out)
// are omitted. A run candidate whose raw output is not a cell (an infra
// error left none) is an error naming it.
func NewReport(s *spec.Spec, r *run.Run) (*Report, error) {
	if s.Skill == nil {
		return nil, fmt.Errorf("skill-eval report: suite %q has no skill block", s.Name)
	}
	rep := &Report{Suite: s.Name, Skill: *s.Skill, Evals: s.Evals, Aggregate: r.Aggregate}
	rep.SkillText = s.Skill.Content
	rep.Skill.Content, rep.Skill.File = "", ""
	byName := make(map[string]run.CandidateResult, len(r.Candidates))
	for _, c := range r.Candidates {
		byName[c.Name] = c
	}
	for _, c := range s.Candidates {
		cr, ok := byName[c.Name]
		if !ok {
			continue
		}
		cell, err := DecodeCell(cr.RawOutput)
		if err != nil {
			return nil, fmt.Errorf("candidate %q: %w", c.Name, err)
		}
		cell.Candidate, cell.Model, cell.State = c.Name, c.Model, c.SkillState
		rep.Cells = append(rep.Cells, cell)
	}
	return rep, nil
}

// AssertionCount is the number of assertions across all eval cases.
func (rp *Report) AssertionCount() int {
	n := 0
	for _, e := range rp.Evals {
		n += len(e.Assertions)
	}
	return n
}

// modelRow is one model's accuracy per skill state.
type modelRow struct {
	label          string
	skill, control *float64
	undefined      bool // a state had nothing scored
}

// models groups cells by model (candidate name without its /state suffix),
// preserving first-seen order.
func (rp *Report) models() []*modelRow {
	var rows []*modelRow
	idx := map[string]*modelRow{}
	for _, c := range rp.Cells {
		base := c.Candidate
		if i := strings.LastIndex(base, "/"); i >= 0 {
			base = base[:i]
		}
		row, ok := idx[base]
		if !ok {
			label := c.Model
			if label == "" {
				label = base
			}
			row = &modelRow{label: label}
			idx[base] = row
			rows = append(rows, row)
		}
		acc, ok := c.AggregateAccuracy(rp.Aggregate)
		if !ok {
			row.undefined = true
			continue
		}
		switch c.State {
		case spec.StateSkill:
			row.skill = &acc
		case spec.StateControl:
			row.control = &acc
		}
	}
	return rows
}

func pct(p *float64) string {
	if p == nil {
		return "–"
	}
	return fmt.Sprintf("%.0f%%", *p*100)
}

func delta(skill, control *float64) string {
	if skill == nil || control == nil {
		return "–"
	}
	return fmt.Sprintf("%+.0fpp", (*skill-*control)*100)
}

func uplift(skill, control *float64) string {
	if skill == nil || control == nil || *control == 0 {
		return "–"
	}
	return fmt.Sprintf("%.2f×", *skill / *control)
}

// summary averages the per-model state accuracies; delta/uplift use only
// models that have both states.
func (rp *Report) summary() (skill, control, dl, up *float64) {
	var sk, ct, d []float64
	for _, m := range rp.models() {
		if m.skill != nil {
			sk = append(sk, *m.skill)
		}
		if m.control != nil {
			ct = append(ct, *m.control)
		}
		if m.skill != nil && m.control != nil {
			d = append(d, *m.skill-*m.control)
		}
	}
	return mean(sk), mean(ct), mean(d), nil
}

func mean(v []float64) *float64 {
	if len(v) == 0 {
		return nil
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	m := s / float64(len(v))
	return &m
}

// esc makes s safe inside one markdown table cell.
func esc(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\r", "")
	return strings.ReplaceAll(s, "\n", " ")
}

func excerpt(s string) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > quoteMax {
		return string(r[:quoteMax]) + "…"
	}
	return s
}

func quoteBlock(s string) string {
	lines := strings.Split(strings.ReplaceAll(excerpt(s), "\r", ""), "\n")
	for i, l := range lines {
		lines[i] = "> " + l
	}
	return strings.Join(lines, "\n")
}

// Markdown renders EVALUATIONS.md: a summary row for the skill, per-model
// with/without accuracy, then one table per eval case (rows = assertions,
// columns = (model, skill-state) candidates) under that case's trap and
// expected_output prose, with the model's response quoted for failing cells.
func (rp *Report) Markdown() []byte {
	var b strings.Builder
	name := rp.Skill.Name
	version := rp.Skill.Version

	skill, control, dl, _ := rp.summary()
	b.WriteString("# Evaluations\n\n## Summary\n\n")
	b.WriteString("| Skill | Version | Assertions | With Skill | Without Skill | Delta | Uplift |\n")
	b.WriteString("| ----- | ------- | ---------- | ---------- | ------------- | ----- | ------ |\n")
	fmt.Fprintf(&b, "| `%s` | %s | %d | %s | %s | %s | %s |\n\n",
		name, dash(version), rp.AssertionCount(), pct(skill), pct(control), delta2(dl), uplift(skill, control))

	fmt.Fprintf(&b, "## `%s` — %s\n\n", name, dash(version))
	b.WriteString("| Model | With Skill | Without Skill | Delta |\n| ----- | ---------- | ------------- | ----- |\n")
	for _, m := range rp.models() {
		sk, ct := pct(m.skill), pct(m.control)
		if m.undefined && m.skill == nil && m.control == nil {
			sk = "n/a"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", m.label, sk, ct, delta(m.skill, m.control))
	}
	b.WriteString("\n")
	b.WriteString("| Candidate | Accuracy | Passed | Failed | Skipped |\n| --------- | -------- | ------ | ------ | ------- |\n")
	for _, c := range rp.Cells {
		p, t, sk := c.SumTotals()
		acc := "n/a"
		if a, ok := c.AggregateAccuracy(rp.Aggregate); ok {
			acc = pct(&a)
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %d | %d |\n", esc(c.Candidate), acc, p, t-p, sk)
	}
	b.WriteString("\n")

	for _, e := range rp.Evals {
		rp.writeEval(&b, e)
	}
	return []byte(b.String())
}

func dash(s string) string {
	if s == "" {
		return "–"
	}
	return s
}

func delta2(d *float64) string {
	if d == nil {
		return "–"
	}
	return fmt.Sprintf("%+.0fpp", *d*100)
}

func (rp *Report) caseOf(c *Cell, evalID string) *CaseResult {
	for i := range c.Cases {
		if c.Cases[i].EvalID == evalID {
			return &c.Cases[i]
		}
	}
	return nil
}

func (rp *Report) writeEval(b *strings.Builder, e spec.EvalCase) {
	title := "Eval " + e.ID
	if e.Name != "" {
		title += ": " + e.Name
	}
	fmt.Fprintf(b, "### %s\n\n", title)
	if e.Trap != "" {
		fmt.Fprintf(b, "**Trap:** %s\n\n", strings.TrimSpace(e.Trap))
	}
	if e.ExpectedOutput != "" {
		fmt.Fprintf(b, "**Expected:** %s\n\n", strings.TrimSpace(e.ExpectedOutput))
	}

	if len(e.Resolved) > 0 {
		names := make([]string, len(e.Resolved))
		for i, f := range e.Resolved {
			names[i] = "`" + f.Path + "`"
		}
		fmt.Fprintf(b, "**Files:** %s\n\n", strings.Join(names, ", "))
	}

	head, sep := "| # | Assertion |", "| - | --------- |"
	for _, c := range rp.Cells {
		head += " " + esc(c.Candidate) + " |"
		sep += " --- |"
	}
	b.WriteString(head + "\n" + sep + "\n")

	for _, a := range e.Assertions {
		fmt.Fprintf(b, "| %s | %s |", esc(a.ID), esc(a.Text))
		for _, c := range rp.Cells {
			fmt.Fprintf(b, " %s |", rp.cellMark(c, e.ID, a.ID))
		}
		b.WriteString("\n")
	}
	b.WriteString("| | **Eval total** |")
	for _, c := range rp.Cells {
		cs := rp.caseOf(c, e.ID)
		if cs == nil {
			b.WriteString(" – |")
			continue
		}
		p, t, sk := caseSums(c, e.ID)
		if t == 0 {
			if n := sk; n > 0 {
				fmt.Fprintf(b, " **–** (%d skipped) |", n)
			} else {
				b.WriteString(" **–** |")
			}
			continue
		}
		if n := sk; n > 0 {
			fmt.Fprintf(b, " **%d/%d** (%d skipped) |", p, t, n)
		} else {
			fmt.Fprintf(b, " **%d/%d** |", p, t)
		}
	}
	b.WriteString("\n\n")

	for _, c := range rp.Cells {
		cs := rp.caseOf(c, e.ID)
		if cs == nil {
			continue
		}
		if c.Repeats() > 1 {
			// First failing repeat stands for the rest.
			var first *CaseResult
			k, n := 0, 0
			for _, m := range c.measured() {
				for i := range m.Cases {
					if m.Cases[i].EvalID != e.ID {
						continue
					}
					n++
					if failed(&m.Cases[i]) {
						k++
						if first == nil {
							first = &m.Cases[i]
						}
					}
				}
			}
			if first != nil {
				fmt.Fprintf(b, "**%s** output (failed %d of %d):\n\n%s\n\n", esc(c.Candidate), k, n, quoteBlock(first.Response))
			}
			continue
		}
		if !failed(cs) {
			continue
		}
		fmt.Fprintf(b, "**%s** output:\n\n%s\n\n", esc(c.Candidate), quoteBlock(cs.Response))
	}
}

// caseSums sums one eval's passed, scored and skipped counts over the cell's
// measured runs.
func caseSums(c *Cell, evalID string) (passed, total, skipped int) {
	for _, m := range c.measured() {
		for _, cs := range m.Cases {
			if cs.EvalID == evalID {
				p, t := cs.Totals()
				passed += p
				total += t
				skipped += cs.Skipped()
			}
		}
	}
	return
}

func failed(cs *CaseResult) bool {
	for _, a := range cs.Assertions {
		if a.Verdict == VerdictFail || a.Verdict == VerdictSkip {
			return true
		}
	}
	return cs.Error != ""
}

// repeatMark renders an assertion across repeats: verdict plus pass rate over
// the scored runs, then the first failing run's reason.
func repeatMark(c *Cell, evalID, assertID string) string {
	t := c.Tally(evalID, assertID)
	scored := t.Pass + t.Fail
	reason := func(verdicts ...string) string {
		for _, m := range c.measured() {
			for _, cs := range m.Cases {
				if cs.EvalID != evalID {
					continue
				}
				for _, a := range cs.Assertions {
					if a.ID == assertID && a.Reason != "" && slices.Contains(verdicts, a.Verdict) {
						return " " + esc(a.Reason)
					}
				}
			}
		}
		return ""
	}
	note := ""
	if t.Skip > 0 && scored > 0 {
		note = fmt.Sprintf(" (%d skipped)", t.Skip)
	}
	switch t.Verdict() {
	case VerdictPass:
		return fmt.Sprintf("✓ %d/%d%s", t.Pass, scored, note)
	case VerdictFail:
		return fmt.Sprintf("✗ %d/%d%s%s", t.Pass, scored, note, reason(VerdictFail))
	case VerdictFlaky:
		return fmt.Sprintf("~ %d/%d%s%s", t.Pass, scored, note, reason(VerdictFail))
	case VerdictSkip:
		return "⊘ skip:" + reason(VerdictSkip)
	case VerdictNA:
		return "n/a"
	}
	return "–"
}

func (rp *Report) cellMark(c *Cell, evalID, assertID string) string {
	cs := rp.caseOf(c, evalID)
	if cs == nil {
		return "–"
	}
	if c.Repeats() > 1 {
		return repeatMark(c, evalID, assertID)
	}
	for _, a := range cs.Assertions {
		if a.ID != assertID {
			continue
		}
		switch a.Verdict {
		case VerdictPass:
			return "✓"
		case VerdictNA:
			return "n/a"
		case VerdictSkip:
			return "⊘ skip: " + esc(a.Reason)
		}
		if a.Reason != "" {
			return "✗ " + esc(a.Reason)
		}
		return "✗"
	}
	return "–"
}
