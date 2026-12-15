// README 與驗收條件 O10 的截圖（make gm-shots）：寫進 platform/gm/screens/，不屬於 L4。
import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './specs',
  testMatch: /shots\.spec\.ts/,
  timeout: 120_000,
  workers: 1,
  retries: 0,
  reporter: [['list']],
  use: { locale: 'zh-TW', timezoneId: 'Asia/Taipei' },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
});
