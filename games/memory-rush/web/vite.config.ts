// Vite 8（Rolldown）＋ Vitest 5 設定。版本見 docs/references.md §2；分塊與目標見 docs/frontend.md §8。
import { defineConfig } from 'vitest/config';

const backend = 'http://127.0.0.1:8080';

export default defineConfig({
  // 資產路徑相對於頁面：部署在 /memory-rush/ 底下時，./assets/… 才會留在前綴裡（protocol.md §4「網址的基準」）。
  // 開發伺服器把相對的 base 當成 /，下面的代理照舊可用。
  base: './',
  build: {
    target: 'es2022',
    // pixi 分塊未壓縮約 580 KB；正式預算由 scripts/check-bundle-size.mjs 以 gzip 量（frontend §8，D2 設定）。
    chunkSizeWarningLimit: 650,
    rolldownOptions: {
      output: {
        // frontend.md §8：pixi、gen（protobuf）、app 分塊。
        codeSplitting: {
          groups: [
            { name: 'pixi', test: /node_modules[\\/].*pixi\.js/ },
            { name: 'gen', test: /src[\\/]gen[\\/]|node_modules[\\/].*@bufbuild/ },
          ],
        },
      },
    },
  },
  server: {
    // 開發時 API、WebSocket 與健康檢查都代理到本機 Go 伺服器（同源，不改 Host，伺服器的 Origin 檢查才會過）。
    proxy: {
      '/v1': { target: backend, ws: true },
      '/healthz': { target: backend },
    },
    // 允許讀整個 repo：本遊戲的 shared/（paths.json、trig.json 與 Go 共用），以及 pnpm workspace 根的 node_modules/.pnpm（依賴實體）。
    // 明寫 fs.allow 時 Vite 不再自動加入 workspace 根，所以直接列 repo 根。
    fs: { allow: [new URL('../../..', import.meta.url).pathname] },
  },
  test: {
    include: ['src/**/*.test.ts'],
    environment: 'node',
  },
});
