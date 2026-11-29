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

`repeat-n` adds `runs`, `token_total_per_run`, `token_total_per_item`.

`schema_match_rate` reflects what ibr's DOM simplifier exposes: attributes and nodes it drops
(for example `data-testid`, `<relative-time datetime>`) cannot be extracted, so rows may be
incomplete and score below 1.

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
