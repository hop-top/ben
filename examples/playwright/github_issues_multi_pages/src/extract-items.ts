import type { Page } from "playwright";
import { dedupeItems, type GithubIssueItem } from "./schema.ts";

const ISSUE_PATH_PATTERN = /\/(issues|pull)\/(\d+)(?:[/?#].*)?$/i;

export async function waitForIssueRows(page: Page): Promise<void> {
  await page.waitForFunction(
    (patternSource) => {
      const pattern = new RegExp(patternSource, "i");
      return Array.from(document.querySelectorAll<HTMLAnchorElement>('a[href]')).some((anchor) => {
        const href = anchor.getAttribute("href") ?? "";
        return pattern.test(href);
      });
    },
    ISSUE_PATH_PATTERN.source,
    { timeout: 10_000 },
  );
}

export async function extractGithubIssueItems(page: Page): Promise<GithubIssueItem[]> {
  const items = await page.evaluate((patternSource) => {
    const issuePattern = new RegExp(patternSource, "i");
    const statePattern = /\b(?:Status:\s*)?(Open|Closed|Draft|Merged)\b/i;

    const normalizeText = (value: string | null | undefined): string =>
      (value ?? "").replace(/\s+/g, " ").trim();

    const absoluteUrl = (href: string | null): string => {
      if (!href) {
        return "";
      }
      try {
        return new URL(href, document.baseURI).toString();
      } catch {
        return href;
      }
    };

    const parseIssueUrl = (href: string | null): { url: string; id: string } | null => {
      const url = absoluteUrl(href);
      const match = url.match(issuePattern);
      if (!match) {
        return null;
      }
      return { url, id: match[2] ?? "" };
    };

    const isIssueLink = (anchor: HTMLAnchorElement): boolean =>
      parseIssueUrl(anchor.getAttribute("href")) !== null && normalizeText(anchor.textContent).length > 0;

    const queryAllAnchors = (root: ParentNode): HTMLAnchorElement[] =>
      Array.from(root.querySelectorAll<HTMLAnchorElement>('a[href]'));

    const findContainer = (anchor: HTMLAnchorElement): HTMLElement => {
      let current = anchor.parentElement;
      let best: HTMLElement | null = null;

      while (current && current !== document.body) {
        const issueLinks = queryAllAnchors(current).filter(isIssueLink);
        const content = normalizeText(current.textContent);
        const timeNodes = current.querySelectorAll("relative-time,time,[datetime]").length;
        const hasMetadata = timeNodes > 0 || statePattern.test(content) || /opened\b/i.test(content);

        if (issueLinks.length === 1 && hasMetadata) {
          best = current;
        }

        if (issueLinks.length > 1 && best) {
          break;
        }

        current = current.parentElement;
      }

      return best ?? anchor;
    };

    const parseAuthor = (root: ParentNode): string => {
      for (const anchor of queryAllAnchors(root)) {
        const href = absoluteUrl(anchor.getAttribute("href"));

        try {
          const url = new URL(href);
          const query = decodeURIComponent(url.searchParams.get("q") ?? "");
          const queryMatch = query.match(/(?:^|\s)author:(\"[^\"]+\"|[^\s]+)/i);
          if (queryMatch?.[1]) {
            return queryMatch[1].replace(/^"|"$/g, "");
          }

          const pathMatch = url.pathname.match(/^\/([^/]+)$/);
          if (pathMatch?.[1] && pathMatch[1] !== "issues" && pathMatch[1] !== "pulls") {
            return decodeURIComponent(pathMatch[1]);
          }
        } catch {
          continue;
        }
      }

      const content = normalizeText((root as HTMLElement).textContent);
      const contentMatch = content.match(/·\s*([A-Za-z0-9-]+)\s+opened\b/i);
      return contentMatch?.[1] ?? "";
    };

    const parseState = (root: ParentNode): string => {
      const content = normalizeText((root as HTMLElement).textContent);
      const contentMatch = content.match(statePattern);
      if (contentMatch?.[1]) {
        const state = contentMatch[1].toLowerCase();
        return `${state[0]?.toUpperCase() ?? ""}${state.slice(1)}`;
      }

      for (const element of Array.from(root.querySelectorAll<HTMLElement>("*"))) {
        const exactText = normalizeText(element.textContent);
        if (/^(Open|Closed|Draft|Merged)$/i.test(exactText)) {
          const state = exactText.toLowerCase();
          return `${state[0]?.toUpperCase() ?? ""}${state.slice(1)}`;
        }
      }

      return "";
    };

    const parseTimestamp = (root: ParentNode): string => {
      const timeNode = root.querySelector<HTMLElement>("relative-time,time,[datetime]");
      if (timeNode) {
        return (
          timeNode.getAttribute("datetime") ??
          timeNode.getAttribute("title") ??
          normalizeText(timeNode.textContent).replace(/^on\s+/i, "")
        );
      }

      const content = normalizeText((root as HTMLElement).textContent);
      const match = content.match(/\bopened\s+(?:on\s+)?(.+)$/i);
      return match?.[1] ?? "";
    };

    const parseLabel = (anchor: HTMLAnchorElement): string => {
      const href = absoluteUrl(anchor.getAttribute("href"));

      try {
        const url = new URL(href);
        const query = decodeURIComponent(url.searchParams.get("q") ?? "");
        const queryMatch = query.match(/(?:^|\s)label:(\"[^\"]+\"|[^\s]+)/i);
        if (queryMatch?.[1]) {
          return queryMatch[1].replace(/^"|"$/g, "");
        }

        const pathMatch = url.pathname.match(/\/labels\/([^/]+)$/i);
        if (pathMatch?.[1]) {
          return decodeURIComponent(pathMatch[1]);
        }
      } catch {
        return normalizeText(anchor.textContent);
      }

      return normalizeText(anchor.textContent);
    };

    const parseLabels = (root: ParentNode): string[] => {
      const labels = queryAllAnchors(root)
        .map((anchor) => {
          const href = absoluteUrl(anchor.getAttribute("href"));
          const decodedHref = decodeURIComponent(href);
          const isLabelLink = /\/labels\//i.test(decodedHref) || /(?:^|\W)label:/i.test(decodedHref);
          return isLabelLink ? parseLabel(anchor) : "";
        })
        .filter(Boolean);

      return Array.from(new Set(labels));
    };

    const candidateLinks = queryAllAnchors(document).filter(isIssueLink);
    const seenUrls = new Set<string>();

    return candidateLinks
      .map((anchor) => {
        const parsed = parseIssueUrl(anchor.getAttribute("href"));
        if (!parsed || seenUrls.has(parsed.url)) {
          return null;
        }
        seenUrls.add(parsed.url);

        const container = findContainer(anchor);
        const item = {
          source_id: parsed.id,
          title: normalizeText(anchor.textContent),
          url: parsed.url,
          author: parseAuthor(container),
          state: parseState(container),
          timestamp: parseTimestamp(container),
          labels: parseLabels(container),
        };

        if (!item.source_id || !item.title || !item.url) {
          return null;
        }

        return item;
      })
      .filter((item): item is GithubIssueItem => item !== null);
  }, ISSUE_PATH_PATTERN.source);

  return dedupeItems(items);
}
