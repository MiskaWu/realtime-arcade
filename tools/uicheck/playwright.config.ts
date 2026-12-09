// uicheck 自己的 L4 自測：在真的 Chromium 裡用 setContent 擺出各種版面，確認每條規則抓得到、乾淨的版面不誤報。不起伺服器。
import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './e2e',
  timeout: 30_000,
  fullyParallel: true,
  workers: 2,
  retries: 0,
  reporter: [['list']],
  use: { trace: 'retain-on-failure' },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
});
