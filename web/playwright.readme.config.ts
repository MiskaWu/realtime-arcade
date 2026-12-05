// README 截圖專用（make readme-shots）：沿用 L4 的伺服器與建置，只跑 e2e/readme-shots.spec.ts。
import { defineConfig, devices } from '@playwright/test';
import base from './playwright.config';

export default defineConfig({
  ...base,
  reporter: [['list']],
  projects: [
    {
      name: 'readme',
      testMatch: /readme-shots\.spec\.ts/,
      use: { ...devices['Desktop Chrome'], viewport: { width: 1600, height: 900 } },
    },
  ],
});
