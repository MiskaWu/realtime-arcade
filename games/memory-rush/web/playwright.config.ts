// L4 Playwright（docs/verification.md）：起 bin/server（測試模式、記憶體儲存）並提供 games/memory-rush/web/dist-test。
// 執行前要先有 bin/server 與 `VITE_TEST_HOOK=1 pnpm build --outDir dist-test`（make verify-l4 會做）。
// prefix 專案另外經過剝前綴代理（cmd/stripprefix，模擬部署時 edge-caddy 的 handle_path /memory-rush/*），頁面在 /memory-rush/ 底下。
import { defineConfig, devices } from '@playwright/test';

// tsconfig 沒有 Node 型別，只宣告用到的環境變數。PORT_OFFSET 由 Makefile 匯出，同時跑多份 L4（多個 worktree）時各給不同位移。
declare const process: { env: { PORT_OFFSET?: string } };
const PORT = 18080 + Number(process.env.PORT_OFFSET ?? '0');
/** 剝前綴代理的埠；前綴和部署相同（protocol.md §4「網址的基準」）。 */
const PREFIX_PORT = 19080 + Number(process.env.PORT_OFFSET ?? '0');
const PREFIX = '/memory-rush';
/** repo 根目錄（webServer 的 cwd）。 */
const repoRoot = decodeURIComponent(new URL('../../..', import.meta.url).pathname);
const desktop = { ...devices['Desktop Chrome'], viewport: { width: 1600, height: 900 } };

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
      use: desktop,
      // README 截圖由 playwright.readme.config.ts 另外跑，不屬於 L4
      testIgnore: [/mobile\.spec\.ts/, /readme-shots\.spec\.ts/, /prefix\.spec\.ts/],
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
    {
      name: 'prefix',
      use: { ...desktop, baseURL: `http://127.0.0.1:${String(PREFIX_PORT)}${PREFIX}/` },
      testMatch: /prefix\.spec\.ts/,
    },
  ],
  webServer: [
    {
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
        // 四個瀏覽器都從本機連，是同一個來源（protocol.md §5 每來源上限 4 條）；換線重連時新舊連線會短暫重疊
        MR_CONN_PER_SOURCE: '64',
        // 空值 = 記憶體儲存；Makefile 預設會 export 一個 Postgres 位址，這裡要清掉
        MR_DATABASE_URL: '',
      },
    },
    {
      // 檢查網址經過代理打到伺服器的 /healthz：上游起來之後才算就緒。
      command: `go run ./games/memory-rush/cmd/stripprefix -listen 127.0.0.1:${String(PREFIX_PORT)} -upstream http://127.0.0.1:${String(PORT)} -prefix ${PREFIX}`,
      cwd: repoRoot,
      url: `http://127.0.0.1:${String(PREFIX_PORT)}${PREFIX}/healthz`,
      reuseExistingServer: false,
      timeout: 60_000,
      stdout: 'pipe',
    },
  ],
});
