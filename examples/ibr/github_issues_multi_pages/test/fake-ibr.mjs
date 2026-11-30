#!/usr/bin/env node
// Fake ibr for harness tests. Emulates --stats-json, -o and a per-URL map cache in CACHE_DIR.
import fs from "node:fs";
import path from "node:path";
import crypto from "node:crypto";

const argv = process.argv.slice(2);
if (process.env.FAKE_IBR_FAIL) {
  process.stderr.write("fake ibr failure\n");
  process.exit(3);
}
if (process.env.FAKE_IBR_HANG) setInterval(() => {}, 1000);
const flag = (name) => {
  const i = argv.indexOf(name);
  return i >= 0 ? argv[i + 1] : undefined;
};
if (process.env.FAKE_IBR_ARGS_LOG) fs.appendFileSync(process.env.FAKE_IBR_ARGS_LOG, JSON.stringify({ argv: argv.slice(0, -1), cwd: process.cwd(), launchTimeout: process.env.BROWSER_LAUNCH_TIMEOUT_MS }) + "\n");
if (process.env.FAKE_IBR_HANG) await new Promise(() => {});
const statsPath = flag("--stats-json");
const outPath = flag("-o") ?? flag("--output");
const prompt = argv[argv.length - 1];
const url = /^url: (\S+)/m.exec(prompt)?.[1] ?? "";
const page = Number(/page-(\d+)\.html/.exec(url)?.[1] ?? "0");

const cacheDir = process.env.CACHE_DIR;
if (!cacheDir) {
  process.stderr.write("CACHE_DIR not set\n");
  process.exit(4);
}
fs.mkdirSync(path.join(cacheDir, "extract"), { recursive: true });
const key = crypto.createHash("sha256").update(prompt).digest("hex");
const entry = path.join(cacheDir, "extract", `${key}.json`);
const warm = fs.existsSync(entry);
if (!warm) fs.writeFileSync(entry, "{}");
fs.mkdirSync(path.join(cacheDir, "plan"), { recursive: true });
const planEntry = path.join(cacheDir, "plan", `${key}.json`);
const planCached = fs.existsSync(planEntry) && !process.env.FAKE_IBR_NO_PLAN_CACHE;
if (!planCached) fs.writeFileSync(planEntry, "{}");

const all = JSON.parse(fs.readFileSync(process.env.FAKE_IBR_ITEMS, "utf8"));
const pageItems = all.slice((page - 1) * 3, page * 3);
fs.writeFileSync(outPath, JSON.stringify([pageItems]));

const stats = {
  schemaVersion: 1,
  tokenUsage: warm ? { prompt: 0, completion: 0, total: 0 } : { prompt: 1250, completion: 450, total: 1700 },
  cache: warm ? { hits: 1, misses: 0, created: 0 } : { hits: 0, misses: 1, created: 1 },
  map_created: warm ? 0 : 1,
  map_reused: warm ? 1 : 0,
  plan: planCached
    ? { cached: true, calls: 0, tokens: { prompt: 0, completion: 0, total: 0 } }
    : { cached: false, calls: 1, tokens: { prompt: 1000, completion: 210, total: 1210 } },
  map_family_reused: 0,
  map_skipped: process.env.FAKE_IBR_SKIP ? [{ step: 0, reason: process.env.FAKE_IBR_SKIP }] : [],
};
if (process.env.FAKE_IBR_OMIT_PLAN) delete stats.plan;
fs.writeFileSync(statsPath, JSON.stringify(stats));
