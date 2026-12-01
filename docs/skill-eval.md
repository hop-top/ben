# Skill evals

Measure what a skill changes. A `kind: skill-eval` suite runs adversarial
cases against each model twice, once with the skill injected into the prompt
and once without (the control), scores every assertion, and writes a diffable
report.

Input is the [cc-skills](https://github.com/samber/cc-skills) `evals.json`
format, read unmodified. Assertions are scored by
[eva's `prose_assertion` evaluator](https://github.com/hop-top/eva/blob/main/docs/evaluators/prose-assertion.md).

## Quickstart

Needs `eva` on PATH and API keys for the models in the suite (the `llm`
adapter reads `ANTHROPIC_API_KEY` / `OPENAI_API_KEY`). Assertions that need a
judge use eva's own judge configuration.

```yaml
# my-skill.yaml
kind: skill-eval
name: my-skill
skill:
  version: v1.0.0
  file: skills/my-skill/SKILL.md          # injected as the prompt prefix
evals_file: skills/my-skill/evals/evals.json   # cc-skills file, as is
candidates:
  - name: haiku
    adapter: skill-prompt
    model: claude-haiku-5-5
  - name: gpt-mini
    adapter: skill-prompt
    model: gpt-4o-mini
```

```sh
ben run --suite my-skill.yaml --evals-dir out/     # EVALUATIONS.md + evals.lock.json
ben run --suite my-skill.yaml --dry-run            # plan only, no model calls
ben run --suite my-skill.yaml --candidate haiku/skill,haiku/control
```

A runnable example ships at `suites/conventional-commit.yaml`; it loads
offline, running it calls real models.

CI usage: coming. The same command runs unchanged in any CI job today; a
packaged GitHub Action is not available yet.

## Suite reference

| Field | Meaning |
|-------|---------|
| `kind` | `skill-eval`. Absent or `benchmark` is the default kind; existing suites are unaffected. |
| `skill.name` | Skill name in reports. Defaults to the evals file's `skill_name`. |
| `skill.version` | Free text shown in reports (optional). |
| `skill.file` / `skill.content` | The text injected before each prompt in the `skill` state. Exactly one; `file` is relative to the suite file. |
| `evals` | Inline cases (below). |
| `evals_file` | Path to a cc-skills `evals.json`, relative to the suite file. Exclusive with `evals`. |
| `candidates` | `adapter: skill-prompt` candidates only (below). |
| `metrics`, `scorer` | Default to `[accuracy, latency_ms]` and `single:accuracy:desc`. |

Validation errors name the field, for example
`evals[2].assertions[1]: empty assertion text` or
`candidate "x": kind skill-eval needs adapter skill-prompt, got "cli"`.

### Eval cases

```yaml
evals:
  - id: 1
    name: short title            # optional
    prompt: "..."                # sent to the model
    trap: "..."                  # prose: what the model falls into without the skill
    expected_output: "..."       # prose: what a good answer looks like
    files: [fixtures/a.go]       # injected after the prompt (see Eval files)
    assertions:
      - "branch name starts with 'feat/'"        # bare string
      - {id: 1.2, text: "does NOT contain 'worktree'"}
```

Assertion ids default to `<evalId>.<n>`. Ids must be unique within an eval.

### Eval files

`files` lists fixture text files an eval's prompt depends on. They are read at
load and appended to the prompt, identically in the `skill` and `control`
states (only the skill prefix differs between them), one block per file in
listed order:

````
<prompt>

File: fixtures/a.go
```
<content>
```
````

The fence is longer than any backtick run inside the file. Paths are relative
to the `evals.json` directory (to the suite file for inline `evals`). Load
fails, naming the eval id and path, on: a missing file; an absolute path or one
leaving that directory (`..`, or a symlink out); a directory; a binary file
(NUL byte or invalid UTF-8); a file over 64 KiB; an eval's files over 256 KiB
in total; the same path listed twice. The judge still sees only the bare
prompt.

With a `cli`/plugin inner adapter the files are part of
`{{input.skill_prompt}}` (and `{{input.prompt}}`); `{{input.skill_prefix}}`
stays the skill alone.

### cc-skills evals.json

Accepted shapes: `{skill_name, metadata, evals: [...]}` or a bare list of
evals. Per eval: `id` (number or string), `prompt`, optional `name`, `trap`,
`expected_output`, `files` (list or null), `assertions`: each a string, or an
object with `description` (cc-skills) or `text`, plus optional `id`. Unknown
fields are ignored. Validation is structural and hand-written; errors carry
the path, for example `evals[3].assertions[1]: object needs description or text`.

## The `skill-prompt` adapter

Holds the model constant and varies only the prompt prefix. A candidate

```yaml
- name: haiku
  adapter: skill-prompt
  model: claude-haiku-5-5
  inner: llm                 # model adapter that gets the prompt; default llm
  skill_states: [skill, control]   # default both
```

expands at load into one candidate per state, named `haiku/skill` and
`haiku/control`, in declaration order. List several models to sweep
`(model x skill-state)`; the expanded candidates are ordinary candidates, so
`--candidate`, `--order`, `ben compare` and the scorers work on them as is.

Per call, the prompt is `<skill text>\n\n<prompt>` in the `skill` state and
the bare prompt in `control`. The inner adapter is `llm` (default), `cli`, or
a binary plugin adapter; `eva` and `skill-prompt` are rejected.

- `llm` inner: nothing else to set.
- `cli` / plugin inner: the prompt arrives as `{{input.skill_prompt}}` (and
  the prefix alone as `{{input.skill_prefix}}`); reference it from `cmd`/`args`.
  Prefer argv form (`cmd` + `args`) so the text is never shell-parsed.

`skill-prompt` also works in a default-kind suite (top-level `skill:` block
required), for ad-hoc skill A/B runs without assertions.

## Scoring

Each assertion becomes one eva `prose_assertion` check
(`eva run --contract ... --input <response> --prompt <eval prompt> --format json`).
eva routes rule-shaped assertions ("does NOT contain 'x'", "starts with
'y'", length limits) to programmatic evaluators and the rest to its LLM judge.
Per candidate, `accuracy` is passed / (passed + failed) over all evals; skips
do not count against it. If nothing was scored (all skipped or n/a) accuracy is
undefined: the metric is omitted for that candidate (it ranks last, like any
missing metric), and the report and lock show n/a / null, never 0 or 1. The
`assertions_skipped` metric carries the skip count.

| Verdict | Counts |
|---------|--------|
| pass | scored, passed |
| fail | scored, failed (a failed model call fails that eval's assertions) |
| skip | not scored: eva could not run it (for example no judge configured); counted and shown separately |
| na | excluded: eva judged it not applicable |

Per-candidate detail (responses, verdicts) is stored in the run's
`raw_output`, so `ben show <run> --format json` has everything.

## Artifacts

`--evals-dir <dir>` writes two siblings after the run (kind `skill-eval` only):

- `EVALUATIONS.md`: summary row for the skill; per-model with/without/delta;
  a per-candidate table (accuracy, passed, failed, skipped); then per eval a `### Eval N` section with the `trap` and `expected_output`
  prose and, if the eval has files, a `**Files:**` line (names only) above a matrix (rows = assertions, columns = candidates, i.e.
  `(model, skill-state)`), an eval total row, and the model's response quoted
  (first 400 characters) for each failing candidate.
- `evals.lock.json`: canonical, diffable record. `lock_version: 1`; the skill
  text and each prompt pinned by sha256; per candidate `accuracy`, `passed`,
  `total` (scored), `skipped` and a verdict per assertion (`accuracy` is null
  when nothing was scored); `content_hash` = sha256 of the document
  without that field. Per eval, `files` (omitted when none) pins each file's
  `path` and `sha256` in listed order, so changing a fixture changes the lock
  and `content_hash`; locks of file-less suites are byte-identical to before.
  Ids sort naturally (`2` before `10`), cells by
  candidate name, floats round to 4 places. It holds no timestamp, run id,
  path, response or judge reason, so reruns with the same verdicts are
  byte-identical; commit it and review verdict changes in PRs.

### Repeats

With `repeat` > 1 each measured run (warmups excluded) is kept in the cell's
`raw_output` (`runs`). An assertion's verdict across repeats is `pass` (passed
in every scored run), `fail` (failed in every scored run), `flaky` (mixed) or
`skip` (skipped in all); skips in some runs are only counted. A cell's accuracy
is each run's accuracy (skips excluded; undefined runs dropped) combined with
`--aggregate` (mean by default), the same value the `accuracy` metric has, so
report, lock and metric agree. `assertions_flaky` is an extra plugin metric.

- `EVALUATIONS.md`: matrix cells read `✓ 5/5`, `✗ 0/5`, `~ 3/5` (passed/scored);
  a failing cell quotes the first failing run's response, headed
  `output (failed k of n):`. Passed/failed/skipped and eval totals sum the runs.
- `evals.lock.json`: per cell `repeat` (count) and per assertion `passed`,
  `failed`, `skipped` counts beside `verdict`; `passed`/`total`/`skipped` sum
  the runs. Both are omitted when repeat is 1, so such files are unchanged and
  `lock_version` stays 1 (additive fields).

Both files are deterministic: candidates follow suite order, and a partial run
(`--candidate`) simply omits the missing columns.

## Related

- [README](../README.md#adapters), [cheatsheet](cheatsheet.md)
- eva: [prose-assertion evaluator](https://github.com/hop-top/eva/blob/main/docs/evaluators/prose-assertion.md)
