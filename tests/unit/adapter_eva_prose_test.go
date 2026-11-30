package unit_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
	"hop.top/ben/internal/adapter"
)

// proseFakeEva emulates `eva run --contract C --input I [--prompt P] --format json`.
// Assertions whose text contains FAILME fail, JUDGEERR fail with eva's
// "judge error:" infra reason, SKIPME land in skipped_judge,
// NAME is n/a. Args are logged to $REC. JSON goes to stdout on pass and to
// stderr (exit 1) on fail, as real eva does.
const proseFakeEva = `
REC="${EVA_REC:-/dev/null}"
echo "$@" >> "$REC"
c=""; i=""
while [ $# -gt 0 ]; do
  case "$1" in
    --contract) c="$2"; shift;;
    --input) i="$2"; shift;;
  esac
  shift
done
[ -f "$c" ] || { echo "no contract" >&2; exit 2; }
cp "$c" "${EVA_CONTRACT_COPY:-/dev/null}" 2>/dev/null
cp "$i" "${EVA_INPUT_COPY:-/dev/null}" 2>/dev/null
pass=1; ev=""; sk=""
while IFS= read -r line; do
  case "$line" in
    *"- "*) text="${line#*- }" ;;
    *) continue ;;
  esac
  case "$text" in
    *SKIPME*) sk="$sk\"prose_assertion: no judge configured\","; continue;;
    *JUDGEERR*) p=false; s=0.0; r="\"judge error: UnsupportedParamsError: bad param\""; pass=0;;
    *FAILME*) p=false; s=0.0; r="\"nope\""; pass=0;;
    *NAME*) p=true; s=1.0; r="\"n/a\""; ap=false;;
    *) p=true; s=1.0; r=null;;
  esac
  ap=true; case "$text" in *NAME*) ap=false;; esac
  ev="$ev{\"name\":\"prose_assertion\",\"mode\":\"binary\",\"min_score\":1.0,\"score\":$s,\"passed\":$p,\"applicable\":$ap,\"reason\":$r,\"duration_ms\":1},"
done < "$c"
out="{\"contract\":\"ben-skill-eval\",\"passed\":$([ $pass = 1 ] && echo true || echo false),\"duration_ms\":1,\"evaluators\":[${ev%,}],\"skipped\":[],\"skipped_judge\":[${sk%,}],\"judge_tokens\":0,\"judge_cost_usd\":null}"
if [ $pass = 1 ]; then echo "$out"; exit 0; else echo "$out" >&2; exit 1; fi
`

func TestEvaProse_AllPassStdout(t *testing.T) {
	rec := filepath.Join(t.TempDir(), "rec")
	t.Setenv("EVA_REC", rec)
	defer withPath(t, fakeEva(t, proseFakeEva))()
	vs, err := adapter.NewEva().EvaluateProse(context.Background(), "the prompt", "the response",
		[]adapter.ProseAssertion{{ID: "1.1", Text: "starts with 'feat/'"}, {ID: "1.2", Text: "is short"}})
	require.NoError(t, err)
	require.Len(t, vs, 2)
	for _, v := range vs {
		assert.True(t, v.Passed)
		assert.True(t, v.Applicable)
	}
	assert.Equal(t, "1.1", vs[0].ID)
	assert.Equal(t, "starts with 'feat/'", vs[0].Text)
	args, _ := os.ReadFile(rec)
	assert.Contains(t, string(args), "run --contract")
	assert.Contains(t, string(args), "--format json")
	assert.Contains(t, string(args), "--prompt the prompt")
}

func TestEvaProse_ContractAndInputContent(t *testing.T) {
	d := t.TempDir()
	t.Setenv("EVA_CONTRACT_COPY", filepath.Join(d, "c.yaml"))
	t.Setenv("EVA_INPUT_COPY", filepath.Join(d, "i.txt"))
	defer withPath(t, fakeEva(t, proseFakeEva))()
	_, err := adapter.NewEva().EvaluateProse(context.Background(), "p", "RESPONSE: a: b",
		[]adapter.ProseAssertion{{ID: "x", Text: "has 'quote' and: colon"}})
	require.NoError(t, err)
	c, _ := os.ReadFile(filepath.Join(d, "c.yaml"))
	var doc struct {
		Name       string   `yaml:"name"`
		Provider   string   `yaml:"provider"`
		Assertions []string `yaml:"assertions"`
	}
	require.NoError(t, yaml.Unmarshal(c, &doc))
	assert.Equal(t, "ben-skill-eval", doc.Name)
	assert.Equal(t, "ben", doc.Provider)
	assert.Equal(t, []string{"has 'quote' and: colon"}, doc.Assertions)
	i, _ := os.ReadFile(filepath.Join(d, "i.txt"))
	assert.Equal(t, "RESPONSE: a: b", string(i))
}

func TestEvaProse_FailureJSONOnStderr(t *testing.T) {
	defer withPath(t, fakeEva(t, proseFakeEva))()
	vs, err := adapter.NewEva().EvaluateProse(context.Background(), "p", "r",
		[]adapter.ProseAssertion{{ID: "a", Text: "ok"}, {ID: "b", Text: "FAILME x"}, {ID: "c", Text: "NAME"}})
	require.NoError(t, err, "exit 1 is a verdict, not an error")
	require.Len(t, vs, 3)
	assert.True(t, vs[0].Passed)
	assert.False(t, vs[1].Passed)
	assert.Equal(t, "nope", vs[1].Reason)
	assert.False(t, vs[2].Applicable, "n/a carried through")
}

func TestEvaProse_SkippedAssertionsAlignedByFallback(t *testing.T) {
	rec := filepath.Join(t.TempDir(), "rec")
	t.Setenv("EVA_REC", rec)
	defer withPath(t, fakeEva(t, proseFakeEva))()
	vs, err := adapter.NewEva().EvaluateProse(context.Background(), "p", "r",
		[]adapter.ProseAssertion{{ID: "a", Text: "ok"}, {ID: "b", Text: "SKIPME judge"}, {ID: "c", Text: "FAILME"}})
	require.NoError(t, err)
	require.Len(t, vs, 3)
	assert.True(t, vs[0].Passed)
	assert.True(t, vs[1].Skipped, "skipped assertion identified exactly")
	assert.False(t, vs[1].Passed)
	assert.Contains(t, vs[1].Reason, "no judge configured")
	assert.False(t, vs[2].Passed)
	assert.False(t, vs[2].Skipped)
	args, _ := os.ReadFile(rec)
	assert.Equal(t, 1+3, len(splitLines(string(args))), "one batch call, then one per assertion")
}

func TestEvaProse_BadInputExitIsError(t *testing.T) {
	defer withPath(t, fakeEva(t, `echo "Error: bad contract" >&2; exit 2`))()
	_, err := adapter.NewEva().EvaluateProse(context.Background(), "p", "r", []adapter.ProseAssertion{{ID: "a", Text: "x"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bad contract")
}

func TestEvaProse_MissingBinaryIsError(t *testing.T) {
	defer withPath(t, t.TempDir())()
	_, err := adapter.NewEva().EvaluateProse(context.Background(), "p", "r", []adapter.ProseAssertion{{ID: "a", Text: "x"}})
	require.Error(t, err)
}

func TestEvaProse_GarbageOutputIsError(t *testing.T) {
	defer withPath(t, fakeEva(t, `echo "not json"; exit 0`))()
	_, err := adapter.NewEva().EvaluateProse(context.Background(), "p", "r", []adapter.ProseAssertion{{ID: "a", Text: "x"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parse")
}

func TestEvaProse_EmptyPromptOmitsFlag(t *testing.T) {
	rec := filepath.Join(t.TempDir(), "rec")
	t.Setenv("EVA_REC", rec)
	defer withPath(t, fakeEva(t, proseFakeEva))()
	_, err := adapter.NewEva().EvaluateProse(context.Background(), "", "r", []adapter.ProseAssertion{{ID: "a", Text: "x"}})
	require.NoError(t, err)
	args, _ := os.ReadFile(rec)
	assert.NotContains(t, string(args), "--prompt")
}

func splitLines(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == '\n' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// eva reports a judge infra failure (unsupported param, endpoint down) as a
// failed check with a "judge error:" reason. That is not a model failure:
// ben records a skip so accuracy is not dragged down.
func TestEvaProse_JudgeErrorIsSkip(t *testing.T) {
	defer withPath(t, fakeEva(t, proseFakeEva))()
	vs, err := adapter.NewEva().EvaluateProse(context.Background(), "p", "r",
		[]adapter.ProseAssertion{{ID: "a", Text: "ok"}, {ID: "b", Text: "JUDGEERR x"}, {ID: "c", Text: "FAILME y"}})
	require.NoError(t, err)
	require.Len(t, vs, 3)
	assert.True(t, vs[0].Passed)
	assert.True(t, vs[1].Skipped)
	assert.Contains(t, vs[1].Reason, "judge error:")
	assert.False(t, vs[2].Skipped, "a plain failed check stays a fail")
	assert.False(t, vs[2].Passed)
}
