import { execFile } from "node:child_process";
import fs from "node:fs/promises";
import path from "node:path";
import { performance } from "node:perf_hooks";
import { pathToFileURL } from "node:url";
import { promisify } from "node:util";
import {
  dedupeItems,
  validateGithubIssueItem,
  type BenchmarkMetrics,
  type GithubIssueItem,
  type GithubListKind,
} from "../../../playwright/github_issues_multi_pages/src/schema.ts";

const execFileAsync = promisify(execFile);

export type RunClass = "cold" | "warm" | "repeat-n";

/** Subset of `ibr --stats-json` (schemaVersion 1) this harness reads. */
export interface RunStats {
  tokenUsage: { prompt: number; completion: number; total: number };
  cache: { hits: number; misses: number; created: number };
  map_created: number;
  map_reused: number;
  /** ibr >= f293fbc; [] when absent */
  map_skipped: { step: number; reason: string }[];
  /** ibr >= d239a5a; null when ibr reports no plan stats */
  plan: PlanStats | null;
}

export interface PlanStats {
  cached: boolean;
  calls: number;
  tokens: { prompt: number; completion: number; total: number };
}

export interface IbrMetrics extends BenchmarkMetrics {
  /** repeat-n only */
  runs?: number;
  /** task-parse LLM call share (ibr stats `plan`); omitted when ibr reports none */
  plan_calls?: number;
  plan_tokens?: number;
  /** invocations whose task plan came from ibr's plan cache */
  plan_cache_hits?: number;
  /** plan calls + extract LLM calls (cache.misses) */
  llm_calls?: number;
  token_total_per_run?: number;
  token_total_per_item?: number;
}

export interface RunRecord {
  index: number;
  measured: boolean;
  latency_ms: number;
  items_count: number;
  token_total: number;
  map_created: number;
  map_reused: number;
  cache_hits: number;
  cache_misses: number;
  /** skip reason code -> count (ibr map_skipped) */
  map_skipped: Record<string, number>;
}

export interface IbrBenchmarkResult {
  tool: "ibr";
  run_class: RunClass;
  target: { repo: string; kind: GithubListKind; source: "fixture-html"; urls: string[] };
  mode: "fixtures";
  pages_scraped: number;
  items: GithubIssueItem[];
  metrics: IbrMetrics;
  runs: RunRecord[];
  /** skip reason code -> count over measured runs */
  map_skip_reasons: Record<string, number>;
  /** how ibr was invoked; recorded so results are reproducible */
  config: IbrConfig;
  generated_at: string;
}

export interface IbrConfig {
  /** ibr commit under test, as declared by the operator (ibr does not report it) */
  ibr_commit: string;
  provider: string;
  model: string;
  /** ibr --value-attrs: keep datetime/value/data-* in the DOM view */
  value_attrs: boolean;
  dom_mode: "dom";
  browser_launch_timeout_ms: number;
}

export interface BenchmarkInput {
  runClass: RunClass;
  repeat: number;
  pages: number;
  repo: string;
  kind: GithubListKind;
  ibrBin: string;
  fixturesDir: string;
  /** scratch dir; ibr cache lives in <workDir>/cache */
  workDir: string;
  /** abort before an ibr call once cumulative cache misses (about one LLM call each) reach this */
  maxMisses?: number;
  /** per ibr invocation; a hung browser launch is killed (default 240000) */
  timeoutMs?: number;
  /** pass --value-attrs to ibr (opt-in; default off, as in ibr) */
  valueAttrs?: boolean;
  /** ibr commit under test, recorded in result config */
  ibrCommit?: string;
  env: Record<string, string | undefined>;
}

const FIELD_SPEC =
  "source_id (issue number as a string), title, url (absolute issue URL), author (login), " +
  "state (Open or Closed), timestamp (ISO 8601 UTC datetime of the relative-time element), " +
  "labels (array of label names)";

export function buildPrompt(url: string): string {
  return `url: ${url}\ninstructions:\n  - extract every issue row as an item with exactly these fields: ${FIELD_SPEC}`;
}

function num(value: unknown, name: string): number {
  if (typeof value !== "number" || !Number.isFinite(value)) {
    throw new Error(`ibr stats missing numeric ${name}`);
  }
  return value;
}

function parsePlan(value: unknown): PlanStats | null {
  if (value === undefined) return null;
  const plan = value as Record<string, any> | null;
  if (!plan || typeof plan.cached !== "boolean" || !plan.tokens) {
    throw new Error("ibr stats plan needs boolean cached, numeric calls and tokens");
  }
  return {
    cached: plan.cached,
    calls: num(plan.calls, "plan.calls"),
    tokens: {
      prompt: num(plan.tokens.prompt, "plan.tokens.prompt"),
      completion: num(plan.tokens.completion, "plan.tokens.completion"),
      total: num(plan.tokens.total, "plan.tokens.total"),
    },
  };
}

function parseSkips(value: unknown): { step: number; reason: string }[] {
  if (value === undefined) return [];
  if (!Array.isArray(value)) throw new Error("ibr stats map_skipped must be an array");
  return value.map((entry) => {
    if (!entry || typeof entry.step !== "number" || typeof entry.reason !== "string") {
      throw new Error("ibr stats map_skipped entries need numeric step and string reason");
    }
    return { step: entry.step, reason: entry.reason };
  });
}

function countReasons(skips: { reason: string }[], into: Record<string, number> = {}): Record<string, number> {
  for (const skip of skips) into[skip.reason] = (into[skip.reason] ?? 0) + 1;
  return into;
}

export function parseStats(raw: string): RunStats {
  const doc = JSON.parse(raw) as Record<string, any>;
  if (doc.schemaVersion !== 1) {
    throw new Error(`unsupported ibr stats schemaVersion ${String(doc.schemaVersion)}`);
  }
  const usage = doc.tokenUsage;
  if (!usage || typeof usage !== "object") {
    throw new Error("ibr stats missing tokenUsage");
  }
  const cache = doc.cache;
  if (!cache || typeof cache !== "object") {
    throw new Error("ibr stats missing cache");
  }
  return {
    tokenUsage: {
      prompt: num(usage.prompt, "tokenUsage.prompt"),
      completion: num(usage.completion, "tokenUsage.completion"),
      total: num(usage.total, "tokenUsage.total"),
    },
    cache: {
      hits: num(cache.hits, "cache.hits"),
      misses: num(cache.misses, "cache.misses"),
      created: num(cache.created, "cache.created"),
    },
    map_created: num(doc.map_created, "map_created"),
    map_reused: num(doc.map_reused, "map_reused"),
    map_skipped: parseSkips(doc.map_skipped),
    plan: parsePlan(doc.plan),
  };
}

function str(value: unknown): string {
  if (typeof value === "string") return value.trim();
  if (typeof value === "number") return String(value);
  return "";
}

function labelsOf(value: unknown): string[] {
  if (Array.isArray(value)) {
    return value.map(str).filter((l) => l.length > 0);
  }
  if (typeof value === "string") {
    return value.split(",").map((l) => l.trim()).filter((l) => l.length > 0);
  }
  return [];
}

function collectObjects(value: unknown, out: Record<string, unknown>[]): void {
  if (Array.isArray(value)) {
    for (const entry of value) collectObjects(entry, out);
  } else if (value && typeof value === "object") {
    out.push(value as Record<string, unknown>);
  }
}

/** Flatten ibr extracts (array of arrays of objects) into schema items. Incomplete rows are kept. */
export function normalizeItems(extracts: unknown): GithubIssueItem[] {
  const objects: Record<string, unknown>[] = [];
  collectObjects(extracts, objects);
  const items = objects.map((o) => ({
    source_id: str(o.source_id),
    title: str(o.title),
    url: str(o.url),
    author: str(o.author),
    state: str(o.state),
    timestamp: str(o.timestamp),
    labels: labelsOf(o.labels),
  }));
  return dedupeItems(items);
}

/** LLM calls spent so far in this harness run, from ibr stats (plan.calls + cache.misses) */
const spent = { llmCalls: 0 };

/** worst case per ibr invocation: one plan call + one extract call */
const MAX_CALLS_PER_INVOCATION = 2;

function llmCallsOf(stats: RunStats): number {
  return (stats.plan?.calls ?? 0) + stats.cache.misses;
}

interface PassResult {
  planCachedCount: number;
  items: GithubIssueItem[];
  stats: RunStats;
  latencyMs: number;
}

async function runPass(input: BenchmarkInput, cacheDir: string, tag: string): Promise<PassResult> {
  const total: RunStats = {
    tokenUsage: { prompt: 0, completion: 0, total: 0 },
    cache: { hits: 0, misses: 0, created: 0 },
    map_created: 0,
    map_reused: 0,
    map_skipped: [],
    plan: { cached: true, calls: 0, tokens: { prompt: 0, completion: 0, total: 0 } },
  };
  let planSeen = 0;
  let planCachedCount = 0;
  const rawExtracts: unknown[] = [];
  const started = performance.now();

  for (let page = 1; page <= input.pages; page += 1) {
    const url = pathToFileURL(path.join(input.fixturesDir, `page-${page}.html`)).href;
    const statsPath = path.join(input.workDir, `${tag}-page-${page}.stats.json`);
    const outPath = path.join(input.workDir, `${tag}-page-${page}.extract.json`);
    if (input.maxLlmCalls !== undefined && spent.llmCalls + MAX_CALLS_PER_INVOCATION > input.maxLlmCalls) {
      throw new Error(`LLM call cap reached (${spent.llmCalls} LLM calls, cap ${input.maxLlmCalls})`);
    }
    const args = ["--mode", "dom", "-q", ...(input.valueAttrs ? ["--value-attrs"] : []), "--stats-json", statsPath, "-o", outPath, buildPrompt(url)];
    try {
      await execFileAsync(input.ibrBin, args, {
        cwd: input.workDir,
        timeout: input.timeoutMs ?? 240_000,
        killSignal: "SIGKILL",
        env: {
          ...process.env,
          ...input.env,
          CACHE_DIR: cacheDir,
          BROWSER_LAUNCH_TIMEOUT_MS: String(input.launchTimeoutMs ?? 60_000),
        },
        maxBuffer: 64 * 1024 * 1024,
      });
    } catch (error) {
      const err = error as { code?: unknown; killed?: boolean; stderr?: string; message: string };
      if (err.killed) {
        throw new Error(`ibr timed out after ${input.timeoutMs ?? 240_000}ms on page ${page}`);
      }
      throw new Error(`ibr exited with ${String(err.code)} on page ${page}: ${(err.stderr ?? err.message).trim()}`);
    }
    const stats = parseStats(await fs.readFile(statsPath, "utf8"));
    total.tokenUsage.prompt += stats.tokenUsage.prompt;
    total.tokenUsage.completion += stats.tokenUsage.completion;
    total.tokenUsage.total += stats.tokenUsage.total;
    total.cache.hits += stats.cache.hits;
    total.cache.misses += stats.cache.misses;
    spent.llmCalls += llmCallsOf(stats);
    if (stats.plan) {
      planSeen += 1;
      if (stats.plan.cached) planCachedCount += 1;
      total.plan!.calls += stats.plan.calls;
      total.plan!.tokens.prompt += stats.plan.tokens.prompt;
      total.plan!.tokens.completion += stats.plan.tokens.completion;
      total.plan!.tokens.total += stats.plan.tokens.total;
    }
    total.cache.created += stats.cache.created;
    total.map_created += stats.map_created;
    total.map_reused += stats.map_reused;
    total.map_skipped.push(...stats.map_skipped);
    rawExtracts.push(JSON.parse(await fs.readFile(outPath, "utf8")));
  }

  if (planSeen === 0) {
    total.plan = null;
  } else {
    total.plan!.cached = planCachedCount === planSeen;
  }
  return {
    items: normalizeItems(rawExtracts),
    stats: total,
    planCachedCount,
    latencyMs: Math.round(performance.now() - started),
  };
}

function hitRate(hits: number, misses: number): number {
  const lookups = hits + misses;
  return lookups === 0 ? 0 : Number((hits / lookups).toFixed(4));
}

function record(index: number, measured: boolean, pass: PassResult): RunRecord {
  return {
    index,
    measured,
    latency_ms: pass.latencyMs,
    items_count: pass.items.length,
    token_total: pass.stats.tokenUsage.total,
    map_created: pass.stats.map_created,
    map_reused: pass.stats.map_reused,
    cache_hits: pass.stats.cache.hits,
    cache_misses: pass.stats.cache.misses,
    map_skipped: countReasons(pass.stats.map_skipped),
  };
}

export async function runBenchmark(input: BenchmarkInput): Promise<IbrBenchmarkResult> {
  if (input.runClass === "repeat-n" && (!Number.isInteger(input.repeat) || input.repeat < 1)) {
    throw new Error(`repeat must be a positive integer, got ${input.repeat}`);
  }
  if (!Number.isInteger(input.pages) || input.pages < 1) {
    throw new Error(`pages must be a positive integer, got ${input.pages}`);
  }
  for (let page = 1; page <= input.pages; page += 1) {
    try {
      await fs.access(path.join(input.fixturesDir, `page-${page}.html`));
    } catch {
      throw new Error(`fixture page-${page}.html not found in ${input.fixturesDir}`);
    }
  }

  spent.llmCalls = 0;
  await fs.mkdir(input.workDir, { recursive: true });
  const cacheDir = path.join(input.workDir, "cache");
  await fs.rm(cacheDir, { recursive: true, force: true });
  await fs.mkdir(cacheDir, { recursive: true });

  const measured: PassResult[] = [];
  const runs: RunRecord[] = [];

  if (input.runClass === "warm") {
    const prime = await runPass(input, cacheDir, "prime");
    runs.push(record(0, false, prime));
  }
  const count = input.runClass === "repeat-n" ? input.repeat : 1;
  for (let i = 0; i < count; i += 1) {
    const pass = await runPass(input, cacheDir, `run${i + 1}`);
    measured.push(pass);
    runs.push(record(runs.length, true, pass));
  }

  const last = measured[measured.length - 1];
  const sum = (pick: (p: PassResult) => number) => measured.reduce((acc, p) => acc + pick(p), 0);
  const hits = sum((p) => p.stats.cache.hits);
  const misses = sum((p) => p.stats.cache.misses);
  const tokenTotal = sum((p) => p.stats.tokenUsage.total);
  const matchRate =
    measured.reduce(
      (acc, p) =>
        acc + (p.items.length === 0 ? 0 : p.items.filter(validateGithubIssueItem).length / p.items.length),
      0,
    ) / measured.length;

  const metrics: IbrMetrics = {
    items_count: last.items.length,
    latency_ms: sum((p) => p.latencyMs),
    schema_match_rate: Number(matchRate.toFixed(4)),
    token_input: sum((p) => p.stats.tokenUsage.prompt),
    token_output: sum((p) => p.stats.tokenUsage.completion),
    token_total: tokenTotal,
    map_created: sum((p) => p.stats.map_created),
    map_reused: sum((p) => p.stats.map_reused),
    cache_hit_rate: hitRate(hits, misses),
  };
  if (measured.every((p) => p.stats.plan !== null)) {
    metrics.plan_calls = sum((p) => p.stats.plan!.calls);
    metrics.plan_tokens = sum((p) => p.stats.plan!.tokens.total);
    metrics.plan_cache_hits = sum((p) => p.planCachedCount);
    metrics.llm_calls = sum((p) => llmCallsOf(p.stats));
  }
  if (input.runClass === "repeat-n") {
    metrics.runs = measured.length;
    metrics.token_total_per_run = tokenTotal / measured.length;
    metrics.token_total_per_item = last.items.length === 0 ? 0 : tokenTotal / measured.length / last.items.length;
  }

  return {
    tool: "ibr",
    run_class: input.runClass,
    target: {
      repo: input.repo,
      kind: input.kind,
      source: "fixture-html",
      urls: Array.from({ length: input.pages }, (_, i) => `fixture://page-${i + 1}.html`),
    },
    mode: "fixtures",
    pages_scraped: input.pages,
    items: last.items,
    metrics,
    runs,
    map_skip_reasons: measured.reduce((acc, p) => countReasons(p.stats.map_skipped, acc), {} as Record<string, number>),
    config: {
      ibr_commit: input.ibrCommit ?? "unknown",
      provider: input.env.AI_PROVIDER ?? process.env.AI_PROVIDER ?? "openai",
      model: input.env.AI_MODEL ?? process.env.AI_MODEL ?? "default",
      value_attrs: input.valueAttrs === true,
      dom_mode: "dom",
      browser_launch_timeout_ms: input.launchTimeoutMs ?? 60_000,
    },
    generated_at: new Date().toISOString(),
  };
}
