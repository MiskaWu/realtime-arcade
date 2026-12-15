// L4 Playwright（docs/verification.md）：起 bin/server（測試模式、記憶體帳本、固定伺服器種子）並提供 games/slots/web/dist-test。
// 執行前要先有 bin/server 與 `VITE_TEST_HOOK=1 pnpm build --outDir dist-test`（make verify-l4 會做）。
import { defineConfig, devices } from '@playwright/test';

// tsconfig 沒有 Node 型別，只宣告用到的環境變數。PORT_OFFSET 由 Makefile 匯出，同時跑多份 L4（多個 worktree）時各給不同位移。
declare const process: { env: { PORT_OFFSET?: string } };
// 基準和搶記憶體的 18080／19080 錯開（兩款的 L4 在同一次 make verify-l4 依序跑，同時跑多份時靠 PORT_OFFSET）。
const PORT = 18280 + Number(process.env.PORT_OFFSET ?? '0');
/** repo 根目錄（webServer 的 cwd）。 */
const repoRoot = decodeURIComponent(new URL('../../..', import.meta.url).pathname);

/**
 * 固定的伺服器種子（MR_TEST_SERVER_SEED）：只有 MR_TEST_MODE=1、綁本機時伺服器才收（config.loadTestSeed）。
 * 配上網址帶的固定玩家種子（e2e/helpers.ts 的 TEST_CLIENT_SEED），每一局的結果事先就算得出來。
 */
const TEST_SERVER_SEED = '5e'.repeat(32);

export default defineConfig({
  testDir: './e2e',
  timeout: 60_000,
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
    },
    // 手機橫放（game-rules §12 的主要尺寸）
    { name: 'pixel-landscape', use: { ...devices['Pixel 7 landscape'], browserName: 'chromium' } },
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
      MR_WEB_DIR: 'games/slots/web/dist-test',
      MR_TEST_MODE: '1',
      MR_TEST_SERVER_SEED: TEST_SERVER_SEED,
    },
  },
});
