// L6：百家樂的手機一局（由 deploy/smoke/l6.sh 呼叫）。
// 用法：pnpm -C games/baccarat/web exec node <repo>/deploy/smoke/games/baccarat.mjs <網址> <產物目錄>
// <網址> 是頁面網址，要以 / 結尾（例如 https://<網域>/baccarat/；l6.sh 會補上），前端以它為服務根解析 v1/…。
// 照真人操作：等一局剛開放下注，點莊、按右下的確認，看積分扣掉，等發牌與自己的派彩；
// 積分與派彩文字要等於勝方決定的唯一值（莊贏 +95、和局退回、閒贏 −100）。
// 牌桌畫面就緒（.stage 帶有 data-phase）後印出 testhook absent／present：百家樂的正式版前端沒有任何 __*TEST*__ 全域；
// 看得到 data-testid=points-only-notice 時印 notice ok（l6.sh 判讀；待補清單還有這一列時 l6.sh 只記「待補」）。
// Playwright 由該款前端套件提供（版本鎖在 games/baccarat/web/package.json，和搶記憶體相同），以工作目錄解析，不另裝一份。
import { mkdirSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { watchCsp } from '../csp.mjs';

const require = createRequire(join(process.cwd(), 'package.json'));
const { chromium, devices } = require('@playwright/test');

const [base, outDir] = process.argv.slice(2);
if (!base || !outDir) {
  console.error('用法：baccarat.mjs <網址> <產物目錄>');
  process.exit(2);
}
const STAKE = 100; // 預設選中的籌碼
const ROUND_TIMEOUT_MS = 90_000; // 一局約 20～25 秒；最多等過一整局才輪到開放下注
mkdirSync(outDir, { recursive: true });

// 手機直拿（多數人打開網址的方式；畫面會自己轉成橫向）。裝置描述的預設瀏覽器是 webkit，這裡統一用 chromium。
const { defaultBrowserType: _ignored, ...phone } = devices['iPhone 15'];
const log = (msg) => console.log(`[L6 baccarat] ${msg}`);

const browser = await chromium.launch();
const context = await browser.newContext({
  ...phone,
  recordVideo: { dir: outDir, size: phone.viewport },
});
const page = await context.newPage();
const reportCsp = await watchCsp(page); // 內容安全政策的違規（#114 P-06），一局結束後印給 l6.sh
const errors = [];
page.on('pageerror', (e) => errors.push(String(e)));

const phase = () => page.evaluate(() => document.querySelector('.stage')?.dataset.phase ?? '');
const waitPhase = (name, timeout = ROUND_TIMEOUT_MS) =>
  page.waitForFunction((n) => document.querySelector('.stage')?.dataset.phase === n, name, { timeout });
const balance = async () => Number(((await page.locator('[data-h=balance]').textContent()) ?? '').replaceAll(',', ''));

let ok = false;
try {
  await page.goto(base);
  await page.waitForFunction(() => Boolean(document.querySelector('.stage')?.dataset.phase), undefined, {
    timeout: 30_000,
  });
  log(`牌桌就緒（${await phase()}）`);
  const hooks = await page.evaluate(() => Object.keys(window).filter((k) => /^__\w*TEST\w*__$/.test(k)));
  console.log(hooks.length === 0 ? 'testhook absent' : `testhook present`);
  const visible = await page
    .getByTestId('points-only-notice')
    .isVisible()
    .catch(() => false);
  console.log(visible ? 'notice ok' : 'notice missing');
  await page.screenshot({ path: join(outDir, '1-open.png') });

  // 等一局剛開放下注、倒數還剩四成以上才押，避免按下確認時已經截止
  await page.waitForFunction(
    () => {
      const s = document.querySelector('.stage');
      return s?.dataset.phase === 'open' && Number(s.style.getPropertyValue('--p')) > 0.4;
    },
    undefined,
    { timeout: ROUND_TIMEOUT_MS },
  );
  const before = await balance();
  await page.locator('button[data-area=B]').tap();
  await page.locator('[data-act=main]').tap();
  await page.waitForFunction(
    (v) => document.querySelector('[data-h=balance]')?.textContent === v,
    (before - STAKE).toLocaleString('en-US'),
    { timeout: 5_000 },
  );
  log(`押莊 ${STAKE}，積分 ${before} → ${before - STAKE}`);
  await page.screenshot({ path: join(outDir, '2-placed.png') });

  await waitPhase('dealing');
  await page.waitForTimeout(2_000);
  await page.screenshot({ path: join(outDir, '3-dealing.png') });
  await waitPhase('result');
  // 結算畫面在收到全桌結果（RoundResult）時就切過來；自己的派彩文字與積分要等個人結果（MyResult）才更新。
  // 新的一局會清掉上一局的個人結果，所以等派彩文字出現就是這一局的。沒等到就失敗，不拿押前 −100 當成閒贏。
  await page.waitForFunction(() => (document.querySelector('[data-h=amount]')?.textContent ?? '') !== '', undefined, {
    timeout: 5_000,
  });
  await page.screenshot({ path: join(outDir, '4-result.png') });
  const center = (await page.locator('[data-h=center]').textContent()) ?? '';
  const said = (await page.locator('[data-h=amount]').textContent()) ?? '';
  const after = await balance();
  // 押莊的唯一正解由勝方決定（game-rules.md）：莊贏拿回本金加 0.95 倍、開和退回本金、閒贏輸掉本金
  const expected = {
    莊贏: [before + STAKE * 0.95, `你贏 ${STAKE * 0.95}`],
    和局: [before, `退回本金 ${STAKE}`],
    閒贏: [before - STAKE, `你輸 ${STAKE}`],
  }[center];
  if (expected === undefined) throw new Error(`結算畫面的勝方是「${center}」，不是莊贏、閒贏或和局`);
  const [want, wantSaid] = expected;
  if (after !== want || said !== wantSaid) {
    throw new Error(`開「${center}」、押莊 ${STAKE}：應為積分 ${want}、「${wantSaid}」，畫面是 ${after}、「${said}」`);
  }
  log(`結算：「${center}」「${said}」，積分 ${before} → ${after}`);
  if (errors.length > 0) throw new Error(`頁面錯誤：${errors.join('；')}`);
  ok = true;
} catch (e) {
  await page.screenshot({ path: join(outDir, 'failure.png') }).catch(() => {});
  console.error(`[L6 baccarat] 失敗：${e instanceof Error ? e.message : String(e)}`);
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
