import assert from "node:assert/strict";
import fs from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import {
  buildPrompt,
  normalizeItems,
  parseStats,
  runBenchmark,
  type RunStats,
} from "../src/ibr-run.ts";

const here = path.dirname(fileURLToPath(import.meta.url));
const fakeIbr = path.join(here, "fake-ibr.mjs");
const fixturesDir = path.resolve(here, "..", "..", "..", "playwright", "github_issues_multi_pages", "fixtures");

const stats = (over: Partial<RunStats> = {}): RunStats => ({
  tokenUsage: { prompt: 10, completion: 5, total: 15 },
  cache: { hits: 0, misses: 1, created: 1 },
  map_created: 1,
  map_reused: 0,
  ...over,
});

test("parseStats maps real fields only", () => {
  const parsed = parseStats(JSON.stringify({ schemaVersion: 1, ...stats() }));
  assert.equal(parsed.tokenUsage.total, 15);
  assert.equal(parsed.map_created, 1);
});

test("parseStats rejects unknown schemaVersion", () => {
  assert.throws(() => parseStats(JSON.stringify({ schemaVersion: 2, ...stats() })), /schemaVersion/);
});

test("parseStats rejects missing tokenUsage", () => {
  assert.throws(() => parseStats(JSON.stringify({ schemaVersion: 1, map_created: 0, map_reused: 0 })), /tokenUsage/);
});

test("parseStats rejects missing map counters", () => {
  assert.throws(
    () => parseStats(JSON.stringify({ schemaVersion: 1, tokenUsage: { prompt: 1, completion: 1, total: 2 }, cache: { hits: 0, misses: 0, created: 0 } })),
    /map_created/,
  );
});

test("buildPrompt is stable and names every schema field", () => {
  const a = buildPrompt("file:///x/page-1.html");
  assert.equal(a, buildPrompt("file:///x/page-1.html"));
  assert.match(a, /^url: file:\/\/\/x\/page-1\.html\ninstructions:\n/);
  for (const f of ["source_id", "title", "url", "author", "state", "timestamp", "labels"]) {
    assert.ok(a.includes(f), f);
  }
});

test("normalizeItems flattens nesting, coerces ids, splits string labels, dedupes", () => {
  const items = normalizeItems([
    [
      { source_id: 101, title: " A ", url: "u", author: "a", state: "Open", timestamp: "t", labels: "x, y" },
      { source_id: "101", title: "dup", url: "u", author: "a", state: "Open", timestamp: "t", labels: [] },
    ],
    [{ source_id: "102", title: "B", url: "u2", author: "b", state: "Closed", timestamp: "t2", labels: ["z"] }],
    "junk",
  ]);
  assert.equal(items.length, 2);
  assert.equal(items[0].source_id, "101");
  assert.equal(items[0].title, "A");
  assert.deepEqual(items[0].labels, ["x", "y"]);
});

test("normalizeItems keeps incomplete rows so schema_match_rate drops", () => {
  const items = normalizeItems([[{ source_id: "1", title: "t" }]]);
  assert.equal(items.length, 1);
  assert.equal(items[0].author, "");
});

async function harness(runClass: "cold" | "warm" | "repeat-n", repeat = 3, extraEnv: Record<string, string> = {}) {
  const work = await fs.mkdtemp(path.join(os.tmpdir(), "ibr-bench-test-"));
  const expected = path.join(fixturesDir, "expected-items.json");
  const result = await runBenchmark({
    runClass,
    repeat,
    pages: 3,
    repo: "octo-org/platform",
    kind: "issues",
    ibrBin: fakeIbr,
    fixturesDir,
    workDir: work,
    env: { FAKE_IBR_ITEMS: expected, ...extraEnv },
  });
  return { result, work };
}

test("cold: empty cache, creates a map per page, no reuse", async () => {
  const { result } = await harness("cold");
  assert.equal(result.run_class, "cold");
  assert.equal(result.metrics.items_count, 9);
  assert.equal(result.metrics.map_created, 3);
  assert.equal(result.metrics.map_reused, 0);
  assert.equal(result.metrics.token_total, 3 * 1700);
  assert.equal(result.metrics.token_input, 3 * 1250);
  assert.equal(result.metrics.token_output, 3 * 450);
  assert.equal(result.metrics.schema_match_rate, 1);
  assert.equal(result.metrics.cache_hit_rate, 0);
  assert.equal(result.runs.length, 1);
});

test("warm: primes cache unmeasured, measured run reuses with zero tokens", async () => {
  const { result } = await harness("warm");
  assert.equal(result.run_class, "warm");
  assert.equal(result.metrics.map_created, 0);
  assert.equal(result.metrics.map_reused, 3);
  assert.equal(result.metrics.token_total, 0);
  assert.equal(result.metrics.cache_hit_rate, 1);
  assert.deepEqual(result.runs.map((r) => r.measured), [false, true]);
  assert.equal(result.runs[0].map_created, 3);
});

test("repeat-n: sums n runs from empty cache and reports amortized cost", async () => {
  const { result } = await harness("repeat-n", 4);
  assert.equal(result.runs.length, 4);
  assert.equal(result.metrics.map_created, 3);
  assert.equal(result.metrics.map_reused, 9);
  assert.equal(result.metrics.token_total, 3 * 1700);
  assert.equal(result.metrics.items_count, 9);
  assert.equal(result.metrics.runs, 4);
  assert.equal(result.metrics.token_total_per_run, (3 * 1700) / 4);
  assert.equal(result.metrics.token_total_per_item, (3 * 1700) / 4 / 9);
  assert.equal(result.metrics.cache_hit_rate, 0.75);
});

test("uses an isolated CACHE_DIR under workDir", async () => {
  const { work } = await harness("cold");
  const entries = await fs.readdir(path.join(work, "cache"));
  assert.ok(entries.length > 0);
});

test("fails clearly when ibr exits nonzero", async () => {
  const work = await fs.mkdtemp(path.join(os.tmpdir(), "ibr-bench-test-"));
  await assert.rejects(
    runBenchmark({
      runClass: "cold", repeat: 1, pages: 1, repo: "r", kind: "issues",
      ibrBin: fakeIbr, fixturesDir, workDir: work,
      env: { FAKE_IBR_FAIL: "1" },
    }),
    /ibr exited/,
  );
});

test("rejects repeat < 1 and pages beyond fixtures", async () => {
  const work = await fs.mkdtemp(path.join(os.tmpdir(), "ibr-bench-test-"));
  const base = { runClass: "repeat-n" as const, pages: 3, repo: "r", kind: "issues" as const, ibrBin: fakeIbr, fixturesDir, workDir: work, env: {} };
  await assert.rejects(runBenchmark({ ...base, repeat: 0 }), /repeat/);
  await assert.rejects(runBenchmark({ ...base, repeat: 1, pages: 9 }), /fixture/);
});

test("valueAttrs passes --value-attrs to ibr and is recorded in config", async () => {
  const work = await fs.mkdtemp(path.join(os.tmpdir(), "ibr-bench-test-"));
  const log = path.join(work, "args.log");
  const base = {
    runClass: "cold" as const, repeat: 1, pages: 1, repo: "r", kind: "issues" as const,
    ibrBin: fakeIbr, fixturesDir, ibrCommit: "93cadd2",
    env: { FAKE_IBR_ITEMS: path.join(fixturesDir, "expected-items.json"), FAKE_IBR_ARGS_LOG: log, AI_PROVIDER: "anthropic", AI_MODEL: "m1" },
  };
  const on = await runBenchmark({ ...base, workDir: path.join(work, "on"), valueAttrs: true });
  assert.deepEqual(on.config, { ibr_commit: "93cadd2", provider: "anthropic", model: "m1", value_attrs: true, dom_mode: "dom", browser_launch_timeout_ms: 60000 });
  const off = await runBenchmark({ ...base, workDir: path.join(work, "off") });
  assert.equal(off.config.value_attrs, false);
  const lines = (await fs.readFile(log, "utf8")).trim().split("\n").map((l) => JSON.parse(l));
  assert.ok(lines[0].argv.includes("--value-attrs"));
  assert.ok(!lines[1].argv.includes("--value-attrs"));
});

test("ibr runs with workDir as cwd so it never writes into the repo", async () => {
  const work = await fs.mkdtemp(path.join(os.tmpdir(), "ibr-bench-test-"));
  const log = path.join(work, "args.log");
  await runBenchmark({
    runClass: "cold", repeat: 1, pages: 1, repo: "r", kind: "issues",
    ibrBin: fakeIbr, fixturesDir, workDir: path.join(work, "w"),
    env: { FAKE_IBR_ITEMS: path.join(fixturesDir, "expected-items.json"), FAKE_IBR_ARGS_LOG: log },
  });
  const rec = JSON.parse((await fs.readFile(log, "utf8")).trim().split("\n")[0]);
  assert.equal(await fs.realpath(rec.cwd), await fs.realpath(path.join(work, "w")));
});

test("parseStats reads map_skipped and defaults to empty when absent", () => {
  const base = { schemaVersion: 1, ...stats() };
  assert.deepEqual(parseStats(JSON.stringify(base)).map_skipped, []);
  const withSkips = parseStats(JSON.stringify({ ...base, map_skipped: [{ step: 0, reason: "value_not_found" }] }));
  assert.deepEqual(withSkips.map_skipped, [{ step: 0, reason: "value_not_found" }]);
});

test("parseStats rejects malformed map_skipped", () => {
  assert.throws(() => parseStats(JSON.stringify({ schemaVersion: 1, ...stats(), map_skipped: "x" })), /map_skipped/);
  assert.throws(() => parseStats(JSON.stringify({ schemaVersion: 1, ...stats(), map_skipped: [{ step: 0 }] })), /map_skipped/);
});

test("skip reasons are reported per run and summarized in the result", async () => {
  const { result } = await harness("cold");
  assert.deepEqual(result.map_skip_reasons, {});
  const work = await fs.mkdtemp(path.join(os.tmpdir(), "ibr-bench-test-"));
  const skipped = await runBenchmark({
    runClass: "repeat-n", repeat: 2, pages: 3, repo: "r", kind: "issues",
    ibrBin: fakeIbr, fixturesDir, workDir: work,
    env: { FAKE_IBR_ITEMS: path.join(fixturesDir, "expected-items.json"), FAKE_IBR_SKIP: "value_not_found" },
  });
  assert.deepEqual(skipped.map_skip_reasons, { value_not_found: 6 });
  assert.deepEqual(skipped.runs[0].map_skipped, { value_not_found: 3 });
});

test("a hung ibr invocation is killed after timeoutMs", async () => {
  const work = await fs.mkdtemp(path.join(os.tmpdir(), "ibr-bench-test-"));
  await assert.rejects(
    runBenchmark({
      runClass: "cold", repeat: 1, pages: 1, repo: "r", kind: "issues",
      ibrBin: fakeIbr, fixturesDir, workDir: work, timeoutMs: 500,
      env: { FAKE_IBR_HANG: "1" },
    }),
    /timed out after 500ms/,
  );
});

test("parseStats reads plan stats; absent plan is null", () => {
  const base = { schemaVersion: 1, ...stats() };
  assert.equal(parseStats(JSON.stringify(base)).plan, null);
  const withPlan = parseStats(
    JSON.stringify({ ...base, plan: { cached: false, calls: 1, tokens: { prompt: 1000, completion: 210, total: 1210 } } }),
  );
  assert.deepEqual(withPlan.plan, { cached: false, calls: 1, tokens: { prompt: 1000, completion: 210, total: 1210 } });
  assert.throws(() => parseStats(JSON.stringify({ ...base, plan: { cached: "no" } })), /plan/);
});

test("plan metrics: cold pays plan tokens, warm hits the plan cache", async () => {
  const cold = (await harness("cold")).result;
  assert.equal(cold.metrics.plan_calls, 3);
  assert.equal(cold.metrics.plan_tokens, 3 * 1210);
  assert.equal(cold.metrics.plan_cache_hits, 0);
  assert.equal(cold.metrics.llm_calls, 3 + 3); // plan + extract miss per page

  const warm = (await harness("warm")).result;
  assert.equal(warm.metrics.plan_calls, 0);
  assert.equal(warm.metrics.plan_tokens, 0);
  assert.equal(warm.metrics.plan_cache_hits, 3);
  assert.equal(warm.metrics.llm_calls, 0);
  assert.equal(warm.metrics.token_total, 0);
});

test("plan metrics are omitted when ibr reports no plan stats", async () => {
  const { result } = await harness("cold", 1, { FAKE_IBR_OMIT_PLAN: "1" });
  assert.equal(result.metrics.plan_tokens, undefined);
  assert.equal(result.metrics.llm_calls, undefined);
});

test("launch timeout is passed to ibr and recorded in config", async () => {
  const work = await fs.mkdtemp(path.join(os.tmpdir(), "ibr-bench-test-"));
  const log = path.join(work, "args.log");
  const result = await runBenchmark({
    runClass: "cold", repeat: 1, pages: 1, repo: "r", kind: "issues",
    ibrBin: fakeIbr, fixturesDir, workDir: path.join(work, "w"), launchTimeoutMs: 45000,
    env: { FAKE_IBR_ITEMS: path.join(fixturesDir, "expected-items.json"), FAKE_IBR_ARGS_LOG: log },
  });
  assert.equal(result.config.browser_launch_timeout_ms, 45000);
  const rec = JSON.parse((await fs.readFile(log, "utf8")).trim().split("\n")[0]);
  assert.equal(rec.launchTimeout, "45000");
});

test("launch timeout defaults to 60000", async () => {
  const { result } = await harness("cold");
  assert.equal(result.config.browser_launch_timeout_ms, 60000);
});

const capInput = (work: string, maxLlmCalls: number, extra: Record<string, string> = {}) => ({
  runClass: "cold" as const, repeat: 1, pages: 3, repo: "r", kind: "issues" as const,
  ibrBin: fakeIbr, fixturesDir, workDir: work, maxLlmCalls,
  env: { FAKE_IBR_ITEMS: path.join(fixturesDir, "expected-items.json"), ...extra },
});

test("maxLlmCalls counts plan + extract calls and aborts before exceeding the cap", async () => {
  // each cold page costs 2 calls (plan + extract); cap 5 stops before page 3 (4 spent, worst case +2)
  const work = await fs.mkdtemp(path.join(os.tmpdir(), "ibr-bench-test-"));
  await assert.rejects(runBenchmark(capInput(work, 5)), /call cap reached \(4 LLM calls, cap 5\)/);
});

test("maxLlmCalls at the exact worst case does not abort", async () => {
  const work = await fs.mkdtemp(path.join(os.tmpdir(), "ibr-bench-test-"));
  const r = await runBenchmark(capInput(work, 6));
  assert.equal(r.metrics.llm_calls, 6);
});

test("maxLlmCalls does not charge fully cached passes", async () => {
  const work = await fs.mkdtemp(path.join(os.tmpdir(), "ibr-bench-test-"));
  const r = await runBenchmark({ ...capInput(work, 8), runClass: "repeat-n", repeat: 4 });
  assert.equal(r.metrics.llm_calls, 6);
});
