import fs from "node:fs";
import path from "node:path";
import { defineConfig } from "playwright";

const storageStatePath = path.resolve("auth", "storageState.json");

export default defineConfig({
  timeout: 30_000,
  use: {
    headless: true,
    baseURL: "https://github.com",
    viewport: { width: 1440, height: 1200 },
    storageState: fs.existsSync(storageStatePath) ? storageStatePath : undefined,
  },
});

