// Vite 8（Rolldown）＋ Vitest 5 設定。版本見 docs/references.md §2。
import { defineConfig } from 'vitest/config';

// 本機的伺服器：SLOTS_DEV=1 SLOTS_ADDR=127.0.0.1:8090 go run ./games/slots/cmd/server
const backend = 'http://127.0.0.1:8090';

export default defineConfig({
  // 資產路徑相對於頁面：部署在 /slots/ 底下時，./assets/… 才會留在前綴裡。
  base: './',
  build: { target: 'es2022' },
  server: { proxy: { '/v1': { target: backend, ws: true } } },
  test: { include: ['src/**/*.test.ts'], environment: 'node' },
});
