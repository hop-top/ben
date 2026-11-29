# GitHub auth state

Live mode expects a local Playwright storage state file at:

```text
auth/storageState.json
```

This file is intentionally gitignored and should never be committed.

## Recommended way for Brave

If your active GitHub session already lives in Brave, import it directly:

```sh
npm run auth:brave
```

The helper:

1. reads the active Brave profile from `Local State`
2. decrypts GitHub cookies from the Brave cookie database
3. writes `auth/storageState.json`
4. verifies the result against `https://github.com/settings/profile`

Optional flags:

```sh
npm run auth:brave -- --profile "Default"
npm run auth:brave -- --host github.com --output auth/storageState.json
```

## Manual fallback

Use a short local Playwright script or the Playwright codegen flow to:

1. open GitHub in a headed browser
2. log in with your own account
3. save storage state to `auth/storageState.json`

Example snippet:

```ts
import { chromium } from "playwright";

const browser = await chromium.launch({ headless: false });
const context = await browser.newContext();
const page = await context.newPage();

await page.goto("https://github.com/login");
// complete login manually
await context.storageState({ path: "auth/storageState.json" });
await browser.close();
```

## Notes

- Refresh the file if GitHub logs you out.
- Do not use this file outside your own machine.
- The fixture benchmark mode does not need auth at all.
