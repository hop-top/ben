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

## Results (ibr 80ea421)

ibr `80ea421`, Anthropic `claude-opus-5-5`, `--value-attrs`, DOM mode, 3 fixture pages, isolated
cache per run. Committed baselines: `results/ibr-fixture-{cold,warm,repeat-5}.{json,md,html}`
(latency and tokens are real measurements and vary run to run). The Playwright column is
`examples/playwright/github_issues_multi_pages/results/fixture-baseline.json`.

| Metric | Playwright | ibr cold | ibr warm | ibr repeat-5 (sum of 5) |
|--------|-----------:|---------:|---------:|------------------------:|
| items_count | 9 | 9 | 9 | 9 |
| schema_match_rate | 1 | 1 | 1 | 1 |
| token_input | 0 | 9879 | 7608 | 31229 |
| token_output | 0 | 1863 | 1465 | 5877 |
| token_total | 0 | 11742 | 9073 | 37106 |
| map_created | 0 | 1 | 2 | 3 |
| map_reused | 0 | 0 | 1 | 8 |
| cache_hit_rate | 0 | 0 | 0.3333 | 0.5333 |
| latency_ms | 0 (not recorded) | 30206 | 24591 | 110868 |

All ibr items equal `fixtures/expected-items.json`. repeat-5 per run: 11744, 9033, 9069, 3630, 3630
tokens (`token_total_per_run` 7421, `token_total_per_item` 825). Runs 4 and 5 reused all three maps.

### Findings

1. Without `--value-attrs` (ibr `93cadd2` and earlier), `<relative-time datetime>` and the state text
   were dropped by the DOM simplifier: timestamps came back date-only or empty
   (`schema_match_rate` 0.6667) and no page map was built (`map_created` 0, tokens 11163 cold).
2. With `--value-attrs` on `93cadd2`, items were exact but still `map_created` 0: the array-valued
   `labels` field could not be mapped, and the skip was silent (tokens 11539 cold).
3. With `80ea421`, list-valued fields map and skips are reported (`map_skipped`). Map building is
   model-dependent: cold built 1 of 3 maps (pages 2 and 3 skipped `ref_missing`: the model returned no
   source refs); later passes built the rest. Reuse is therefore reached after 2 to 3 passes, not after one.
4. Replay is not free. Every ibr invocation makes one LLM call to parse the task text
   ("Parsing task description", about 1210 tokens per page). A fully warm pass (3 map hits, 0 extract
   tokens) still costs 3630 tokens. Steady state is about 31% of a cold pass, not 0.
5. Maps are keyed by URL, so each fixture page builds and reuses its own map.
6. ibr hung once at browser launch (page 2 of a cold run, more than 5 minutes). The harness now kills
   an invocation after a timeout (default 240 s, `--timeout-ms`).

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
