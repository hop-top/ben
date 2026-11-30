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

	"gopkg.in/yaml.v3"
)

// ProseAssertion is one natural-language assertion to check against a
// response. ID is carried through to the verdict untouched.
type ProseAssertion struct {
	ID   string
	Text string
}

// ProseVerdict is eva's verdict on one assertion.
//
// Applicable is false when eva judged the assertion not applicable to the
// response (excluded from pass/fail). Skipped is true when eva could not
// evaluate it at all (for example no judge configured for an assertion that
// needs one); a skipped assertion is not Passed and Reason says why.
type ProseVerdict struct {
	ID         string
	Text       string
	Passed     bool
	Applicable bool
	Skipped    bool
	Score      float64
	Reason     string
}

// evaContractReport is the subset of eva's `run --contract --format json`
// report ben reads (cli/run_contract.py ContractRunReport.to_json).
type evaContractReport struct {
	Passed     bool `json:"passed"`
	Evaluators []struct {
		Score      float64 `json:"score"`
		Passed     bool    `json:"passed"`
		Applicable *bool   `json:"applicable"`
		Reason     *string `json:"reason"`
	} `json:"evaluators"`
	SkippedJudge []string `json:"skipped_judge"`
}

// EvaluateProse is the eva adapter's prose-assertion mode. It checks every
// assertion against response with eva's prose_assertion evaluator, through
//
//	eva run --contract <tmp.yaml> --input <tmp response> [--prompt <prompt>] --format json
//
// where the contract is {name, provider, assertions: [text...]}. eva compiles
// each assertion into one prose_assertion check (programmatic rule when the
// shape matches, llm_judge fallback otherwise) and reports one evaluator
// outcome per check, in assertion order. prompt is given to judge-backed
// checks and omitted when empty.
//
// Exit 0 and 1 are verdicts (eva writes the JSON report to stdout on pass and
// to stderr on fail); any other exit, an unparseable report, or a missing eva
// binary is an error. eva silently drops checks it cannot run (judge
// unconfigured) from "evaluators", which would misalign verdicts positionally;
// when the counts disagree EvaluateProse re-runs each assertion alone so every
// verdict is attributed exactly, marking the dropped ones Skipped.
func (a *EvaAdapter) EvaluateProse(ctx context.Context, prompt, response string, assertions []ProseAssertion) ([]ProseVerdict, error) {
	if len(assertions) == 0 {
		return nil, nil
	}
	dir, err := os.MkdirTemp("", "ben-eva-prose-")
	if err != nil {
		return nil, fmt.Errorf("eva prose: %w", err)
	}
	defer os.RemoveAll(dir)
	inPath := filepath.Join(dir, "input.txt")
	if err := os.WriteFile(inPath, []byte(response), 0o600); err != nil {
		return nil, fmt.Errorf("eva prose: %w", err)
	}

	batch, err := evaContract(ctx, dir, "batch", inPath, prompt, assertions)
	if err != nil {
		return nil, err
	}
	if len(batch.Evaluators) == len(assertions) {
		out := make([]ProseVerdict, len(assertions))
		for i, as := range assertions {
			out[i] = verdictFrom(as, batch, i)
		}
		return out, nil
	}

	// Misaligned: attribute exactly, one assertion per call.
	out := make([]ProseVerdict, len(assertions))
	for i, as := range assertions {
		one, err := evaContract(ctx, dir, fmt.Sprintf("one-%d", i), inPath, prompt, []ProseAssertion{as})
		if err != nil {
			return nil, err
		}
		if len(one.Evaluators) == 1 {
			out[i] = verdictFrom(as, one, 0)
			continue
		}
		why := "eva did not evaluate this assertion"
		if len(one.SkippedJudge) > 0 {
			why = strings.TrimPrefix(one.SkippedJudge[0], "prose_assertion: ")
		}
		out[i] = ProseVerdict{ID: as.ID, Text: as.Text, Skipped: true, Applicable: true, Reason: why}
	}
	return out, nil
}

func verdictFrom(as ProseAssertion, r *evaContractReport, i int) ProseVerdict {
	e := r.Evaluators[i]
	v := ProseVerdict{ID: as.ID, Text: as.Text, Passed: e.Passed, Applicable: true, Score: e.Score}
	if e.Applicable != nil {
		v.Applicable = *e.Applicable
	}
	if e.Reason != nil {
		v.Reason = *e.Reason
	}
	// eva scores a judge infra failure (unsupported param, endpoint down,
	// auth) as a failed check; it says nothing about the response.
	if !v.Passed && v.Applicable && strings.HasPrefix(v.Reason, "judge error:") {
		v.Skipped = true
	}
	return v
}

// evaContract writes a contract for assertions and runs eva against it.
func evaContract(ctx context.Context, dir, tag, inPath, prompt string, assertions []ProseAssertion) (*evaContractReport, error) {
	texts := make([]string, len(assertions))
	for i, a := range assertions {
		texts[i] = a.Text
	}
	doc, err := yaml.Marshal(map[string]any{
		"name":       "ben-skill-eval",
		"provider":   "ben",
		"assertions": texts,
	})
	if err != nil {
		return nil, fmt.Errorf("eva prose: build contract: %w", err)
	}
	cPath := filepath.Join(dir, tag+".yaml")
	if err := os.WriteFile(cPath, doc, 0o600); err != nil {
		return nil, fmt.Errorf("eva prose: %w", err)
	}
	args := []string{"run", "--contract", cPath, "--input", inPath}
	if prompt != "" {
		args = append(args, "--prompt", prompt)
	}
	args = append(args, "--format", "json")

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "eva", args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	var body []byte
	if runErr == nil {
		body = stdout.Bytes()
	} else {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		ee, ok := runErr.(*exec.ExitError)
		if !ok {
			return nil, fmt.Errorf("eva prose: run eva: %w", runErr)
		}
		if ee.ExitCode() != 1 {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = strings.TrimSpace(stdout.String())
			}
			return nil, fmt.Errorf("eva prose: eva exited %d: %s", ee.ExitCode(), msg)
		}
		body = stderr.Bytes()
	}
	var rep evaContractReport
	if err := json.Unmarshal(bytes.TrimSpace(body), &rep); err != nil {
		return nil, fmt.Errorf("eva prose: parse eva report: %w (output: %.200s)", err, strings.TrimSpace(string(body)))
	}
	return &rep, nil
}
