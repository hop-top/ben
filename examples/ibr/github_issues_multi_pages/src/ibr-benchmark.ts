import fs from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { writeRenderedArtifacts } from "../../../playwright/github_issues_multi_pages/src/render-summary.ts";
import type { GithubListKind } from "../../../playwright/github_issues_multi_pages/src/schema.ts";
import { runBenchmark, type RunClass } from "./ibr-run.ts";

const currentFilePath = fileURLToPath(import.meta.url);
const exampleDir = path.resolve(path.dirname(currentFilePath), "..");
const fixturesDir = path.resolve(exampleDir, "..", "..", "playwright", "github_issues_multi_pages", "fixtures");

function parseArgs(argv: string[]): Map<string, string> {
  const args = new Map<string, string>();
  for (let i = 0; i < argv.length; i += 1) {
    const token = argv[i];
    if (!token.startsWith("--")) continue;
    const next = argv[i + 1];
    if (next && !next.startsWith("--")) {
      args.set(token, next);
      i += 1;
    } else {
      args.set(token, "true");
    }
  }
  return args;
}

function stripKnownExtension(value: string): string {
  return value.replace(/\.(json|md|html)$/i, "");
}

async function main(): Promise<void> {
  const args = parseArgs(process.argv.slice(2));
  const mode = args.get("--mode") ?? "fixtures";
  if (mode !== "fixtures") {
    throw new Error(`Unsupported mode "${mode}". The ibr harness runs fixtures only.`);
  }
  const runClass = (args.get("--run-class") ?? "cold") as RunClass;
  if (!["cold", "warm", "repeat-n"].includes(runClass)) {
    throw new Error(`Unsupported run class "${runClass}". Expected cold, warm or repeat-n.`);
  }
  const kind = (args.get("--kind") ?? "issues") as GithubListKind;
  if (kind !== "issues" && kind !== "pulls") {
    throw new Error(`Unsupported kind "${kind}". Expected issues or pulls.`);
  }
  const pages = Number(args.get("--pages") ?? "3");
  const repeat = Number(args.get("--repeat") ?? "5");
  const repo = args.get("--repo") ?? "octo-org/platform";
  const ibrBin = args.get("--ibr-bin") ?? process.env.IBR_BIN ?? "ibr";

  const workDir = args.get("--work-dir")
    ? path.resolve(args.get("--work-dir") as string)
    : await fs.mkdtemp(path.join(os.tmpdir(), "ibr-bench-"));
  const outputBase = stripKnownExtension(
    args.get("--output")
      ? path.resolve(exampleDir, args.get("--output") as string)
      : path.resolve(exampleDir, "results", "local", new Date().toISOString(), `ibr-${runClass}`),
  );

  const result = await runBenchmark({
    runClass,
    repeat,
    pages,
    repo,
    kind,
    ibrBin,
    timeoutMs: args.has("--timeout-ms") ? Number(args.get("--timeout-ms")) : undefined,
    maxLlmCalls: args.has("--max-llm-calls") ? Number(args.get("--max-llm-calls")) : undefined,
    launchTimeoutMs: args.has("--launch-timeout-ms") ? Number(args.get("--launch-timeout-ms")) : undefined,
    valueAttrs: args.has("--value-attrs"),
    ibrCommit: args.get("--ibr-commit") ?? process.env.IBR_COMMIT,
    fixturesDir,
    workDir,
    env: {},
  });

  await fs.mkdir(path.dirname(outputBase), { recursive: true });
  await fs.writeFile(`${outputBase}.json`, `${JSON.stringify(result, null, 2)}\n`, "utf8");
  await writeRenderedArtifacts(result, outputBase);
  process.stdout.write(`Wrote ${outputBase}.{json,md,html} for ${result.items.length} items\n`);
}

if (process.argv[1] && path.resolve(process.argv[1]) === currentFilePath) {
  main().catch((error: unknown) => {
    process.stderr.write(`${error instanceof Error ? error.message : String(error)}\n`);
    process.exitCode = 1;
  });
}
