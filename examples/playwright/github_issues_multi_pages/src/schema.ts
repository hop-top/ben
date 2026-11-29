export type BenchmarkMode = "fixtures" | "live";
export type GithubListKind = "issues" | "pulls";

export interface GithubIssueItem {
  source_id: string;
  title: string;
  url: string;
  author: string;
  state: string;
  timestamp: string;
  labels: string[];
}

export interface BenchmarkMetrics {
  items_count: number;
  latency_ms: number;
  schema_match_rate: number;
  token_input: number;
  token_output: number;
  token_total: number;
  map_created: number;
  map_reused: number;
  cache_hit_rate: number;
}

export interface BenchmarkTarget {
  repo: string;
  kind: GithubListKind;
  source: "fixture-html" | "github-live";
  urls: string[];
}

export interface BenchmarkResult {
  target: BenchmarkTarget;
  mode: BenchmarkMode;
  pages_scraped: number;
  items: GithubIssueItem[];
  metrics: BenchmarkMetrics;
  generated_at: string;
}

export function validateGithubIssueItem(item: GithubIssueItem): boolean {
  return (
    typeof item.source_id === "string" &&
    item.source_id.length > 0 &&
    typeof item.title === "string" &&
    item.title.length > 0 &&
    typeof item.url === "string" &&
    item.url.length > 0 &&
    typeof item.author === "string" &&
    item.author.length > 0 &&
    typeof item.state === "string" &&
    item.state.length > 0 &&
    typeof item.timestamp === "string" &&
    item.timestamp.length > 0 &&
    Array.isArray(item.labels) &&
    item.labels.every((label) => typeof label === "string")
  );
}

export function dedupeItems(items: GithubIssueItem[]): GithubIssueItem[] {
  const seen = new Set<string>();
  const deduped: GithubIssueItem[] = [];

  for (const item of items) {
    if (seen.has(item.source_id)) {
      continue;
    }
    seen.add(item.source_id);
    deduped.push(item);
  }

  return deduped;
}

