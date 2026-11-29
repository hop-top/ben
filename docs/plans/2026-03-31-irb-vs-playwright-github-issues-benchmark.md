# IRB vs Playwright Benchmark on GitHub Issues Multi-Page Lists

*2026-03-31*

## Objective

Define a repeatable benchmark that demonstrates the core `irb` value proposition against a
Playwright baseline:

- `irb` spends tokens on the first run to build a page map
- subsequent runs on the same layout reuse that map
- amortized token cost should fall while extraction quality stays stable

This plan does not add `ben` adapter code yet. It documents the benchmark design and introduces
the standalone Playwright example that future `ben` wrappers will call.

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
| `irb-cold` | First run with no prior page map available | token cost, latency, map creation |
| `irb-warm` | Same layout with a reusable page map already available | reduced tokens, reduced setup work |
| `irb-repeat-n` | Repeated warm runs over the same layout family | amortized token cost per run and per item |
| `playwright-fixture` | Deterministic fixture replay over committed HTML snapshots | schema stability, regression detection |
| `playwright-live` | Authenticated live run over GitHub issue pages | real-world baseline latency and extraction fidelity |

The Playwright example added in this step covers the last two rows. `irb` runs are documented here
so the future `ben-adapter-irb` wrapper can align to the same output and metric shape.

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
| `token_input` | input tokens spent by the extractor | `irb` stats or `0` for Playwright |
| `token_output` | output tokens spent by the extractor | `irb` stats or `0` for Playwright |
| `token_total` | total tokens spent | derived |
| `map_created` | whether a new page map was built | `irb` stats |
| `map_reused` | whether an existing page map was reused | `irb` stats |
| `cache_hit_rate` | cache reuse ratio if available | `irb` stats |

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

The long-term benchmark flow should use thin wrappers instead of embedding Playwright or `irb`
logic inside `ben` directly.

Planned wrappers:

- `ben-adapter-playwright`
  - invokes the standalone Playwright example harness
  - returns normalized items and benchmark metrics in the adapter JSON shape
- `ben-adapter-irb`
  - invokes `irb`
  - reads `irb`'s machine-readable token and cache stats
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

## Deliverables In This Step

This step should add:

- this planning document
- `examples/playwright/github_issues_multi_pages/`
- deterministic fixture HTML snapshots
- expected normalized JSON items
- baseline JSON, Markdown, and HTML reports generated from fixture mode

This step should not add:

- `ben` adapter code
- `irb` integration code
- repo-wide JS tooling outside the example directory

