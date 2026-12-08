// 首次載入 JS 的 gzip 大小預算（frontend.md §8【強制：L0】）。
// 首次載入 = index.html 直接載入的 module script 加上 modulepreload 的分塊；以 gzip -9 計。資產路徑要相對於頁面（以 / 開頭直接失敗）。
// 用法：pnpm exec node scripts/check-bundle-size.mjs <dist 目錄> [--json]
//   不帶 --json：超過預算的 110% 就結束碼 1。
//   帶 --json：只印量測結果（scripts/bench-report.sh 寫進 games/<id>/perf/results 用），不判預算。
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { gzipSync } from 'node:zlib';

// 2026-12-05 第一次量測 232,313 位元組（pixi 165 KB、app 45 KB、protobuf 22 KB），取整為預算；超過 10% 失敗（frontend.md §8）。
const BUDGET_BYTES = 240_000;
const TOLERANCE = 1.1;

const [dist, flag] = process.argv.slice(2);
if (dist === undefined) {
  console.error('用法：check-bundle-size.mjs <dist 目錄> [--json]');
  process.exit(2);
}

const html = readFileSync(join(dist, 'index.html'), 'utf8');
// 資產一律相對於頁面：每款遊戲掛在 /<遊戲 id>/ 底下，以 / 開頭的路徑會打到網站根目錄
// （protocol.md §4「網址的基準」；vite 的 base 要設 './'）。
const rooted = [...html.matchAll(/(?:src|href)="\/(?!\/)[^"]*"/g)].map((m) => m[0]);
if (rooted.length > 0) {
  console.error(
    `${dist}/index.html 有以 / 開頭的資產路徑：${rooted.join('、')}。掛在 /<遊戲 id>/ 底下會打到網站根目錄，vite 的 base 要設 './'`,
  );
  process.exit(1);
}
const files = new Set();
for (const m of html.matchAll(/<script[^>]*type="module"[^>]*src="\.\/([^"]+\.js)"/g)) files.add(m[1]);
for (const m of html.matchAll(/<link[^>]*rel="modulepreload"[^>]*href="\.\/([^"]+\.js)"/g)) files.add(m[1]);
if (files.size === 0) {
  console.error(`${dist}/index.html 找不到任何 module script`);
  process.exit(1);
}

const chunks = [...files].sort().map((f) => {
  const raw = readFileSync(join(dist, f));
  return { file: f, raw: raw.length, gzip: gzipSync(raw, { level: 9 }).length };
});
const total = chunks.reduce((n, c) => n + c.gzip, 0);

if (flag === '--json') {
  console.log(JSON.stringify({ initial_js_gzip_bytes: total, chunks }));
  process.exit(0);
}

for (const c of chunks) console.log(`${c.file}\t${c.raw} B\tgzip ${c.gzip} B`);
const limit = Math.floor(BUDGET_BYTES * TOLERANCE);
if (BUDGET_BYTES <= 0) {
  console.error(`首次載入 JS gzip ${total} B；預算還沒設定（BUDGET_BYTES）`);
  process.exit(1);
}
if (total > limit) {
  console.error(`首次載入 JS gzip ${total} B，超過預算 ${BUDGET_BYTES} B 的 110%（${limit} B）`);
  process.exit(1);
}
console.log(`首次載入 JS gzip ${total} B（預算 ${BUDGET_BYTES} B，上限 ${limit} B）`);
