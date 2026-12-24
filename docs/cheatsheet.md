# ben Cheatsheet

General-purpose benchmarking CLI. Answers: "which approach is better, and by how much?"
Scannable in 30 seconds.

---

## Concepts

```
Suite     — YAML spec file: task + candidates + metrics + scorer
Candidate — one approach being benchmarked (CLI tool, LLM, adapter)
Adapter   — how ben invokes a candidate: cli | llm | eva | <plugin>
Metric    — what to measure per candidate run
Scorer    — how to rank candidates: raw | single:<metric> | weighted
Run       — one execution record; persisted to .ben/ or XDG data dir
```

---

## Config

Default precedence (highest first):

1. `--config <path>` flag (explicit override)
2. project: `./.ben.yaml` or `./.ben/ben.yaml`
3. user: `$XDG_CONFIG_HOME/ben/ben.yaml`
4. system: `/etc/ben/ben.yaml`

```bash
ben --config ./custom.yaml run ...   # explicit override
ben config path                      # highest existing config file
ben config paths --format json       # full ordered chain
```

Key config fields:

```yaml
format: table                        # default output format: table | json | yaml
registry:
  url: https://registry.example.com  # required for push/pull
plugins:
  metrics:
    - name: quality
      type: llm_judge
      model: claude-sonnet-4-6
      prompt: "Rate 1-10: {{output}}"
```

---

## Run

### Inline (quick test)

```bash
ben run --task "sort a list of numbers" \
        --candidates "jq=cli=jq -s 'sort'" \
        --candidates "python=cli=python3 sort.py"

# inline with scorer
ben run --task "echo hello" \
        --candidates "a=cli=echo hello" \
        --candidates "b=cli=printf hello" \
        --metric latency_ms \
        --scorer single:latency_ms

# run only some of a suite's candidates (repeatable / comma-separated)
ben run --suite suites/gsm8k.yaml --candidate xray,grep
# result records metadata.candidates_filter; ranking covers the subset only

# pass input key=value to template
ben run --suite suites/gsm8k.yaml \
        --input dataset=suites/testdata/gsm8k-sample.yaml
```

### From suite YAML

```bash
ben run --suite ./suites/gsm8k.yaml
ben run --suite .ben/suites/my-suite.yaml
```

### Candidate format

```
name=adapter=cmd      (flag form)
name,adapter,cmd      (spec form)

adapter: cli          shell command; cmd = the command string
         llm          LLM call; endpoint: {provider,base_url,model,api_key_env} (docs/llm-endpoints.md)
         eva          evaluation harness; cmd = dataset path
         <plugin>     binary on PATH named ben-adapter-<name>
```

### Output formats

```bash
ben run --suite ... --format table    # default human-readable
ben run --suite ... --format json
ben run --suite ... --format yaml
ben run --suite ... --format <plugin> # binary reporter: ben-reporter-<name>
```

---

## Suites

```bash
ben suite list                       # all known suites (XDG + .ben/suites/)
ben suite list --format json
ben suite show <name>                # human-readable detail
ben suite show <name> --format yaml  # full spec dump
```

Suite YAML structure:

```yaml
name: my-suite
description: "..."
version: 1

task:
  prompt: "describe the task"
  input:
    key: value                        # {{input.key}} in candidate cmd or args; task.prompt is {{input.prompt}}

candidates:
  - name: tool-a
    adapter: cli
    cmd: "tool-a --flag {{input.key}}"
  - name: tool-b-direct               # no shell: cmd is the program; use for free text ({{input.prompt}})
    adapter: cli
    cmd: tool-b
    args: ["--flag", "{{input.key}}"]
  - name: model-x
    adapter: llm
    model: claude-sonnet-4-6

metrics:
  - latency_ms
  - exit_code
  - output_size
  - output_lines
  - cpu_user_ms                       # cli adapter
  - cpu_sys_ms                        # cli adapter
  - cpu_ms                            # user + sys
  - max_rss_kb                        # peak RSS, KiB (unix)
  - accuracy                          # eva adapter only
  - accuracy.<category>               # eva per-category pass fraction
  - cost_usd                          # eva adapter only
  - <plugin-metric>                   # llm_judge or binary plugin

scorer:
  strategy: single                    # single:<metric> | weighted | raw
  weights:
    latency_ms: 0.7
    output_size: 0.3

registry:
  push: false

repeat: 20                            # measured runs per candidate (default 1)
warmup: 3                             # discarded runs first (default 0)
aggregate: median                     # mean (default) | median | p95 (kept in metrics)
# per cli candidate: prepare: "<sh cmd, untimed, before every run>"
#                    input_file: path # piped to stdin
#                    env: {KEY: "v {{input.x}}"}  # overlay on ben's env; also seen by prepare
#                    clear_env: true  # child env = ONLY env: (no PATH added; cmd lookup uses ben's PATH)
```

CLI: `ben run --repeat 20 --warmup 3 --aggregate p95 ...`. JSON has `trials` +
`metric_stats` (n/mean/median/p95/min/max/stddev) per metric; table shows
`value±stddev`.

Hostname is omitted from results by default; `ben run --record-host` adds
`metadata.host`.

Suite scan dirs (in order):
1. `~/.local/share/ben/suites/`
2. `.ben/suites/`

---

## Skill evals

```bash
ben run --suite suites/conventional-commit.yaml --evals-dir out/   # EVALUATIONS.md + evals.lock.json
ben run --suite suites/conventional-commit.yaml --candidate haiku/skill,haiku/control
```

`kind: skill-eval` + `adapter: skill-prompt` sweep (model x skill-state);
see [skill-eval.md](skill-eval.md).

## Built-in Metrics

| Metric         | What it measures                       |
|----------------|----------------------------------------|
| `latency_ms`   | wall-clock duration in ms (fractional, ns-precision) |
| `exit_code`    | process exit code                      |
| `output_size`  | byte length of combined output         |
| `output_lines` | line count of output                   |
| `accuracy`     | passed cases / scored cases (eva adapter; a case passes when all its evaluators pass) |
| `accuracy.<category>` | per-category fraction (eva `categories`; name lowercased, non `[a-z0-9_-]` -> `_`) |
| `cost_usd`     | LLM token cost in USD (eva/llm)        |
| `cpu_user_ms`  | child user CPU ms (cli; omitted if unmeasured) |
| `cpu_sys_ms`   | child kernel CPU ms (cli)              |
| `cpu_ms`       | `cpu_user_ms` + `cpu_sys_ms`           |
| `max_rss_kb`   | peak RSS in KiB (cli, unix)            |

CPU/RSS cover the shell plus waited descendants; set `args` on the candidate to
run without a shell and measure only the target. Unwaited (daemonised)
children are not counted. All four are lower-is-better.

### Scorers

| Strategy                         | Meaning                                 |
|----------------------------------|-----------------------------------------|
| `raw`                            | no ranking; collect metrics only        |
| `single:<metric>`                | rank by one metric, best first          |
| `weighted:<m>=<w>,<m>=<w>,...`   | weighted sum; rank highest score first  |

Direction is per metric: lower-is-better = `latency_ms`, `cpu_*_ms`,
`max_rss_kb`, `cost_usd`, `tokens`, `exit_code`; everything else (incl.
plugin metrics unless they declare `direction: lower`) is higher-is-better.
`weighted:` inverts lower-is-better metrics so the fastest candidate wins.

---

## List & Show (Past Runs)

```bash
ben list                             # 10 most recent runs
ben list --last 25
ben list --suite gsm8k               # filter by suite name
ben list --format json

ben show <run-id>                    # full detail of a single run
ben show <run-id> --format json
```

---

## Regression gate (exit 4, BEN_REGRESSION)

```bash
ben run ... --fail-on 'accuracy<0.9' --fail-on 'latency_ms>500'   # absolute, fails when true
ben run ... --baseline <run-id> --fail-on 'accuracy:-0.05'        # worse than baseline by > 0.05
ben run ... --baseline <run-id> --fail-on 'latency_ms:+50'        # sign = worse direction
ben run ... --dry-run --fail-on ...                               # validate only
ben compare --fail-on-regression --threshold accuracy=0.05 <a> <b>
```

Ops: `< <= > >= == !=`. Run is persisted before the gate decides. Process exit status (`$?`) is 4 on failure.
Bad expression / unknown metric / `metric:slack` without `--baseline`: exit 2.

---

## Compare (Two Runs)

```bash
ben compare <run-id-a> <run-id-b>
ben compare <run-id-a> <run-id-b> --format json
ben compare --baseline <run-id-a> <run-id-b>   # same as positional run-a
```

Shows per-candidate, per-metric delta (B − A) and winner in each run.

A metric present in one run only: `run_a`/`run_b` is `null` on the absent
side and `delta` is `null` (JSON/YAML); table shows `-`. Never 0. Gate still
fails a threshold metric missing on either side.

Only candidates present in both runs are compared and gated (e.g. a full run
vs. one made with `--candidate`). Dropped candidates warn on stderr
(`--quiet` suppresses) and appear as `dropped_candidates` (`only_in_a`,
`only_in_b`) plus `filters_differ` in `--format json|yaml`. No shared
candidate: `BEN_NO_COMMON_CANDIDATES`, exit code 2. `--strict-candidates`
keeps the old behavior: a run-a candidate absent from run-b fails the gate.

---

## Dry-run

`run` and `registry push`/`registry pull` accept `--dry-run` and emit
a structured Plan instead of executing. The Plan describes the
intended effects so agents (and humans) can preview before committing.

```bash
ben run --suite ... --dry-run --format json
ben registry push <run-id> --dry-run
```

---

## Registry (Share Runs)

Requires `registry.url` in config.

```bash
ben registry push <run-id>           # push local run to remote
ben registry pull                    # pull all runs from remote
ben registry pull --suite gsm8k      # filter by suite
ben registry push <run-id> --format json   # {run_id, remote_id, registry_url}
ben registry pull --format json            # {suite, registry_url, count, run_ids}
```

---

## Plugins

### Adapter plugins

Binary on PATH named `ben-adapter-<name>`:

```bash
# invoked by ben as:
ben-adapter-playwright --task "..." --candidate-name "..."
```

### Reporter plugins

Binary on PATH named `ben-reporter-<name>`:

```bash
ben run --suite ... --format playwright   # invokes ben-reporter-playwright
```

### Metric plugins (llm_judge)

Declared in `ben.yaml`:

```yaml
plugins:
  metrics:
    - name: quality
      type: llm_judge
      model: claude-sonnet-4-6
      prompt: "Rate quality 1–10: {{output}}"
```

Reference in suite YAML: `metrics: [quality]`

---

## Data Storage

```
.ben/              project-local (auto-detected if dir exists)
~/.local/share/ben/ XDG fallback (global)
```

Run record key fields: `run_id`, `suite`, `timestamp`, `winner`, `scorer`,
`candidates[].metrics`, `candidates[].score`, `candidates[].rank`

---

## Capability Manifest (Agents)

```bash
ben spec --version                   # {"schema_version":"1.0"}
ben spec --format json               # full machine-readable manifest
ben --api-version=1.0 ...            # negotiate compatibility mode
```

Schema bumps:
- MAJOR: rename or remove a command, flag, or output field
- MINOR: additive (new command, new flag with safe default, new field)

---

## Delegation Safety

```bash
ben registry push <id> --confirm=yes        # auto-confirm prompts
ben run --suite ... --max-ops=10            # cap mutating ops per invocation
ben run --suite ... --policy=ci             # named policy from
                                            # $XDG_CONFIG_HOME/ben/policies/ci.yaml
```

Side-effect tags per command (visible via `ben spec`):

| Command           | Side-effect | Idempotent  |
|-------------------|-------------|-------------|
| `run`             | write       | no          |
| `list`            | read        | yes         |
| `show`            | read        | yes         |
| `compare`         | read        | yes         |
| `suite list/show` | read        | yes         |
| `registry push`   | write       | conditional |
| `registry pull`   | write       | yes         |

---

## Error Reference

| Symptom | Fix |
|---------|-----|
| `unknown adapter "x"` | add `ben-adapter-x` binary to PATH |
| `metric "x" unavailable` | check metric name; ensure plugin loaded |
| `registry.url not configured` | add to ben.yaml under `registry.url` |
| `--suite and --task are mutually exclusive` | use one or the other |
| `missing required field: name` | YAML spec missing `name:` field |
| `missing required field: candidates` | spec needs at least one candidate |
| Suite not found | check `ben suite list`; verify `.ben/suites/` or XDG path |
