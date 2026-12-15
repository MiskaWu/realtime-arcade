// GM 主控台頁面的 L4（docs/acceptance/g-gm-console-e2e.md）：每個測試自己起 bin/gm-server（specs/gm.ts），不用 webServer。
// 執行前要先有 bin/gm-server（make l4-platform-gm 會建）。截圖由 playwright.shots.config.ts 另外跑，不屬於 L4。
import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './specs',
  testIgnore: /shots\.spec\.ts/,
  timeout: 30_000,
  expect: { timeout: 5_000 },
  fullyParallel: true,
  workers: 2,
  retries: 0,
  reporter: [['list'], ['html', { open: 'never' }]],
  use: { trace: 'retain-on-failure', locale: 'zh-TW', timezoneId: 'Asia/Taipei' },
  projects: [
    {
      name: 'chromium',
      use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 } },
    },
  ],
});
