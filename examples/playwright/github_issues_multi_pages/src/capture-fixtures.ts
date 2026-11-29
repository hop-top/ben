import fs from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

type GithubListKind = "issues" | "pulls";

interface CaptureOptions {
  repo: string;
  kind: GithubListKind;
  pages: number;
}

const currentFilePath = fileURLToPath(import.meta.url);
const currentDir = path.dirname(currentFilePath);
const exampleDir = path.resolve(currentDir, "..");

function parseArgs(argv: string[]): CaptureOptions {
  const values = new Map<string, string>();

  for (let index = 0; index < argv.length; index += 1) {
    const token = argv[index];
    if (!token.startsWith("--")) {
      continue;
    }
    const next = argv[index + 1];
    if (next && !next.startsWith("--")) {
      values.set(token, next);
      index += 1;
    }
  }

  const repo = values.get("--repo") ?? "cli/cli";
  const kind = (values.get("--kind") ?? "issues") as GithubListKind;
  const pages = Number(values.get("--pages") ?? "3");

  if (kind !== "issues" && kind !== "pulls") {
    throw new Error(`Unsupported kind "${kind}". Expected issues or pulls.`);
  }
  if (!Number.isInteger(pages) || pages < 1) {
    throw new Error(`Invalid pages value "${pages}". Expected a positive integer.`);
  }

  return { repo, kind, pages };
}

function buildGitHubListUrl(repo: string, kind: GithubListKind, pageNumber: number): string {
  const listPath = kind === "issues" ? "issues" : "pulls";
  const query = kind === "issues" ? "is%3Aissue+sort%3Aupdated-desc" : "is%3Apr+sort%3Aupdated-desc";
  return `https://github.com/${repo}/${listPath}?page=${pageNumber}&q=${query}`;
}

async function main(): Promise<void> {
  const options = parseArgs(process.argv.slice(2));
  const storageStatePath = path.resolve(exampleDir, "auth", "storageState.json");

  try {
    await fs.access(storageStatePath);
  } catch {
    throw new Error(
      "Missing auth/storageState.json. Capture fixtures from a logged-in GitHub browser session first.",
    );
  }

  const browser = await chromium.launch({ headless: true });
  try {
    const context = await browser.newContext({ storageState: storageStatePath });
    const page = await context.newPage();

    for (let pageNumber = 1; pageNumber <= options.pages; pageNumber += 1) {
      const url = buildGitHubListUrl(options.repo, options.kind, pageNumber);
      await page.goto(url, { waitUntil: "domcontentloaded" });
      await page.waitForLoadState("networkidle");
      await page.waitForSelector('[data-testid="issue-row"], .js-issue-row, [id^="issue_"]');

      const html = await page.content();
      const outputPath = path.resolve(exampleDir, "fixtures", `page-${pageNumber}.html`);
      await fs.writeFile(outputPath, html, "utf8");
      process.stdout.write(`Captured ${url} -> ${outputPath}\n`);
    }

    await context.close();
  } finally {
    await browser.close();
  }
}

if (process.argv[1] && path.resolve(process.argv[1]) === currentFilePath) {
  main().catch((error: unknown) => {
    const message = error instanceof Error ? error.message : String(error);
    process.stderr.write(`${message}\n`);
    process.exitCode = 1;
  });
}

