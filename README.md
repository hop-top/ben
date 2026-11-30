# ben

> [!WARNING]
> **🚧 Do Not Use — History Will Be Rewritten 🚧**
>
> This repo is undergoing major restructuring as we selectively
> open-source internal tools built at
> [Idea Crafters LLC](https://ideacrafters.com). Git history **will be
> force-pushed and rewritten** multiple times. Do not fork, clone, or
> depend on this repo in any capacity until we tag a stable release.

General-purpose benchmarking tool — answers "which approach is better, and by how much?"
for any measurable task: tools, implementations, deps, LLM calls, agents.

---

## Install

```
go install hop.top/ben/cmd/ben@latest
```

ben depends on `hop.top/kit kit/v0.4.0-alpha.3`, pinned in `go.mod`
with no local override. Local development against unreleased kit
revisions uses a `replace` directive in `go.mod` (commented-out
example near the bottom of the file):

```go
// replace hop.top/kit => ../kit
```

Uncomment, point at your kit checkout, and `go mod tidy`.

---

## Quick start

```sh
# Inline run: compare two CLI tools on a task
ben run --task "Find HTTP handlers" --candidates xray,grep --metric latency_ms,quality_score \
    --scorer weighted:latency_ms=0.3,quality_score=0.7 --input repo=.

# Suite file: run a named, repeatable benchmark
ben run --suite .ben/suites/codebase-indexing.yaml

# Compare two historical runs
ben compare 01HX...abc 01HX...def

# List last 10 runs for a suite
ben list --suite codebase-indexing --last 10

# Show one run by id
ben show 01HX...abc
```

---

## Commands

| Command                         | Description                                           |
|---------------------------------|-------------------------------------------------------|
| `ben run`                       | Run benchmark suite or inline task against candidates |
| `ben list`                      | List recent runs from local storage                   |
| `ben show <run-id>`             | Show details of one run                               |
| `ben compare <run-a> <run-b>`   | Diff two run results side-by-side (`--baseline <a> <b>` same) |
| `ben suite list`                | List known suites (global + project-local)            |
| `ben suite show <name>`         | Show suite spec details                               |
| `ben registry push <run-id>`    | Push a run to the shared registry                     |
| `ben registry pull`             | Pull community baselines for a suite                  |
| `ben config path` / `paths`     | Inspect ben config file precedence                    |
| `ben spec`                      | Emit machine-readable capability manifest             |

---

## Adapters

| Adapter    | How ben runs the candidate                                               |
|------------|--------------------------------------------------------------------------|
| `cli`      | Spawns a shell command (or a program directly via `args`); captures stdout/stderr, exit code, latency, CPU time, peak RSS |
| `llm`      | Streams a chat completion from any OpenAI- or Anthropic-compatible endpoint (local or cloud); captures TTFT, tokens/s, tokens, cost, answer ([docs](docs/llm-endpoints.md)) |
| `eva`      | Wraps `eva run` as a ben candidate for standard eval suites              |
| `skill-prompt` | Holds the model constant, varies the prompt prefix (skill vs control); see [Skill evals](docs/skill-eval.md) |
| binary     | Any `ben-adapter-*` binary on PATH; communicates via stdio JSON protocol |

### eva candidate fields

| Field         | `eva run` flag   | Notes                                           |
|---------------|------------------|-------------------------------------------------|
| `cmd`         | `--dataset`      | Dataset path; `{{input.*}}` expanded            |
| `target`      | `--target`       | Agent URL                                       |
| `provider`    | `--provider`     | Chat provider: `openai` or `anthropic`          |
| `base_url`    | `--base-url`     | Chat endpoint base URL                          |
| `model`       | `--model`        | Chat model id                                   |
| `api_key_env` | `--api-key-env`  | Name of the env var holding the API key         |
| `plugin`      | `--plugin`       | Plugin file; passed as an absolute path         |

Each flag is passed only when its field is set.

```yaml
candidates:
  - name: local-gateway
    adapter: eva
    cmd: "{{input.dataset}}"
    provider: openai
    base_url: http://localhost:12000/v1
    model: my-model
    api_key_env: GATEWAY_KEY
    plugin: plugins/plugins.py
```

---

## Skill evals

`kind: skill-eval` suites measure what a skill changes: cc-skills `evals.json`
cases run per `(model, skill-state)`, assertions scored by eva's
`prose_assertion` evaluator, results written to `EVALUATIONS.md` and a
diffable `evals.lock.json` (`ben run --suite s.yaml --evals-dir out/`).
Quickstart and reference: [docs/skill-eval.md](docs/skill-eval.md); example:
[suites/conventional-commit.yaml](suites/conventional-commit.yaml).

---

## Metrics

| Metric           | Source   | Description                                   |
|------------------|----------|-----------------------------------------------|
| `latency_ms`     | built-in | Wall-clock execution time in milliseconds, sub-ms precision (e.g. `0.42`) |
| `exit_code`      | built-in | Process exit code (cli adapter)               |
| `output_size`    | built-in | Byte length of stdout output                  |
| `cpu_user_ms`    | built-in | User-mode CPU time of the child (cli adapter) |
| `cpu_sys_ms`     | built-in | Kernel-mode CPU time of the child (cli adapter)|
| `cpu_ms`         | built-in | `cpu_user_ms` + `cpu_sys_ms`                  |
| `max_rss_kb`     | built-in | Peak resident set size in KiB (cli adapter; unix only) |
| `tokens`         | llm      | Total tokens consumed (prompt + completion)   |
| `cost_usd`       | llm      | Estimated cost in USD                         |
| `ttft_ms`        | llm      | Time to first token of any kind (reasoning or answer) |
| `ttfa_ms`        | llm      | Time to first answer token                    |
| `completion_tokens` | llm   | Completion tokens (server usage; else counted deltas) |
| `tokens_per_s`   | llm      | `completion_tokens / (latency - ttft)`        |
| `quality_score`  | plugin   | 0–1 relevance score; requires llm_judge plugin|
| `accuracy`       | eva      | Passed cases / scored cases (0–1); a case passes when all its evaluators pass |
| `accuracy.<category>` | eva | Pass fraction of one eva category (0–1); see below |

### Accuracy source (eva)

`accuracy` is a case pass rate, read from the first of these in eva's JSON:
an explicit top-level `accuracy` number; the `cases` list (scored cases
passed / scored cases; unscored cases are excluded); the `categories`
counts (sum of `passed` / sum of `total`); the `results` list (passed
evaluator results / all evaluator results, only for output without case-level
data). With the second and third the overall figure is the weighted sum of
the `accuracy.<category>` metrics.

### Per-category accuracy (eva)

When `eva run --format json` reports a top-level
`"categories": {"<category>": {"passed": N, "total": M}}`, the `eva` adapter
adds one `accuracy.<category>` metric per category (`passed/total`) next to
`accuracy`. List it in a suite's `metrics:`, rank by it with
`scorer: {strategy: single:accuracy.coding}`, or read it from
`ben show --format json` and `ben compare`. Category names are lowercased and
every character outside `[a-z0-9_-]` becomes `_` (`Long Context` ->
`accuracy.long_context`). A missing, empty or malformed `categories` field is
ignored; a category with `total` 0 yields no metric.

### Skipped categories (eva)

When a complete `eva run` reports a non-empty top-level
`"skipped_categories": ["<category>", ...]`, ben warns on stderr
(`ben: candidate "x": eva skipped categories not requested: a, b ...`,
suppressed by `--quiet`), shows the same note in the table's Error column and
stores the names in the candidate's `skipped_categories` field (omitted when
none). The candidate is still scored: accuracy is valid for the categories
that ran, and metrics are unchanged.

Rule: eva lists categories only when its preflight gate dropped them
(`on_category_zero: skip`, no passing preflight case) and gives names only,
no reason. eva's `--category`, `--since` and `--missing` filters never fill
the field, and ben forwards none of them, so ben never asks eva to skip a
category: every listed name is an unrequested skip. A run eva stopped early is
reported by the stopped-early handling instead.

### Resource usage (CPU, memory)

`cpu_*_ms` and `max_rss_kb` come from the child's rusage after it is waited
for. All are lower-is-better, so `single:cpu_ms` / `single:max_rss_kb` rank
the smallest value first (`weighted:` treats them like any other metric,
exactly as for `latency_ms`). A value that cannot be measured is omitted (never reported as
0): `max_rss_kb` is absent on Windows, and `llm`/`eva` candidates report none.
In `single:` ranking, a candidate missing the metric ranks last. Linux
reports `ru_maxrss` in KiB, macOS in bytes; ben normalises to KiB.

| GOOS                                                                  | `ru_maxrss` unit | Conversion |
|-----------------------------------------------------------------------|------------------|------------|
| darwin, ios                                                           | bytes            | `/ 1024`   |
| linux, android, freebsd, openbsd, netbsd, dragonfly, solaris, illumos, aix | KiB         | as is      |
| anything else (incl. windows)                                         | unknown          | omitted    |

Per-OS behaviour of the measurement itself:

- Linux: a child's `ru_maxrss` starts at the spawning process's peak (exec
  carries it over), so spawning straight from ben would floor every value at
  ben's own peak. ben therefore runs the command through a short-lived
  re-exec of itself (an internal, hidden entry point) that spawns the command
  and reports the child's rusage back; exit status, signals, stdio and
  cancellation behave as for a direct spawn. The shim's own startup memory is
  the floor: about 8 MiB, so tools below that are not distinguishable from
  it. The shim trims its own footprint before spawning; if `/proc` is
  restricted the floor is higher (up to ~12 MiB), never wrong. The figure is
  for normal release builds (measured on linux/arm64, 6 to 8 MiB). A ben
  built with the race detector (`-race`) adds about 20 MiB of shadow memory
  to the floor (about 25 MiB on linux/amd64 CI); coverage instrumentation
  adds nothing measurable.
- macOS: the parent's peak is not inherited, so the command is spawned
  directly; a tiny child reports about 1 MiB.
- FreeBSD, OpenBSD, NetBSD, Solaris and the rest: spawned directly; whether
  the parent's peak is inherited there is unverified.

What is counted:

- Shell mode (`cmd:` alone, run via `sh -c`): the shell plus any descendants
  it waited for. `sh` usually `exec`s a lone command, but not always, so shell
  start-up can add overhead and a compound command (`a && b`) sums both.
- Direct mode (`args:` set): only the target program and its waited
  descendants; no shell.
- Descendants that are not waited for (daemonised or background children) are
  not counted.
- `max_rss_kb` is the largest single process in the waited tree (kernel
  semantics of `ru_maxrss`), not a sum.

---

## Scorers

| Scorer                        | Description                                          |
|-------------------------------|------------------------------------------------------|
| `single:<metric>`             | Rank by one metric; best first (see direction below) |
| `single:<metric>:asc\|desc`   | Same, forcing the direction regardless of the metric |
| `weighted:<m>=<w>,...`        | Weighted sum of min-max normalised metrics; highest score wins |
| `raw`                         | No ranking; emit raw metrics only; winner=null       |

Metric direction: every metric is either lower-is-better (`latency_ms`,
`cpu_*_ms`, `max_rss_kb`, `cost_usd`, `tokens`, `exit_code`) or
higher-is-better (`quality_score`, `accuracy`, and anything that does not
declare otherwise). `single:` ranks best first accordingly; `weighted:`
inverts lower-is-better metrics after normalisation so the faster candidate
always scores higher. Metrics ben does not own declare direction themselves:
config plugins via `direction: lower|higher` under `plugins.metrics`; binary
adapters via an optional `"directions": {"my_metric": "lower"}` object in
their JSON response.

Examples:

```
--scorer single:latency_ms
--scorer weighted:latency_ms=0.3,cost_usd=0.2,quality_score=0.5
--scorer raw
```

---

## Spec file

```yaml
name: codebase-indexing
description: Compare xray vs grep for initial codebase orientation
version: 1

task:
  prompt: "Find all HTTP handler functions in this repo"
  input:
    repo: ./testdata/sample-repo

candidates:
  - name: xray
    adapter: cli
    cmd: "xray explore --search {{input.prompt}} --path {{input.repo}}"
  - name: grep
    adapter: cli
    cmd: "grep -r 'func.*Handler' {{input.repo}}"

metrics:
  - latency_ms
  - quality_score

scorer:
  strategy: weighted
  weights:
    latency_ms: 0.3
    quality_score: 0.7
```

Candidates run through `sh -c` by default. To skip the shell (no quoting, no
shell overhead in `cpu_ms` / `max_rss_kb`), set `args`; `cmd` is then the
program and each arg is passed verbatim (no word splitting, globbing or
expansion; `{{input.*}}` is still substituted):

```yaml
candidates:
  - name: grep-direct
    adapter: cli
    cmd: grep
    args: ["-r", "func.*Handler", "{{input.repo}}"]
```

### Repetition, warmup, prepare, stdin

One run is noisy. Repeat it:

```yaml
repeat: 20        # measured runs per candidate (default 1: single shot)
warmup: 3         # extra runs executed first and discarded (default 0)
aggregate: median # value kept in metrics: mean (default) | median | p95

candidates:
  - name: parse
    adapter: cli
    cmd: mytool parse
    prepare: "rm -rf .cache"       # sh -c before EVERY run (warmups too), untimed
    input_file: fixtures/in.json   # piped to stdin; {{input.*}} expanded
    env:                           # set on the child (and prepare); no wrapper process
      MYTOOL_CACHE: "off"
      TOKEN: "{{input.token}}"     # values expanded like cmd; keys are literal
    clear_env: false               # true: child env is ONLY `env` (nothing inherited)
```

`env` overlays ben's own environment (candidate wins on conflict). With
`clear_env: true` the child gets exactly the `env` entries: PATH, HOME etc. are
not added, so list what the tool needs. The command is still looked up on ben's
PATH (not the candidate's), so a missing command errors clearly; use an absolute
`cmd` if needed. Keys must be non-empty with no `=` or NUL. `env` applies to
`cli` and binary-plugin candidates; `eva`/`llm` reject it. Env values are never
written to run results (they can hold secrets), but anything the child prints is
captured as usual.

Flags `--repeat`, `--warmup`, `--aggregate` override the suite values. Candidates
run sequentially (never concurrently), each finishing all its runs before the
next starts. A non-zero `prepare` exit, an unreadable `input_file` or a
cancelled context aborts that candidate (reported in its `error`).

Each candidate records `trials` (one metric map per measured run) and
`metric_stats` per metric (`n`, `mean`, `median`, `p95`, `min`, `max`,
`stddev` (sample)). `metrics` holds the chosen aggregate (mean unless
`aggregate` says otherwise); scorers, `ben compare` and `ben list` use it.
Table output shows `metric=value±stddev` plus `n=<repeat>`.

Run a subset of a suite with `--candidate <name>` (repeatable or comma-separated;
requires `--suite`; not combinable with `--task`/`--candidates`). Selected
candidates run in suite order, scoring and ranking cover only that subset, and
`metadata.candidates_filter` records the selection so a partial run is not
mistaken for a full one. Unknown names are a usage error listing the valid ones.

`ben compare` compares and gates only the candidates both runs share, so a
full run can be compared with a `--candidate`-filtered one. Dropped candidates
warn on stderr (`--quiet` suppresses) and appear in json/yaml output as
`dropped_candidates` and `filters_differ`; `--strict-candidates` makes a
candidate missing from run-b fail the gate instead.

### Regression gate

Exit non-zero when a run regresses; both gates exit 4 (`BEN_REGRESSION`; process
status, `$?`, is 4) and
name the first offending candidate and metric.

```bash
# Absolute: --fail-on states the FAILING condition; repeatable.
ben run --suite s.yaml --fail-on 'accuracy<0.9' --fail-on 'latency_ms>500'

# Baseline-relative: metric:slack, worse than --baseline by more than slack.
ben run --suite s.yaml --baseline 01HX...abc --fail-on 'accuracy:-0.05' --fail-on 'latency_ms:+50'

# Compare two stored runs (run-a is the baseline)
ben compare --baseline 01HX...abc 01HX...def --fail-on-regression --threshold accuracy=0.05
```

Grammar: `metric<op>value` with op one of `< <= > >= == !=` (fails when true),
or `metric:slack`. Slack is movement in the worse direction that is still
tolerated, same as `compare --threshold`; an optional sign must agree with
the worse direction (`-` for higher-is-better, `+` for lower-is-better).
Directions default as in `compare`; override with `--direction metric=min|max`.
Several expressions on one metric are all checked (relative: tightest slack
wins). Evaluated per candidate; a candidate missing the metric fails. Relative
checks cover candidates shared with the baseline. The run is persisted and
reported before the gate decides, so a failing CI run keeps its record. With
`--dry-run` expressions are validated, not evaluated. A bad expression, a metric
the run does not collect, or `metric:slack` without `--baseline` is a usage
error (exit 2) raised before any candidate runs.

`ben compare --baseline X Y` is `ben compare X Y`; combining `--baseline` with
two positionals is a usage error.

Results list candidates by rank (best first) by default. `--order suite` keeps
suite-file order instead (filtered suite order with `--candidate`, flag order
with inline `--candidates`); it changes only the order of the report and the
JSON `candidates` array, not ranks or the winner.

Results omit the machine hostname by default (privacy). `ben run --record-host`
stores it as `metadata.host`.

---

## Plugin protocol

Binary plugins are auto-discovered as `ben-adapter-<name>` or `ben-reporter-<name>` on PATH.
Ben communicates via newline-delimited JSON over stdio: it writes a request JSON object to the
plugin's stdin and reads the response from stdout. Adapter plugins receive
`{"action":"run","candidate":{...},"input":{...}}` and must respond with
`{"metrics":{...},"output":"..."}`. Adapters may also report resource usage with
the optional top-level fields `cpu_user_ms` (number), `cpu_sys_ms` (number) and
`max_rss_kb` (integer, KiB); omit a field when unmeasured. They feed the
`cpu_user_ms`, `cpu_sys_ms`, `cpu_ms` and `max_rss_kb` built-in metrics. Reporter plugins receive `{"run":{...}}` and write
formatted output to stdout. Naming convention: use the adapter/reporter name as the suffix,
e.g. `ben-adapter-docker`, `ben-reporter-markdown`.

---

## Agent usage

ben is designed for programmatic use mid-task:

```sh
# Machine-readable output; all logs to stderr
ben run --suite my-suite --format json --quiet

# Parse winner directly
ben run ... --format json | jq .winner
```

- `--format json` — emits valid JSON to stdout; diagnostics to stderr only
- `--quiet` — suppresses stderr; clean for pipelines
- Exit `0` — successful run (candidate failures are in the result, not exit code)
- Exit `1` — unclassified ben error (bad config, missing adapter, etc.)
- Exit `2` usage, `3` not found (`BEN_NO_RUN`, `BEN_NO_SUITE`), `4` regression gate (`BEN_REGRESSION`) — same as envelope `exit_code`
- `winner` field — primary decision signal for agents; `null` when scorer is `raw`

---

## Storage

Global (cross-project):

```
~/.local/share/ben/
  runs/          # persisted run results
  registry/      # local registry index + cache
  suites/        # global suite specs
```

Project-local (detected automatically when `.ben/` exists in cwd):

```
.ben/
  suites/        # project-scoped suite specs
  runs/          # project-scoped run results
```

Ben prefers project-local storage when `.ben/` is present; falls back to global.

---

## Configuration

Ben loads config from three layers, highest precedence first:

| Layer   | Path                              |
|---------|-----------------------------------|
| project | `./.ben/config.yaml`              |
| user    | `$XDG_CONFIG_HOME/ben/config.yaml`|
| system  | `/etc/ben/config.yaml`            |

Run `ben config paths --format json` to see the active chain. The
`-c <path>` flag overrides the discovery chain entirely (kit semantics
— `-c` wins over any previously discovered file).

The project-layer path is caller-context-aware via the `KIT_INVOKED_AS`
env var (exported by callers like tlc or hop before exec'ing ben):

| `KIT_INVOKED_AS`  | Project config path     |
|-------------------|-------------------------|
| (unset/standalone)| `./.ben/config.yaml`    |
| `hop`             | `./.hop/ben.yaml`       |
| `tlc`             | `./.tlc/ben.yaml`       |

Only one project-layer entry wins per invocation (kit constraint).

---

## Release process

Release pipeline mirrors the `hop-top/.github` reusable workflows:

- `release-please.yml` watches `main`, opens a standing release PR
  that bumps the version + assembles the changelog.
- Merging that PR cuts a `ben/v<version>` tag.
- The tag push fires `publish.yml` (Go module mirror to
  `hop-top/ben`) and `goreleaser-on-tag.yml` (cross-platform binaries
  + Homebrew tap + Scoop bucket entries) in parallel.

Prerelease channel is seeded at `0.2.0-alpha.0`. See
[`.github/RELEASE-BOOTSTRAP.md`](.github/RELEASE-BOOTSTRAP.md) for
the manual web-side steps (mirror-repo creation, GitHub App
installation, org secrets) required before the first cut.

---

## Troubleshooting

**`compile: version "go1.26.1" does not match go tool version "go1.26.2"`**

Cause: stale `GOROOT` exported from an earlier `mise` shell. Quick
workaround: `env -u GOROOT go test ./...`. Long-term fix: `mise use
go@<latest>` and respawn the shell.

---

## Contributing

See [docs/contributing.md](docs/contributing.md) for interfaces, how to add adapters/metrics/
scorers/reporters, and the PR checklist.
