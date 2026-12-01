package skilleval

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"sort"
	"unicode"

	"hop.top/ben/internal/spec"
)

// LockVersion is the evals.lock.json schema version. Bump it when the
// document shape changes.
const LockVersion = 1

// Lock is the evals.lock.json document: a canonical, diffable record of what
// was evaluated and which assertions held in each (model, skill-state) cell.
//
// Canonical means: struct field order is fixed; evals, assertions, cells and
// results are sorted (natural order on ids, candidate name for cells); floats
// are rounded to 4 places; output is 2-space-indented JSON with a trailing
// newline and no HTML escaping. It carries no timestamp, run id, host, path,
// model response or judge reason, so two runs with the same verdicts produce
// identical bytes. ContentHash is the sha256 of the document encoded with
// that field omitted.
type Lock struct {
	LockVersion int        `json:"lock_version"`
	Suite       string     `json:"suite"`
	Skill       LockSkill  `json:"skill"`
	Evals       []LockEval `json:"evals"`
	Cells       []LockCell `json:"cells"`
	ContentHash string     `json:"content_hash,omitempty"`
}

// LockSkill identifies the skill and pins its injected text by hash.
type LockSkill struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	SHA256  string `json:"sha256"`
}

// LockEval pins one eval case: its prompt by hash, its assertions verbatim.
type LockEval struct {
	ID           string          `json:"id"`
	PromptSHA256 string          `json:"prompt_sha256"`
	Files        []LockFile      `json:"files,omitempty"`
	Assertions   []LockAssertion `json:"assertions"`
}

// LockFile pins one fixture file of an eval by path and content hash. The
// field is omitted for evals without files, so such locks are unchanged.
type LockFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// LockAssertion is an assertion id and text.
type LockAssertion struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// LockCell is one (model, skill-state) candidate's outcome.
type LockCell struct {
	Candidate  string   `json:"candidate"`
	Model      string   `json:"model,omitempty"`
	SkillState string   `json:"skill_state"`
	Accuracy   *float64 `json:"accuracy"` // null when nothing was scored
	Passed     int      `json:"passed"`
	Total      int      `json:"total"` // scored: passed + failed
	Skipped    int      `json:"skipped"`
	// Repeat is the measured-run count; omitted for a single run. When set,
	// accuracy is the --aggregate of the per-run accuracies, and passed,
	// total and skipped sum the runs.
	Repeat  int          `json:"repeat,omitempty"`
	Results []LockResult `json:"results"`
}

// LockResult is one assertion's verdict in one cell.
type LockResult struct {
	Eval      string `json:"eval"`
	Assertion string `json:"assertion"`
	Verdict   string `json:"verdict"`
	// Per-run counts, set only when the cell has repeat > 1. Verdict is then
	// pass, fail, flaky or skip across the measured runs.
	Passed  *int `json:"passed,omitempty"`
	Failed  *int `json:"failed,omitempty"`
	Skipped *int `json:"skipped,omitempty"`
}

// VerdictMissing marks an assertion with no result in a cell (a filtered or
// partial run).
const VerdictMissing = "missing"

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(h[:])
}

// NewLock builds the canonical lock document for the report.
func (rp *Report) NewLock() *Lock {
	l := &Lock{
		LockVersion: LockVersion,
		Suite:       rp.Suite,
		Skill:       LockSkill{Name: rp.Skill.Name, Version: rp.Skill.Version, SHA256: sha(rp.SkillText)},
		Evals:       []LockEval{},
		Cells:       []LockCell{},
	}
	evals := append([]spec.EvalCase(nil), rp.Evals...)
	sort.SliceStable(evals, func(i, j int) bool { return naturalLess(evals[i].ID, evals[j].ID) })
	for _, e := range evals {
		le := LockEval{ID: e.ID, PromptSHA256: sha(e.Prompt), Assertions: []LockAssertion{}}
		for _, f := range e.Resolved {
			le.Files = append(le.Files, LockFile{Path: f.Path, SHA256: f.SHA256})
		}
		as := append([]spec.Assertion(nil), e.Assertions...)
		sort.SliceStable(as, func(i, j int) bool { return naturalLess(as[i].ID, as[j].ID) })
		for _, a := range as {
			le.Assertions = append(le.Assertions, LockAssertion{ID: a.ID, Text: a.Text})
		}
		l.Evals = append(l.Evals, le)
	}

	cells := append([]*Cell(nil), rp.Cells...)
	sort.SliceStable(cells, func(i, j int) bool { return cells[i].Candidate < cells[j].Candidate })
	for _, c := range cells {
		p, t, sk := c.SumTotals()
		lc := LockCell{
			Candidate: c.Candidate, Model: c.Model, SkillState: c.State,
			Passed: p, Total: t, Skipped: sk, Results: []LockResult{},
		}
		repeated := c.Repeats() > 1
		if repeated {
			lc.Repeat = c.Repeats()
		}
		if acc, ok := c.AggregateAccuracy(rp.Aggregate); ok {
			r := round4(acc)
			lc.Accuracy = &r
		}
		for _, e := range l.Evals {
			cs := rp.caseOf(c, e.ID)
			for _, a := range e.Assertions {
				if repeated {
					tl := c.Tally(e.ID, a.ID)
					lr := LockResult{Eval: e.ID, Assertion: a.ID, Verdict: tl.Verdict()}
					if lr.Verdict != VerdictMissing {
						lr.Passed, lr.Failed, lr.Skipped = &tl.Pass, &tl.Fail, &tl.Skip
					}
					lc.Results = append(lc.Results, lr)
					continue
				}
				v := VerdictMissing
				if cs != nil {
					for _, r := range cs.Assertions {
						if r.ID == a.ID {
							v = r.Verdict
							break
						}
					}
				}
				lc.Results = append(lc.Results, LockResult{Eval: e.ID, Assertion: a.ID, Verdict: v})
			}
		}
		l.Cells = append(l.Cells, lc)
	}
	return l
}

// Lock returns the canonical evals.lock.json bytes with ContentHash set.
func (rp *Report) Lock() ([]byte, error) {
	l := rp.NewLock()
	body, err := encodeLock(l)
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256(body)
	l.ContentHash = "sha256:" + hex.EncodeToString(h[:])
	return encodeLock(l)
}

func encodeLock(l *Lock) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(l); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func round4(f float64) float64 { return math.Round(f*1e4) / 1e4 }

// naturalLess orders ids so numeric runs compare by value: "2" < "10",
// "1.2" < "1.10". Ties fall back to plain string order.
func naturalLess(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	i, j := 0, 0
	for i < len(ra) && j < len(rb) {
		if unicode.IsDigit(ra[i]) && unicode.IsDigit(rb[j]) {
			si := i
			for i < len(ra) && unicode.IsDigit(ra[i]) {
				i++
			}
			sj := j
			for j < len(rb) && unicode.IsDigit(rb[j]) {
				j++
			}
			na, nb := trimZeros(string(ra[si:i])), trimZeros(string(rb[sj:j]))
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		if ra[i] != rb[j] {
			return ra[i] < rb[j]
		}
		i++
		j++
	}
	if len(ra)-i != len(rb)-j {
		return len(ra)-i < len(rb)-j
	}
	return a < b
}

func trimZeros(s string) string {
	for len(s) > 1 && s[0] == '0' {
		s = s[1:]
	}
	return s
}
