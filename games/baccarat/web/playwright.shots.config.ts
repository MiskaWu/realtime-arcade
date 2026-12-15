// 驗算面板的截圖（e2e/shots.spec.ts），不屬於 L4：伺服器與建置和 L4 相同（先跑過 make l4-e2e-baccarat 或自己建 dist-test）。
// pnpm exec playwright test -c playwright.shots.config.ts；存到 test-results/shots/。各尺寸互不相干，並行跑。
import { defineConfig, devices } from '@playwright/test';
import base from './playwright.config';

export default defineConfig({
  ...base,
  workers: 5,
  reporter: 'list',
  projects: [
    { name: 'shots', use: { ...devices['Desktop Chrome'] }, testMatch: /shots\.spec\.ts/ },
  ],
});
