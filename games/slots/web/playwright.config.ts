// L4 Playwright（docs/verification.md）：起 bin/server（測試模式、記憶體帳本、固定伺服器種子）並提供 games/slots/web/dist-test。
// 執行前要先有 bin/server 與 `VITE_TEST_HOOK=1 pnpm build --outDir dist-test`（make verify-l4 會做）。
import { defineConfig, devices } from '@playwright/test';

// tsconfig 沒有 Node 型別，只宣告用到的環境變數。PORT_OFFSET 由 Makefile 匯出，同時跑多份 L4（多個 worktree）時各給不同位移。
declare const process: { env: { PORT_OFFSET?: string } };
// 基準和搶記憶體的 18080／19080 錯開（兩款的 L4 在同一次 make verify-l4 依序跑，同時跑多份時靠 PORT_OFFSET）。
const OFFSET = Number(process.env.PORT_OFFSET ?? '0');
const PORT = 18280 + OFFSET;
/** 預備站設定（MR_STAGE=next）的第二個伺服器：只開預備環境的款式（目前是第三款）由它載入，e2e/staging 底下的測試打它。基準照搶記憶體 18080／19080 的分法。 */
const STAGING_PORT = 19280 + OFFSET;
/** repo 根目錄（webServer 的 cwd）。 */
const repoRoot = decodeURIComponent(new URL('../../..', import.meta.url).pathname);

/**
 * 固定的伺服器種子（MR_TEST_SERVER_SEED）：只有 MR_TEST_MODE=1、綁本機時伺服器才收（config.loadTestSeed）。
 * 配上網址帶的固定玩家種子（e2e/helpers.ts 的 TEST_CLIENT_SEED），每一局的結果事先就算得出來。
 */
const TEST_SERVER_SEED = '5e'.repeat(32);

/** 一個測試用的伺服器；stage 是部署環境（沒設時伺服器當成 prod）。 */
const server = (port: number, stage: 'prod' | 'next') => ({
  command: './bin/server',
  cwd: repoRoot,
  url: `http://127.0.0.1:${String(port)}/healthz`,
  reuseExistingServer: false,
  timeout: 30_000,
  stdout: 'pipe' as const,
  env: {
    MR_ADDR: `127.0.0.1:${String(port)}`,
    MR_STAGE: stage,
    MR_WEB_DIR: 'games/slots/web/dist-test',
    MR_TEST_MODE: '1',
    MR_TEST_SERVER_SEED: TEST_SERVER_SEED,
  },
});

const STAGING = /staging\//;
const stagingURL = `http://127.0.0.1:${String(STAGING_PORT)}`;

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
      testIgnore: STAGING,
      use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 720 } },
    },
    // 手機橫放（game-rules §12 的主要尺寸）
    {
      name: 'pixel-landscape',
      testIgnore: STAGING,
      use: { ...devices['Pixel 7 landscape'], browserName: 'chromium' },
    },
    // 預備站設定：只開預備環境的款式。多一個直拿，追加流程播放中的版面（L-1601）在直拿出過錯。
    {
      name: 'staging-desktop',
      testMatch: STAGING,
      use: {
        ...devices['Desktop Chrome'],
        viewport: { width: 1280, height: 720 },
        baseURL: stagingURL,
      },
    },
    {
      name: 'staging-landscape',
      testMatch: STAGING,
      use: { ...devices['Pixel 7 landscape'], browserName: 'chromium', baseURL: stagingURL },
    },
    {
      name: 'staging-portrait',
      testMatch: STAGING,
      use: { ...devices['Pixel 7'], browserName: 'chromium', baseURL: stagingURL },
    },
  ],
  webServer: [server(PORT, 'prod'), server(STAGING_PORT, 'next')],
});
