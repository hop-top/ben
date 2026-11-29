import fs from "node:fs/promises";
import path from "node:path";
import { performance } from "node:perf_hooks";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { extractGithubIssueItems, waitForIssueRows } from "./extract-items.ts";
import { writeRenderedArtifacts } from "./render-summary.ts";
import {
  dedupeItems,
  type BenchmarkMetrics,
  type BenchmarkMode,
  type BenchmarkResult,
  type GithubIssueItem,
  type GithubListKind,
  validateGithubIssueItem,
} from "./schema.ts";

const FIXTURE_TIMESTAMP = "2026-03-31T00:00:00Z";
const DEFAULT_REPO = "octo-org/platform";
const DEFAULT_KIND: GithubListKind = "issues";
const DEFAULT_PAGES = 3;

const currentFilePath = fileURLToPath(import.meta.url);
const currentDir = path.dirname(currentFilePath);
const exampleDir = path.resolve(currentDir, "..");

interface BenchmarkOptions {
  mode: BenchmarkMode;
  kind: GithubListKind;
  repo: string;
  pages: number;
  outputBase: string;
}

function parseArgs(argv: string[]): BenchmarkOptions {
  const args = new Map<string, string>();

  for (let index = 0; index < argv.length; index += 1) {
    const token = argv[index];
    if (!token.startsWith("--")) {
      continue;
    }
    const next = argv[index + 1];
    if (next && !next.startsWith("--")) {
      args.set(token, next);
      index += 1;
    } else {
      args.set(token, "true");
    }
  }

  const mode = (args.get("--mode") ?? "fixtures") as BenchmarkMode;
  const kind = (args.get("--kind") ?? DEFAULT_KIND) as GithubListKind;
  const repo = args.get("--repo") ?? DEFAULT_REPO;
  const pages = Number(args.get("--pages") ?? String(DEFAULT_PAGES));
  const outputArg = args.get("--output");

  if (mode !== "fixtures" && mode !== "live") {
    throw new Error(`Unsupported mode "${mode}". Expected fixtures or live.`);
  }
  if (kind !== "issues" && kind !== "pulls") {
    throw new Error(`Unsupported kind "${kind}". Expected issues or pulls.`);
  }
  if (!Number.isInteger(pages) || pages < 1) {
    throw new Error(`Invalid pages value "${pages}". Expected a positive integer.`);
  }

  const defaultOutputBase =
    mode === "fixtures"
      ? path.resolve(exampleDir, "results", "fixture-baseline")
      : path.resolve(exampleDir, "results", "local", new Date().toISOString(), "benchmark");

  return {
    mode,
    kind,
    repo,
    pages,
    outputBase: outputArg ? path.resolve(exampleDir, outputArg) : defaultOutputBase,
  };
}

function stripKnownExtension(value: string): string {
  return value.replace(/\.(json|md|html)$/i, "");
}

function buildGitHubListUrl(repo: string, kind: GithubListKind, pageNumber: number): string {
  const listPath = kind === "issues" ? "issues" : "pulls";
  const query = kind === "issues" ? "is%3Aissue+sort%3Aupdated-desc" : "is%3Apr+sort%3Aupdated-desc";
  return `https://github.com/${repo}/${listPath}?page=${pageNumber}&q=${query}`;
}

async function runFixtureMode(options: BenchmarkOptions): Promise<{
  items: GithubIssueItem[];
  urls: string[];
}> {
  const browser = await chromium.launch({ headless: true });
  try {
    const context = await browser.newContext();
    const page = await context.newPage();

    const items: GithubIssueItem[] = [];
    const urls: string[] = [];

    for (let pageNumber = 1; pageNumber <= options.pages; pageNumber += 1) {
      const fixturePath = path.resolve(exampleDir, "fixtures", `page-${pageNumber}.html`);
      const html = await fs.readFile(fixturePath, "utf8");
      await page.setContent(html, { waitUntil: "domcontentloaded" });
      await waitForIssueRows(page);
      items.push(...(await extractGithubIssueItems(page)));
      urls.push(`fixture://page-${pageNumber}.html`);
    }

    await context.close();
    return { items: dedupeItems(items), urls };
  } finally {
    await browser.close();
  }
}

async function runLiveMode(options: BenchmarkOptions): Promise<{
  items: GithubIssueItem[];
  urls: string[];
}> {
  const storageStatePath = path.resolve(exampleDir, "auth", "storageState.json");

  try {
    await fs.access(storageStatePath);
  } catch {
    throw new Error(
      "Missing auth/storageState.json. Create a logged-in GitHub storage state file before running live mode.",
    );
  }

  const browser = await chromium.launch({ headless: true });
  try {
    const context = await browser.newContext({ storageState: storageStatePath });
    const page = await context.newPage();

    const items: GithubIssueItem[] = [];
    const urls: string[] = [];

    for (let pageNumber = 1; pageNumber <= options.pages; pageNumber += 1) {
      const url = buildGitHubListUrl(options.repo, options.kind, pageNumber);
      await page.goto(url, { waitUntil: "domcontentloaded" });
      await waitForIssueRows(page);
      items.push(...(await extractGithubIssueItems(page)));
      urls.push(url);
    }

    await context.close();
    return { items: dedupeItems(items), urls };
  } finally {
    await browser.close();
  }
}

async function assertFixtureExpectation(items: GithubIssueItem[]): Promise<void> {
  const expectedPath = path.resolve(exampleDir, "fixtures", "expected-items.json");
  const raw = await fs.readFile(expectedPath, "utf8");
  const expected = JSON.parse(raw) as GithubIssueItem[];

  if (JSON.stringify(items) !== JSON.stringify(expected)) {
    throw new Error(
      [
        "Fixture extraction drifted from fixtures/expected-items.json.",
        `Expected ${expected.length} items but extracted ${items.length}.`,
        "Refresh the extractor or update the committed fixtures intentionally.",
      ].join(" "),
    );
  }
}

function buildMetrics(mode: BenchmarkMode, items: GithubIssueItem[], latencyMs: number): BenchmarkMetrics {
  const validCount = items.filter(validateGithubIssueItem).length;

  return {
    items_count: items.length,
    latency_ms: mode === "fixtures" ? 0 : Math.round(latencyMs),
    schema_match_rate: items.length === 0 ? 0 : Number((validCount / items.length).toFixed(4)),
    token_input: 0,
    token_output: 0,
    token_total: 0,
    map_created: 0,
    map_reused: 0,
    cache_hit_rate: 0,
  };
}

async function writeResult(result: BenchmarkResult, outputBase: string): Promise<void> {
  const normalizedOutputBase = stripKnownExtension(outputBase);
  await fs.mkdir(path.dirname(normalizedOutputBase), { recursive: true });
  await fs.writeFile(
    `${normalizedOutputBase}.json`,
    `${JSON.stringify(result, null, 2)}\n`,
    "utf8",
  );
  await writeRenderedArtifacts(result, normalizedOutputBase);
}

async function main(): Promise<void> {
  const options = parseArgs(process.argv.slice(2));
  const started = performance.now();

  const execution =
    options.mode === "fixtures" ? await runFixtureMode(options) : await runLiveMode(options);

  if (options.mode === "fixtures") {
    await assertFixtureExpectation(execution.items);
  }

  const finished = performance.now();
  const metrics = buildMetrics(options.mode, execution.items, finished - started);

  const result: BenchmarkResult = {
    target: {
      repo: options.repo,
      kind: options.kind,
      source: options.mode === "fixtures" ? "fixture-html" : "github-live",
      urls: execution.urls,
    },
    mode: options.mode,
    pages_scraped: options.pages,
    items: execution.items,
    metrics,
    generated_at: options.mode === "fixtures" ? FIXTURE_TIMESTAMP : new Date().toISOString(),
  };

  await writeResult(result, options.outputBase);
  process.stdout.write(
    `Wrote ${stripKnownExtension(options.outputBase)}.{json,md,html} for ${result.items.length} items\n`,
  );
}

if (process.argv[1] && path.resolve(process.argv[1]) === currentFilePath) {
  main().catch((error: unknown) => {
    const message = error instanceof Error ? error.message : String(error);
    process.stderr.write(`${message}\n`);
    process.exitCode = 1;
  });
}
