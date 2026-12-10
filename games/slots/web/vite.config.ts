// Vite 8（Rolldown）＋ Vitest 5 設定。版本見 docs/references.md §2。
import { defineConfig } from 'vitest/config';

// 本機的伺服器：make dev GAME=slots（MR_TEST_MODE=1，伺服器綁 127.0.0.1:8080，和搶記憶體相同）
const backend = 'http://127.0.0.1:8080';

export default defineConfig({
  // 資產路徑相對於頁面：部署在 /slots/ 底下時，./assets/… 才會留在前綴裡。
  base: './',
  build: { target: 'es2022' },
  server: { proxy: { '/v1': { target: backend, ws: true } } },
  test: {
    include: ['src/**/*.test.ts'],
    environment: 'node',
    // 樣式的數字（44 px、每款主題的變數）由測試讀 ?raw 檢查；Vitest 預設把 CSS 換成空字串，這裡只放行 ui 底下的樣式
    css: { include: [/src\/ui\/.*\.css/] },
  },
});
