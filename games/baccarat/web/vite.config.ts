// Vite 8（Rolldown）＋ Vitest 5 設定。版本見 docs/references.md §2。
import { defineConfig } from 'vitest/config';

const backend = 'http://127.0.0.1:8080';

export default defineConfig({
  // 資產路徑相對於頁面：部署在 /baccarat/ 底下時，./assets/… 才會留在前綴裡。
  // 開發伺服器把相對的 base 當成 /，下面的代理照舊可用。
  base: './',
  build: {
    target: 'es2022',
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [{ name: 'gen', test: /src[\\/]gen[\\/]|node_modules[\\/].*@bufbuild/ }],
        },
      },
    },
  },
  server: {
    // 開發時 API 與 WebSocket 都代理到本機 Go 伺服器（同源，不改 Host，伺服器的 Origin 檢查才會過）。
    proxy: {
      '/v1': { target: backend, ws: true },
      '/healthz': { target: backend },
    },
    // pnpm workspace 根的 node_modules/.pnpm（依賴實體）。
    fs: { allow: [new URL('../../..', import.meta.url).pathname] },
  },
  test: {
    include: ['src/**/*.test.ts'],
    environment: 'node',
    // 樣式檔在測試裡預設讀成空字串；回大廳的測試要讀 style.css 的原文（觸控目標的尺寸）。
    css: { include: [/src\/ui\/style\.css/] },
  },
});
