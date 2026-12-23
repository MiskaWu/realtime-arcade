// L6：搶記憶體的手機一局（由 deploy/smoke/l6.sh 呼叫）。
// 用法：pnpm -C games/memory-rush/web exec node <repo>/deploy/smoke/games/memory-rush.mjs <網址> <產物目錄>
// <網址> 是頁面網址，要以 / 結尾（例如 https://<網域>/memory-rush/；l6.sh 會補上），前端以它為服務根解析 v1/…。
// 正式版前端沒有測試鉤子（__MR_TEST__ 只在 VITE_TEST_HOOK=1 的建置裡），所以照真人操作：
// 輸入名稱、按開始配對、點場地開火，直到結算畫面出現；再按「我要驗牌」，要全部吻合。
// 首頁就緒後印出 testhook absent／present：main.ts 在設 data-ready 之前就會掛好鉤子，所以這時沒有就是正式版（l6.sh 判讀）。
// Playwright 由該款前端套件提供（版本鎖在 games/memory-rush/web/package.json），以工作目錄解析，不另裝一份。
import { mkdirSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { watchCsp } from '../csp.mjs';

const require = createRequire(join(process.cwd(), 'package.json'));
const { chromium, devices } = require('@playwright/test');

const [base, outDir] = process.argv.slice(2);
if (!base || !outDir) {
  console.error('用法：memory-rush.mjs <網址> <產物目錄>');
  process.exit(2);
}
const noticePending = process.env.L6_NOTICE_PENDING === '1';
const ROUND_TIMEOUT_MS = 150_000; // 一局 90 秒，加上配對、倒數與結算延遲
mkdirSync(outDir, { recursive: true });

// 橫向手機（frontend §10 只支援橫向）；裝置描述的預設瀏覽器是 webkit，這裡統一用 chromium，與 L4 相同。
const { defaultBrowserType: _ignored, ...phone } = devices['iPhone 15 landscape'];
const log = (msg) => console.log(`[L6 memory-rush] ${msg}`);

const browser = await chromium.launch();
const context = await browser.newContext({
  ...phone,
  recordVideo: { dir: outDir, size: phone.viewport },
});
const page = await context.newPage();
const reportCsp = await watchCsp(page); // 內容安全政策的違規（#114 P-06），一局結束後印給 l6.sh
const errors = [];
page.on('pageerror', (e) => errors.push(String(e)));

let ok = false;
try {
  await page.goto(base);
  await page.waitForSelector('body[data-ready="1"]', { timeout: 30_000 });
  log('首頁就緒');
  const hook = await page.evaluate(() => typeof window.__MR_TEST__);
  console.log(hook === 'undefined' ? 'testhook absent' : 'testhook present');
  if (!noticePending) {
    // 聲明在大廳、遊戲中的膠囊、結算、驗牌各有一份，用同一個測試標記（後三份這時藏著）：只看大廳裡那一份。
    // 只有大廳裡真的沒有才印 missing；有兩份以上或其他錯誤照實失敗，不吞成「沒有」（lessons L-922）。
    const notice = page.locator('.lobby').getByTestId('points-only-notice');
    const count = await notice.count();
    if (count > 1) throw new Error(`大廳裡有 ${count} 份純積分聲明，應該只有一份`);
    if (count === 0) console.log('notice missing');
    else console.log((await notice.isVisible()) ? 'notice ok' : 'notice hidden');
  }
  await page.screenshot({ path: join(outDir, '1-lobby.png') });

  await page.getByTestId('name').fill('L6');
  await page.getByTestId('start').tap();
  log('已按開始配對');

  const vp = page.viewportSize();
  if (vp === null) throw new Error('沒有視窗尺寸');
  const result = page.getByTestId('result');
  const deadline = Date.now() + ROUND_TIMEOUT_MS;
  let shots = 0;
  let shotTaken = false;
  while (!(await result.isVisible())) {
    if (Date.now() > deadline) throw new Error(`${ROUND_TIMEOUT_MS / 1000} 秒內沒有看到結算畫面`);
    const bet = page.locator('[data-bet="1"]');
    if (await bet.isVisible()) {
      if ((await bet.getAttribute('aria-pressed')) !== 'true') await bet.tap();
      // 觸控按下即開火（frontend §10）：點場地中間偏上、避開下方的押注列
      await page.touchscreen.tap(vp.width * (0.25 + Math.random() * 0.5), vp.height * (0.2 + Math.random() * 0.3));
      shots += 1;
      if (!shotTaken && shots === 20) {
        await page.screenshot({ path: join(outDir, '2-playing.png') });
        shotTaken = true;
      }
    }
    await page.waitForTimeout(400);
  }
  log(`看到結算畫面（點了 ${shots} 次）`);
  await page.screenshot({ path: join(outDir, '3-result.png') });

  await page.getByTestId('verify').tap();
  const overall = page.getByTestId('verify-overall');
  await overall.waitFor({ state: 'visible', timeout: 20_000 });
  await page.waitForFunction(
    () => /項(吻合|不符)/.test(document.querySelector('[data-testid="verify-overall"]')?.textContent ?? ''),
    undefined,
    { timeout: 20_000 },
  );
  const text = (await overall.textContent()) ?? '';
  await page.screenshot({ path: join(outDir, '4-verify.png') });
  if (!/全部 \d+ 項吻合/.test(text)) throw new Error(`驗牌沒有全部吻合：${text}`);
  log(`驗牌：${text}`);
  if (shots === 0) throw new Error('整局都沒有出現押注按鈕，沒點到場地');
  if (errors.length > 0) throw new Error(`頁面錯誤：${errors.join('；')}`);
  ok = true;
} catch (e) {
  await page.screenshot({ path: join(outDir, 'failure.png') }).catch(() => {});
  console.error(`[L6 memory-rush] 失敗：${e instanceof Error ? e.message : String(e)}`);
} finally {
  await reportCsp();
  const video = page.video();
  await context.close();
  await browser.close();
  if (video) {
    const path = await video.path();
    writeFileSync(join(outDir, 'video-path.txt'), `${path}\n`);
    log(`影片：${path}`);
  }
}
process.exit(ok ? 0 : 1);
