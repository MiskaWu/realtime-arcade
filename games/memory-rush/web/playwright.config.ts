// L4 Playwright（docs/verification.md）：起 bin/server（測試模式、記憶體儲存）並提供 games/memory-rush/web/dist-test。
// 執行前要先有 bin/server 與 `VITE_TEST_HOOK=1 pnpm build --outDir dist-test`（make verify-l4 會做）。
import { defineConfig, devices } from '@playwright/test';

// tsconfig 沒有 Node 型別，只宣告用到的環境變數。PORT_OFFSET 由 Makefile 匯出，同時跑多份 L4（多個 worktree）時各給不同位移。
declare const process: { env: { PORT_OFFSET?: string } };
const PORT = 18080 + Number(process.env.PORT_OFFSET ?? '0');
/** repo 根目錄（webServer 的 cwd）。 */
const repoRoot = decodeURIComponent(new URL('../../..', import.meta.url).pathname);

export default defineConfig({
  testDir: './e2e',
  // 整局 1800 tick = 90 秒，加上配對與倒數
  timeout: 150_000,
  expect: { timeout: 10_000, toHaveScreenshot: { maxDiffPixelRatio: 0.01 } },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [['list'], ['html', { open: 'never' }]],
  use: {
    baseURL: `http://127.0.0.1:${String(PORT)}`,
    trace: 'retain-on-failure',
    video: 'retain-on-failure',
  },
  projects: [
    {
      name: 'chromium',
      use: { ...devices['Desktop Chrome'], viewport: { width: 1600, height: 900 } },
      // README 截圖由 playwright.readme.config.ts 另外跑，不屬於 L4
      testIgnore: [/mobile\.spec\.ts/, /readme-shots\.spec\.ts/],
    },
    {
      name: 'iphone-landscape',
      use: { ...devices['iPhone 15 landscape'], browserName: 'chromium' },
      testMatch: /mobile\.spec\.ts/,
    },
    {
      name: 'pixel-landscape',
      use: { ...devices['Pixel 7 landscape'], browserName: 'chromium' },
      testMatch: /mobile\.spec\.ts/,
    },
  ],
  webServer: {
    command: './bin/server',
    cwd: repoRoot,
    url: `http://127.0.0.1:${String(PORT)}/healthz`,
    reuseExistingServer: false,
    timeout: 30_000,
    stdout: 'pipe',
    env: {
      MR_ADDR: `127.0.0.1:${String(PORT)}`,
      MR_ADMIN_ADDR: `127.0.0.1:${String(9090 + Number(process.env.PORT_OFFSET ?? '0'))}`,
      MR_WEB_DIR: 'games/memory-rush/web/dist-test',
      MR_TEST_MODE: '1',
      MR_MATCH_WAIT_MS: '3000',
      // 空值 = 記憶體儲存；Makefile 預設會 export 一個 Postgres 位址，這裡要清掉
      MR_DATABASE_URL: '',
    },
  },
});
