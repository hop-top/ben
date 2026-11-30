# GitHub Issues Multi-Page ibr Benchmark Example

ibr side of the benchmark in
`docs/plans/2026-03-31-ibr-vs-playwright-github-issues-benchmark.md`. It runs `ibr` over the
same committed fixtures as `examples/playwright/github_issues_multi_pages/` and emits the same
normalized result shape (`internal/ghbench`).

## Requirements

- Node >= 22 (type stripping); no npm dependencies.
- An `ibr` build with `--stats-json` and the extract page-map cache. Point at it with
  `IBR_BIN` or `--ibr-bin`.
- A configured LLM provider (`AI_PROVIDER`, `AI_MODEL`, key). Every cache miss is a real
  provider call.

## Run classes

| Class | Passes |
|-------|--------|
| `cold` | empty cache; 1 measured pass |
| `warm` | empty cache; 1 unmeasured priming pass, then 1 measured pass |
| `repeat-n` | empty cache; `--repeat` measured passes, metrics summed |

A pass runs `ibr --mode dom -q --stats-json <f> -o <f> "<prompt>"` once per fixture page
(`file://` URL). The cache is isolated per harness run: `CACHE_DIR=<work-dir>/cache`, wiped at
start. The user's own ibr cache is never touched.

```sh
IBR_BIN=/path/to/ibr node --experimental-strip-types src/ibr-benchmark.ts --run-class warm
```

Outputs `results/local/<timestamp>/ibr-<class>.{json,md,html}` (gitignored; timing and LLM
output are non-deterministic).

## Metrics

Taken from `--stats-json` only:

| Metric | Source |
|--------|--------|
| `token_input` / `token_output` / `token_total` | `tokenUsage.prompt` / `completion` / `total` |
| `map_created` / `map_reused` | `map_created` / `map_reused` |
| `cache_hit_rate` | `cache.hits / (cache.hits + cache.misses)`; `0` with no lookups |
| `items_count`, `schema_match_rate` | normalized items (last measured pass) |
| `latency_ms` | wall clock of measured passes |

With ibr stats that include `plan` (ibr `d239a5a` and later) the harness also reports `plan_calls`,
`plan_tokens` (the task-parse call's share of `token_total`), `plan_cache_hits` (invocations whose plan
came from ibr's plan cache) and `llm_calls` (`plan.calls + cache.misses`). They are omitted when ibr
reports no `plan`.

`repeat-n` adds `runs`, `token_total_per_run`, `token_total_per_item`.

Pass `--value-attrs` (adapter: `--value-attrs` in the candidate cmd, or `value_attrs` input) to keep
`datetime`, `value` and `data-*` attributes in ibr's DOM view. Without it, `<relative-time datetime>`
is dropped and timestamps are lost. The setting, ibr commit (`--ibr-commit`, `BEN_IBR_COMMIT`),
provider and model are recorded in each result's `config`. `map_skipped` reasons from ibr are
reported per run and summed in `map_skip_reasons`.

Safety flags: `--timeout-ms` (per ibr invocation, default 240000), `--launch-timeout-ms` (passed to
ibr as `BROWSER_LAUNCH_TIMEOUT_MS`, default 60000, recorded in `config`) and `--max-llm-calls N`
(adapter: `--max-llm-calls` / `max_llm_calls`). The cap counts every LLM call from ibr stats,
`plan.calls + cache.misses`, and aborts before an invocation that could push the total over N
(worst case 2 calls per invocation: one plan call, one extract call).

## Results

ibr, Anthropic `claude-opus-5-5`, `--value-attrs`, DOM mode, 3 fixture pages, isolated cache per run.
Committed baselines (`examples/ibr/github_issues_multi_pages/results/ibr-fixture-{cold,warm,repeat-5}.*`)
are from ibr `02f52e2`. Latency and tokens are real measurements and vary run to run. The Playwright
column is `examples/playwright/github_issues_multi_pages/results/fixture-baseline.json`. The `80ea421`
columns are the earlier run, kept as history.

| Metric | Playwright | cold 80ea421 | cold 02f52e2 | warm 80ea421 | warm 02f52e2 | repeat-5 80ea421 | repeat-5 02f52e2 |
|--------|-----------:|-------------:|-------------:|-------------:|-------------:|-----------------:|-----------------:|
| items_count | 9 | 9 | 9 | 9 | 9 | 9 | 9 |
| schema_match_rate | 1 | 1 | 1 | 1 | 1 | 1 | 1 |
| token_input | 0 | 9879 | 10023 | 7608 | 0 | 31229 | 10021 |
| token_output | 0 | 1863 | 1905 | 1465 | 0 | 5877 | 1905 |
| token_total | 0 | 11742 | 11928 | 9073 | 0 | 37106 | 11926 |
| plan_tokens (of token_total) | 0 | n/a | 3628 | n/a | 0 | n/a | 3628 |
| plan_calls | 0 | n/a | 3 | n/a | 0 | n/a | 3 |
| llm_calls (plan + extract) | 0 | n/a | 6 | n/a | 0 | n/a | 6 |
| map_created | 0 | 1 | 3 | 2 | 0 | 3 | 3 |
| map_reused | 0 | 0 | 0 | 1 | 3 | 8 | 12 |
| cache_hit_rate | 0 | 0 | 0 | 0.3333 | 1 | 0.5333 | 0.8 |
| latency_ms | 0 (not recorded) | 30206 | 29785 | 24591 | 10379 | 110868 | 73248 |

All ibr items equal `fixtures/expected-items.json`. `n/a`: ibr 80ea421 had no `plan` stats. Warm
means one unmeasured priming pass, then one measured pass. repeat-5 on `02f52e2`: tokens per run
11926, 0, 0, 0, 0 (`token_total_per_run` 2385, `token_total_per_item` 265). Plan and extract calls for
the whole `02f52e2` re-run (counted from stats: `plan.calls + cache.misses`): cold 6, warm 6 (all in the
priming pass), repeat-5 6; 18 calls, 35,786 tokens.

### Findings

1. Without `--value-attrs` (ibr `93cadd2` and earlier), `<relative-time datetime>` and the state text
   were dropped by the DOM simplifier: timestamps came back date-only or empty
   (`schema_match_rate` 0.6667) and no page map was built (`map_created` 0, tokens 11163 cold).
2. With `--value-attrs` on `93cadd2`, items were exact but `map_created` stayed 0: the array-valued
   `labels` field could not be mapped, and the skip was silent (tokens 11539 cold).
3. With `80ea421`, list fields mapped and skips were reported, but map building was model-dependent:
   cold built 1 of 3 maps (pages 2 and 3 skipped `ref_missing`). Resolved on `02f52e2`: cold built all
   3 maps with no skip reasons (`map_created` 3, `map_skip_reasons` empty). One cold run is not proof
   it is deterministic.
4. With `80ea421` every invocation still made one task-parsing LLM call (about 1210 tokens), so a fully
   warm pass cost 3630 tokens. Resolved on `02f52e2`: the plan is cached, so a fully mapped pass makes
   0 plan calls and 0 extract calls and token_total is 0 (warm and repeat runs 2 to 5).
5. Maps are keyed by URL, so each fixture page builds and reuses its own map.
6. With `80ea421`, ibr hung once at browser launch (more than 5 minutes). On `02f52e2` no hang in the 3
   runs (about 21 ibr invocations); `BROWSER_LAUNCH_TIMEOUT_MS` is set to 60000 by the harness and
   recorded in the result config. One clean re-run is not proof the hang is gone.
7. The cold pass is the whole cost: 6 LLM calls and about 11.9k tokens. Amortized over 5 runs that is
   about 2.4k tokens per run, 265 per item, versus 0 for Playwright; a fully warm pass took
   about 10 s (Playwright latency is not recorded in fixture mode).

## Tests

```sh
npm test
```

`test/fake-ibr.mjs` emulates `--stats-json`, `-o` and a per-prompt map cache. No LLM calls.

## ben

```sh
go build -o /tmp/ben-adapter-ibr ./cmd/ben-adapter-ibr
go build -o /tmp/ben-adapter-playwright ./cmd/ben-adapter-playwright
PATH="/tmp:$PATH" BEN_IBR_BIN=/path/to/ibr ben run --suite examples/ibr/github_issues_multi_pages/suite.yaml
```

Adapter env hooks: `BEN_IBR_BIN` (ibr binary), `BEN_IBR_EXAMPLE_DIR`, `BEN_IBR_NODE_BIN`,
`BEN_IBR_KEEP_OUTPUT`. The suite lives here, not in `suites/`, because it needs an LLM
provider and ibr build.

Live mode is not supported by this harness.
