// L4 Playwright（docs/verification.md）：起 bin/server（測試模式、記憶體裡的積分）並提供 games/baccarat/web/dist-test。
// 執行前要先有 bin/server 與 `VITE_TEST_HOOK=1 pnpm build --outDir dist-test`（make verify-l4 會做）。
// 截圖（e2e/shots.spec.ts）不屬於 L4，另用 playwright.shots.config.ts 跑。
import { defineConfig, devices } from '@playwright/test';

// tsconfig 沒有 Node 型別，只宣告用到的環境變數。PORT_OFFSET 由 Makefile 匯出，同時跑多份 L4（多個 worktree）時各給不同位移。
declare const process: { env: { PORT_OFFSET?: string } };
const OFFSET = Number(process.env.PORT_OFFSET ?? '0');
// 和搶記憶體的 18080／9090 錯開：verify-l4 逐款跑，-j 時也不會撞。
const PORT = 18180 + OFFSET;
/** repo 根目錄（webServer 的 cwd）。 */
const repoRoot = decodeURIComponent(new URL('../../..', import.meta.url).pathname);

export default defineConfig({
  testDir: './e2e',
  // 一局約 21 秒（押注 12 秒、發牌、結果 4 秒）：最壞要等一局結束、再押一局、等到開牌
  timeout: 120_000,
  expect: { timeout: 10_000 },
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
      use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 720 } },
      testIgnore: /shots\.spec\.ts/,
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
      MR_ADMIN_ADDR: `127.0.0.1:${String(9190 + OFFSET)}`,
      MR_WEB_DIR: 'games/baccarat/web/dist-test',
      MR_TEST_MODE: '1',
      // 每個測試都是一位新的訪客，都從本機連（同一個來源）
      MR_GUEST_PER_MIN: '120',
      MR_CONN_PER_SOURCE: '64',
      MR_SEATS_PER_BLOCK: '64', // 同一區塊的座位上限（table.md §1）跟著放寬：每個測試的玩家都從本機連
    },
  },
});
