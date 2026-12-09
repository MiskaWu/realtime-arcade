// 單元測試只收 src/**/*.test.ts；e2e/ 是 Playwright 的瀏覽器自測（make l4-tool-netsim）。
import { defineConfig } from 'vitest/config';

export default defineConfig({
  test: { include: ['src/**/*.test.ts'] },
});
