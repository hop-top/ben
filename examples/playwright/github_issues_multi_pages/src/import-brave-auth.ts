import { execFileSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

const currentFilePath = fileURLToPath(import.meta.url);
const currentDir = path.dirname(currentFilePath);
const exampleDir = path.resolve(currentDir, "..");

const BRAVE_ROOT = path.join(
  os.homedir(),
  "Library",
  "Application Support",
  "BraveSoftware",
  "Brave-Browser",
);

const KEYCHAIN_SERVICE = "Brave Safe Storage";
const KEYCHAIN_ACCOUNT = "Brave";
const CHROME_EPOCH_OFFSET_SECONDS = 11644473600;
const AES_IV = Buffer.alloc(16, " ");

interface ImportOptions {
  profile?: string;
  host: string;
  outputPath: string;
}

interface ChromeCookieRow {
  host_key: string;
  name: string;
  value: string;
  path: string;
  expires_utc: number;
  is_secure: number;
  is_httponly: number;
  samesite: number | null;
  encrypted_value: string;
}

interface PlaywrightCookie {
  name: string;
  value: string;
  url?: string;
  domain?: string;
  path?: string;
  expires?: number;
  httpOnly?: boolean;
  secure?: boolean;
  sameSite?: "Strict" | "Lax" | "None";
}

function parseArgs(argv: string[]): ImportOptions {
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

  return {
    profile: values.get("--profile"),
    host: values.get("--host") ?? "github.com",
    outputPath: path.resolve(exampleDir, values.get("--output") ?? "auth/storageState.json"),
  };
}

async function detectBraveProfile(explicitProfile?: string): Promise<string> {
  if (explicitProfile) {
    return explicitProfile;
  }

  const localStatePath = path.join(BRAVE_ROOT, "Local State");
  const raw = await fs.readFile(localStatePath, "utf8");
  const parsed = JSON.parse(raw) as {
    profile?: {
      last_active_profiles?: string[];
      last_used?: string;
    };
  };

  return (
    parsed.profile?.last_active_profiles?.[0] ??
    parsed.profile?.last_used ??
    "Default"
  );
}

function buildCookieDbPath(profile: string): string {
  return path.join(BRAVE_ROOT, profile, "Cookies");
}

function getKeychainSecret(): string {
  const attempts = [
    ["find-generic-password", "-w", "-a", KEYCHAIN_ACCOUNT],
    ["find-generic-password", "-w", "-s", KEYCHAIN_SERVICE],
  ] as const;

  for (const args of attempts) {
    try {
      return execFileSync("security", [...args], { encoding: "utf8" }).trim();
    } catch {
      continue;
    }
  }

  throw new Error(`Unable to read ${KEYCHAIN_SERVICE} from the macOS keychain`);
}

function deriveChromeCookieKey(secret: string): Buffer {
  return crypto.pbkdf2Sync(secret, "saltysalt", 1003, 16, "sha1");
}

async function queryChromeCookies(dbPath: string, host: string): Promise<ChromeCookieRow[]> {
  const tempDbPath = path.join(
    os.tmpdir(),
    `brave-cookies-${process.pid}-${Date.now()}-${Math.random().toString(16).slice(2)}.sqlite`,
  );
  await fs.copyFile(dbPath, tempDbPath);

  try {
    const escapedHost = host.replace(/'/g, "''");
    const sql = [
      "SELECT",
      "  host_key,",
      "  name,",
      "  value,",
      "  path,",
      "  expires_utc,",
      "  is_secure,",
      "  is_httponly,",
      "  samesite,",
      "  hex(encrypted_value) AS encrypted_value",
      "FROM cookies",
      `WHERE host_key = '${escapedHost}' OR host_key = '.${escapedHost}'`,
      "ORDER BY host_key, name",
    ].join(" ");

    const raw = execFileSync("sqlite3", ["-json", tempDbPath, sql], { encoding: "utf8" });
    return raw.trim() === "" ? [] : (JSON.parse(raw) as ChromeCookieRow[]);
  } finally {
    await fs.rm(tempDbPath, { force: true });
  }
}

function decryptCookieValue(row: ChromeCookieRow, key: Buffer): string {
  if (row.value) {
    return row.value;
  }

  if (!row.encrypted_value) {
    return "";
  }

  const encrypted = Buffer.from(row.encrypted_value, "hex");
  if (encrypted.length === 0) {
    return "";
  }

  const version = encrypted.subarray(0, 3).toString("utf8");
  if (version !== "v10" && version !== "v11") {
    return encrypted.toString("utf8");
  }

  const decipher = crypto.createDecipheriv("aes-128-cbc", key, AES_IV);
  const decrypted = Buffer.concat([
    decipher.update(encrypted.subarray(3)),
    decipher.final(),
  ]);

  const paddingLength = decrypted[decrypted.length - 1] ?? 0;
  const unpadded =
    paddingLength > 0 && paddingLength <= AES_IV.length
      ? decrypted.subarray(0, decrypted.length - paddingLength)
      : decrypted;

  const stripped =
    unpadded.length > 32 && /^[\x20-\x7E\t\r\n]*$/.test(unpadded.subarray(32).toString("utf8"))
      ? unpadded.subarray(32)
      : unpadded;

  return stripped.toString("utf8");
}

function chromeExpiryToUnixSeconds(expiresUtc: number): number {
  if (!Number.isFinite(expiresUtc) || expiresUtc <= 0) {
    return -1;
  }

  const unixSeconds = Math.floor(expiresUtc / 1_000_000 - CHROME_EPOCH_OFFSET_SECONDS);
  return unixSeconds > 0 ? unixSeconds : -1;
}

function mapSameSite(value: number | null): "Strict" | "Lax" | "None" | undefined {
  switch (value) {
    case 0:
      return "None";
    case 1:
      return "Lax";
    case 2:
      return "Strict";
    default:
      return undefined;
  }
}

function toPlaywrightCookie(row: ChromeCookieRow, value: string): PlaywrightCookie {
  const baseCookie = {
    name: row.name,
    value,
    expires: chromeExpiryToUnixSeconds(row.expires_utc),
    httpOnly: row.is_httponly === 1,
    secure: row.is_secure === 1,
    sameSite: mapSameSite(row.samesite),
  };

  if (!row.host_key.startsWith(".")) {
    const scheme = row.is_secure === 1 ? "https" : "http";
    return {
      ...baseCookie,
      url: `${scheme}://${row.host_key}${row.path || "/"}`,
    };
  }

  return {
    ...baseCookie,
    domain: row.host_key,
    path: row.path || "/",
  };
}

async function verifyGithubAuth(storageStatePath: string): Promise<string> {
  const browser = await chromium.launch({ headless: true });

  try {
    const context = await browser.newContext({ storageState: storageStatePath });
    const page = await context.newPage();

    await page.goto("https://github.com/settings/profile", { waitUntil: "domcontentloaded" });

    if (page.url().includes("/login")) {
      throw new Error("Imported Brave cookies did not authenticate GitHub. Refresh the browser session and retry.");
    }

    const username = await page.evaluate(() => {
      const meta = document.querySelector('meta[name="user-login"]');
      return meta?.getAttribute("content") ?? "";
    });

    await context.storageState({ path: storageStatePath });
    await context.close();

    return username;
  } finally {
    await browser.close();
  }
}

async function main(): Promise<void> {
  const options = parseArgs(process.argv.slice(2));
  const profile = await detectBraveProfile(options.profile);
  const dbPath = buildCookieDbPath(profile);

  try {
    await fs.access(dbPath);
  } catch {
    throw new Error(`Brave cookie database not found at ${dbPath}`);
  }

  const rows = await queryChromeCookies(dbPath, options.host);
  if (rows.length === 0) {
    throw new Error(`No Brave cookies found for ${options.host} in profile ${profile}`);
  }

  const key = deriveChromeCookieKey(getKeychainSecret());
  const cookies = rows
    .map((row) => {
      const value = decryptCookieValue(row, key);
      return value === "" ? null : toPlaywrightCookie(row, value);
    })
    .filter((cookie): cookie is PlaywrightCookie => cookie !== null);

  if (cookies.length === 0) {
    throw new Error(`Unable to decrypt any Brave cookies for ${options.host} in profile ${profile}`);
  }

  await fs.mkdir(path.dirname(options.outputPath), { recursive: true });

  const browser = await chromium.launch({ headless: true });
  try {
    const context = await browser.newContext();
    await context.addCookies(cookies);
    await context.storageState({ path: options.outputPath });
    await context.close();
  } finally {
    await browser.close();
  }

  const username = await verifyGithubAuth(options.outputPath);
  process.stdout.write(
    [
      `Imported ${cookies.length} Brave cookies from profile ${profile}`,
      `wrote ${options.outputPath}`,
      username ? `verified GitHub auth for ${username}` : "verified GitHub auth",
    ].join("; ") + "\n",
  );
}

if (process.argv[1] && path.resolve(process.argv[1]) === currentFilePath) {
  main().catch((error: unknown) => {
    const message = error instanceof Error ? error.message : String(error);
    process.stderr.write(`${message}\n`);
    process.exitCode = 1;
  });
}
