// netsim 自己的 L4 自測：在真的 Chromium 裡量頁面看到的延遲。不起任何伺服器：頁面與 WebSocket 的另一端都由測試在行程內假造。
import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './e2e',
  timeout: 60_000,
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [['list']],
  use: { trace: 'retain-on-failure' },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
});
