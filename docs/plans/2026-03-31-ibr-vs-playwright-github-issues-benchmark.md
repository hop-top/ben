# IBR vs Playwright Benchmark on GitHub Issues Multi-Page Lists

*2026-03-31*

## Objective

Define a repeatable benchmark that demonstrates the core `ibr` value proposition against a
Playwright baseline:

- `ibr` spends tokens on the first run to build a page map
- subsequent runs on the same layout reuse that map
- amortized token cost should fall while extraction quality stays stable

## Status

- Playwright baseline: `examples/playwright/github_issues_multi_pages/` + `cmd/ben-adapter-playwright`.
- ibr side: `examples/ibr/github_issues_multi_pages/` (harness, fake-ibr tests, `suite.yaml`)
  + `cmd/ben-adapter-ibr`.
- Shared result shape: `internal/ghbench` (Go); TypeScript mirror in the Playwright example's
  `src/schema.ts`.
- The tool is `ibr` (Intent Browser Runtime).
- Fixture runs of the ibr side call a real LLM provider on every cache miss; results are
  non-deterministic; one reference run per class is committed under `examples/ibr/github_issues_multi_pages/results/`.

## First Target

The first benchmark target is an authenticated GitHub issues or pull requests list across multiple
pages.

GitHub is the right first target because it offers:

- a stable DOM shape compared to X-like feeds
- enough complexity to exercise list extraction across multiple pages
- a realistic logged-in workflow without requiring anti-bot workarounds up front
- deterministic fixture capture that can be committed and replayed locally

The example scaffold in this repo uses issues first. Pull requests remain a supported follow-on
mode because the extraction contract is deliberately aligned with both list shapes.

## Benchmark Matrix

The benchmark should compare the following run classes:

| Run class | Description | Primary evidence |
|-----------|-------------|------------------|
| `ibr-cold` | First run with no prior page map available | token cost, latency, map creation |
| `ibr-warm` | Same layout with a reusable page map already available | reduced tokens, reduced setup work |
| `ibr-repeat-n` | Repeated warm runs over the same layout family | amortized token cost per run and per item |
| `playwright-fixture` | Deterministic fixture replay over committed HTML snapshots | schema stability, regression detection |
| `playwright-live` | Authenticated live run over GitHub issue pages | real-world baseline latency and extraction fidelity |

The Playwright example covers the last two rows. The ibr example covers the first three:
`cold` = empty cache, one pass; `warm` = one unmeasured priming pass, then one measured pass;
`repeat-n` = n measured passes from an empty cache, metrics summed. A pass is one `ibr`
invocation per fixture page (maps are keyed by URL).

## Normalized Item Schema

Every extractor must emit the same normalized item object:

```json
{
  "source_id": "101",
  "title": "Reduce queue jitter on retries",
  "url": "https://github.com/octo-org/platform/issues/101",
  "author": "alice",
  "state": "Open",
  "timestamp": "2026-03-25T14:12:00Z",
  "labels": ["benchmark", "queue"]
}
```

Required fields:

- `source_id`
- `title`
- `url`
- `author`
- `state`
- `timestamp`
- `labels`

This schema is intentionally small. It is enough to prove that two extractors are pulling the same
practical information without overfitting to GitHub-specific metadata.

## Metrics

The benchmark should standardize the following metrics across future wrappers:

| Metric | Meaning | Source |
|--------|---------|--------|
| `items_count` | number of normalized items emitted | adapter result |
| `latency_ms` | end-to-end run latency | adapter result |
| `schema_match_rate` | share of extracted items that fully satisfy the schema | adapter result |
| `token_input` | input tokens spent by the extractor | `ibr --stats-json` `tokenUsage.prompt`, `0` for Playwright |
| `token_output` | output tokens spent by the extractor | `tokenUsage.completion`, `0` for Playwright |
| `token_total` | total tokens spent | `tokenUsage.total` |
| `map_created` | extract page maps built this run (count) | `map_created` |
| `map_reused` | extract page maps replayed from cache (count) | `map_reused` |
| `cache_hit_rate` | cache reuse ratio | `cache.hits / (cache.hits + cache.misses)`, `0` with no lookups |

For `repeat-n` the ibr harness also reports `runs`, `token_total_per_run` and
`token_total_per_item`. `map_family_reused` is not reported (layout families are off).

Notes:

- Fixture mode in the standalone Playwright example is deterministic by design. It does not try to
  preserve machine-specific timing noise in committed artifacts.
- Live mode is where real latency evidence should be collected for the Playwright baseline.
- Playwright token metrics should be `0` unless a future wrapper adds model-assisted behavior.

## Evidence Model

Use two evidence tracks together:

### Deterministic Fixture Runs

Fixture runs are for:

- regression testing
- schema contract validation
- stable example artifacts committed in the repo

Fixture runs should operate on committed HTML snapshots and expected normalized output. They should
be cheap, stable, and reviewable in diffs.

### Live Authenticated Runs

Live runs are for:

- real GitHub latency and extraction behavior
- showcase output for docs or demos
- future `ben` historical comparisons

Live runs should use local auth state and write results under a gitignored local output path.

## Reporting Model

Every run should produce:

- raw JSON for machine-readable items and metrics
- Markdown for a human-readable benchmark summary
- HTML for a lightweight visual report

The Playwright example added in this step should generate all three outputs from the same result
object. Future `ben` wrappers can reuse that JSON payload directly.

## Future `ben` Integration

The long-term benchmark flow should use thin wrappers instead of embedding Playwright or `ibr`
logic inside `ben` directly.

Planned wrappers:

- `ben-adapter-playwright`
  - invokes the standalone Playwright example harness
  - returns normalized items and benchmark metrics in the adapter JSON shape
- `ben-adapter-ibr`
  - invokes the ibr harness, which runs `ibr --mode dom --stats-json`
  - reads `ibr`'s machine-readable token and map stats
  - maps them into the same metric contract as Playwright

The future suite should use:

```yaml
scorer:
  strategy: raw
```

Why `raw`:

- this benchmark is primarily about evidence, not winner picking
- lower-is-better metrics like tokens and latency should not be mixed into the current weighted
  scorer without direction-aware normalization
- `ben compare` and `ben query` are a better fit for cold vs warm deltas

## Results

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

## Risks And Limitations

### GitHub layout drift

GitHub may change selectors over time. The example should therefore:

- keep extractor selectors layered and defensive
- maintain committed fixtures as the stable regression surface
- provide a capture script to refresh fixture HTML when the live site changes

### Auth state freshness

Live runs depend on a valid local `auth/storageState.json`. The example must fail clearly when
that file is absent or stale.

### Timing noise in local environments

Fixture artifacts should stay deterministic. Real latency claims belong to live runs and eventual
historical `ben` comparisons, not committed fixture outputs.

### Current repo e2e `go build` VCS-stamping issue

This repo currently has a known verification issue where some Go e2e tests fail in this workspace
because `go build` attempts VCS stamping and receives:

```text
error obtaining VCS status: exit status 128
Use -buildvcs=false to disable VCS stamping.
```

That issue is separate from this Playwright scaffold. If later benchmark work extends repo-wide Go
verification, the e2e harness or build flags should be adjusted independently.

## Deliverables

- this planning document
- `examples/playwright/github_issues_multi_pages/`: fixtures, baseline artifacts, harness
- `examples/ibr/github_issues_multi_pages/`: ibr harness, tests, `suite.yaml`
- `cmd/ben-adapter-playwright`, `cmd/ben-adapter-ibr`, `internal/ghbench`
