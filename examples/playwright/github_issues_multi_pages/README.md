# GitHub Issues Multi-Page Playwright Benchmark Example

This example is the Playwright baseline for the future `irb` vs Playwright benchmark described in
`docs/plans/2026-03-31-irb-vs-playwright-github-issues-benchmark.md`.

It is intentionally standalone:

- no changes to `ben` are required to run it
- no repo-wide JavaScript workspace is introduced
- future `ben-adapter-playwright` code can call this harness as a thin wrapper

## Purpose

The example demonstrates two modes:

- `fixtures`: deterministic replay over committed GitHub-like HTML pages
- `live`: authenticated scraping of real GitHub issue or pull request lists

The fixture mode exists to keep extraction logic stable and reviewable. The live mode exists to
collect real latency and extraction evidence against GitHub.

This example does **not** implement the `irb` side yet. It defines the Playwright baseline and the
result shape that future `ben-adapter-playwright` and `ben-adapter-irb` wrappers should share.

## Install

```sh
cd examples/playwright/github_issues_multi_pages
npm install
```

The package uses `playwright` directly and installs Chromium during `npm install` so the example
can run without any extra browser setup.

## Run

### Fixture mode

```sh
npm run bench:fixtures
```

This reads the committed fixture HTML files, extracts normalized issue items, and writes:

- `results/fixture-baseline.json`
- `results/fixture-baseline.md`
- `results/fixture-baseline.html`

Fixture mode keeps committed artifacts deterministic on purpose:

- `generated_at` is fixed
- `latency_ms` is set to `0`

That keeps diffs focused on DOM and schema changes rather than machine timing noise.

### Live mode

```sh
npm run auth:brave
npm run bench:live -- --repo cli/cli --kind issues --pages 3
```

Live mode requires a local GitHub auth state file at `auth/storageState.json`.

If your GitHub session already exists in Brave, `npm run auth:brave` imports those cookies and
builds the Playwright storage state automatically.

Outputs are written under:

```text
results/local/<timestamp>/
```

Those files are gitignored because they depend on real auth state and wall-clock timing.

## Refresh Fixtures

To refresh the committed HTML snapshots from a real GitHub repo:

```sh
npm run capture:fixtures -- --repo cli/cli --kind issues --pages 3
```

This script is intentionally separate from the benchmark run. Use it only when GitHub layout drift
means the committed fixtures need to be updated.

## Artifact Formats

The benchmark writes three artifact formats from one result object:

- JSON: canonical machine-readable items and metrics
- Markdown: concise summary for docs and reviews
- HTML: lightweight visual report for demos

All three formats are generated from this result shape:

```json
{
  "target": {},
  "mode": "fixtures",
  "pages_scraped": 3,
  "items": [],
  "metrics": {},
  "generated_at": "2026-03-31T00:00:00Z"
}
```

## `ben` Integration

This example is now consumed by the thin wrapper binary at
`cmd/ben-adapter-playwright`.

The wrapper:

- invokes `src/benchmark.ts`
- reads the JSON result
- returns adapter metrics in the `ben` plugin protocol

Example shape:

```sh
go build -o /tmp/ben-adapter-playwright ./cmd/ben-adapter-playwright
PATH="/tmp:$PATH" ben run \
  --task "scrape github issues" \
  --candidates "pw=playwright=--mode fixtures --repo octo-org/platform --kind issues --pages 3" \
  --metric items_count,latency_ms,schema_match_rate \
  --scorer raw \
  --format json
```

The matching `ben-adapter-irb` wrapper should emit the same normalized items and align its metrics
to:

- `items_count`
- `latency_ms`
- `schema_match_rate`
- `token_input`
- `token_output`
- `token_total`
- `map_created`
- `map_reused`
- `cache_hit_rate`

## Files

```text
auth/README.md              local auth instructions
fixtures/                   committed HTML snapshots + expected item JSON
results/                    committed deterministic baseline artifacts
src/benchmark.ts            main benchmark CLI
src/capture-fixtures.ts     live GitHub HTML snapshot helper
src/extract-items.ts        GitHub list extraction logic
src/render-summary.ts       markdown + HTML report renderer
src/schema.ts               shared result and item types
```
