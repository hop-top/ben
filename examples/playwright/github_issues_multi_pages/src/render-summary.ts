import fs from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import type { BenchmarkResult, GithubIssueItem } from "./schema.ts";

function escapeHtml(value: string): string {
  return value
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

function labelsText(item: GithubIssueItem): string {
  return item.labels.length > 0 ? item.labels.join(", ") : "(none)";
}

export function renderMarkdown(result: BenchmarkResult): string {
  const lines: string[] = [
    `# GitHub ${result.target.kind} benchmark`,
    "",
    `- Target: \`${result.target.repo}\``,
    `- Mode: \`${result.mode}\``,
    `- Pages scraped: \`${result.pages_scraped}\``,
    `- Generated at: \`${result.generated_at}\``,
    "",
    "## Metrics",
    "",
    "| Metric | Value |",
    "|--------|-------|",
  ];

  for (const [key, value] of Object.entries(result.metrics)) {
    lines.push(`| ${key} | ${value} |`);
  }

  lines.push("", "## Items", "");
  lines.push("| ID | Title | Author | State | Timestamp | Labels |");
  lines.push("|----|-------|--------|-------|-----------|--------|");

  for (const item of result.items) {
    lines.push(
      `| ${item.source_id} | ${item.title} | ${item.author} | ${item.state} | ${item.timestamp} | ${labelsText(item)} |`,
    );
  }

  lines.push("", "## Source URLs", "");
  for (const url of result.target.urls) {
    lines.push(`- ${url}`);
  }

  lines.push("");
  return `${lines.join("\n")}\n`;
}

export function renderHtml(result: BenchmarkResult): string {
  const metricRows = Object.entries(result.metrics)
    .map(
      ([key, value]) =>
        `<tr><th>${escapeHtml(key)}</th><td>${escapeHtml(String(value))}</td></tr>`,
    )
    .join("");

  const itemRows = result.items
    .map(
      (item) => `<tr>
  <td>${escapeHtml(item.source_id)}</td>
  <td><a href="${escapeHtml(item.url)}">${escapeHtml(item.title)}</a></td>
  <td>${escapeHtml(item.author)}</td>
  <td>${escapeHtml(item.state)}</td>
  <td>${escapeHtml(item.timestamp)}</td>
  <td>${escapeHtml(labelsText(item))}</td>
</tr>`,
    )
    .join("");

  const sourceLinks = result.target.urls
    .map((url) => `<li><a href="${escapeHtml(url)}">${escapeHtml(url)}</a></li>`)
    .join("");

  return `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <title>GitHub ${escapeHtml(result.target.kind)} benchmark</title>
    <style>
      :root {
        color-scheme: light;
        --bg: #f5f7fb;
        --card: #ffffff;
        --ink: #132238;
        --muted: #5d6d82;
        --line: #d6e0ea;
        --accent: #0f62fe;
      }
      body {
        margin: 0;
        padding: 32px;
        background: radial-gradient(circle at top left, #ffffff, var(--bg));
        color: var(--ink);
        font-family: "Iowan Old Style", "Palatino Linotype", Georgia, serif;
        font-size: 16px;
        line-height: 1.5;
      }
      main {
        max-width: 1120px;
        margin: 0 auto;
        display: grid;
        gap: 24px;
      }
      .card {
        background: var(--card);
        border: 1px solid var(--line);
        border-radius: 18px;
        padding: 24px;
        box-shadow: 0 12px 36px rgba(19, 34, 56, 0.08);
      }
      h1, h2 {
        margin: 0 0 12px;
        line-height: 1.2;
      }
      h1 {
        font-size: 36px;
        letter-spacing: -0.01em;
      }
      h2 {
        font-size: 22px;
      }
      p, li {
        color: var(--muted);
      }
      table {
        width: 100%;
        border-collapse: collapse;
      }
      th, td {
        padding: 10px 12px;
        border-bottom: 1px solid var(--line);
        text-align: left;
        vertical-align: top;
      }
      th {
        color: var(--ink);
      }
      a {
        color: var(--accent);
        text-decoration: none;
      }
      .meta {
        display: grid;
        grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
        gap: 12px;
      }
      .pill {
        background: #ebf2ff;
        border: 1px solid #c4d7ff;
        border-radius: 999px;
        display: inline-block;
        padding: 6px 10px;
        color: #103b8c;
        font-size: 14px;
      }
    </style>
  </head>
  <body>
    <main>
      <section class="card">
        <h1>GitHub ${escapeHtml(result.target.kind)} benchmark</h1>
        <div class="meta">
          <div><span class="pill">repo: ${escapeHtml(result.target.repo)}</span></div>
          <div><span class="pill">mode: ${escapeHtml(result.mode)}</span></div>
          <div><span class="pill">pages: ${escapeHtml(String(result.pages_scraped))}</span></div>
          <div><span class="pill">generated_at: ${escapeHtml(result.generated_at)}</span></div>
        </div>
      </section>

      <section class="card">
        <h2>Metrics</h2>
        <table>
          <tbody>${metricRows}</tbody>
        </table>
      </section>

      <section class="card">
        <h2>Extracted items</h2>
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>Title</th>
              <th>Author</th>
              <th>State</th>
              <th>Timestamp</th>
              <th>Labels</th>
            </tr>
          </thead>
          <tbody>${itemRows}</tbody>
        </table>
      </section>

      <section class="card">
        <h2>Source URLs</h2>
        <ul>${sourceLinks}</ul>
      </section>
    </main>
  </body>
</html>
`;
}

export async function writeRenderedArtifacts(
  result: BenchmarkResult,
  outputBase: string,
): Promise<void> {
  const markdown = renderMarkdown(result);
  const html = renderHtml(result);

  await fs.mkdir(path.dirname(outputBase), { recursive: true });
  await fs.writeFile(`${outputBase}.md`, markdown, "utf8");
  await fs.writeFile(`${outputBase}.html`, html, "utf8");
}

async function main(): Promise<void> {
  const args = process.argv.slice(2);
  const inputFlagIndex = args.indexOf("--input");
  if (inputFlagIndex === -1 || !args[inputFlagIndex + 1]) {
    throw new Error("Usage: tsx src/render-summary.ts --input <result.json> [--output <stem>]");
  }

  const inputPath = path.resolve(args[inputFlagIndex + 1]);
  const outputFlagIndex = args.indexOf("--output");
  const outputBase =
    outputFlagIndex !== -1 && args[outputFlagIndex + 1]
      ? path.resolve(args[outputFlagIndex + 1])
      : inputPath.replace(/\.json$/i, "");

  const raw = await fs.readFile(inputPath, "utf8");
  const result = JSON.parse(raw) as BenchmarkResult;
  await writeRenderedArtifacts(result, outputBase);
  process.stdout.write(`Rendered ${outputBase}.md and ${outputBase}.html\n`);
}

const currentFilePath = fileURLToPath(import.meta.url);
if (process.argv[1] && path.resolve(process.argv[1]) === currentFilePath) {
  main().catch((error: unknown) => {
    const message = error instanceof Error ? error.message : String(error);
    process.stderr.write(`${message}\n`);
    process.exitCode = 1;
  });
}
