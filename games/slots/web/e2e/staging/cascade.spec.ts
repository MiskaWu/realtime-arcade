// 第四款「霓虹冰川」的連消（驗收 s2-neon-glacier G14；L-1601）：在預備站的設定下打開第四款，實際按「旋轉」到連消。
// 前端驗算程式（state/verify.ts）算得出連消，所以用共用的固定玩家種子（helpers.ts 的 TEST_CLIENT_SEED），
// 每一局由 playwright.config.ts 的固定伺服器種子事先就定了：序號 0 是 J 3 連、掉 1 次；
// 序號 1 是企鵝 3 連 18，第 1 次掉落在 ×2 又中 3 × 2 = 6，第 2 次沒中，共 24（比總押注 25 少，是「回收」）；
// 序號 2–4 沒中；序號 5 是雪花 5 連 144、掉 1 次。
import { expect, test } from '@playwright/test';
import {
  TEST_CLIENT_SEED,
  expectPlaying,
  facts,
  layout,
  open,
  seenSinceLoad,
  spin,
  watchNextLoad,
} from '../helpers';

const GLACIER = `?title=neon-glacier&test_seed=${TEST_CLIENT_SEED}`;

test('按「旋轉」到連消：消除、掉落與倍數，結束後贏分與紀錄頁一致', async ({ page }) => {
  await open(page, GLACIER);
  await expect(page.locator('.sign')).toHaveText('霓虹冰川');

  // 序號 0：掉 1 次就停
  await spin(page);
  await expect(page.locator('.why')).toContainText('掉落 1 次');

  // 序號 1：閒置時的版面，和播放中比
  const idle = await layout(page);
  expect(idle.outside).toEqual([]);
  expect(idle.headerHits).toEqual([]);
  expect(idle.signCut).toBeLessThanOrEqual(0);

  await page.locator('button.spin').click();
  await expectPlaying(page);
  const during = await layout(page);
  expect(during.outside).toEqual([]);
  expect(during.headerHits).toEqual([]);
  expect(during.signCut).toBeLessThanOrEqual(0);
  expect(during.reelTop).toBe(idle.reelTop);

  // 第 1 次掉落落定後：倍數軌亮到 ×2，說明寫這一次的贏分。這個狀態只有一秒多，逐格檢查。
  await page.waitForFunction(
    () =>
      document.querySelector('.win .ladder li.on')?.textContent === '×2' &&
      (document.querySelector('.why')?.textContent ?? '').includes('第 1 次掉落 · ×2') &&
      (document.querySelector('.why')?.textContent ?? '').includes('3 × 2 = 6'),
    null,
    { polling: 'raf', timeout: 10_000 },
  );

  // 播完：結束那行與贏分大字
  await expect(page.locator('.why')).toHaveText('掉落 2 次 · 回收 24', { timeout: 30_000 });
  await expect(page.getByTestId('win')).toHaveText('24');
  await expect(page.getByTestId('skip')).toBeHidden();
  await expect(page.locator('button.spin')).toHaveText('旋轉');

  // 紀錄頁：最新一局有兩次掉落，贏分明細加起來是總贏分
  await page.click('button.rec');
  const row = page.locator('.rounds button').first();
  await row.waitFor();
  await row.click();
  const drops = page.locator('.hdt .rsp li');
  await expect(drops).toHaveCount(2);
  await expect(drops.nth(0).locator('.rn')).toContainText('第 1 次掉落');
  await expect(drops.nth(0).locator('.rn')).toContainText('×2');
  await expect(drops.nth(1).locator('.rn')).toContainText('沒有再中獎');
  const f = new Map(await facts(page));
  expect(f.get('總贏分')).toBe('24');
  expect(f.get('基本局中獎 1')).toBe('企鵝 3 連・18');
  expect(f.get('掉落後的贏分')).toContain('6');
});

// 驗收 G12：伺服器已經結算、玩家還沒看完（沒送確認）的局，重新整理後依 Welcome 帶回的局直接顯示最後的盤面與總贏分
// （game-rules §12.6「播放途中斷線」；L-1604）：轉輪不再轉、不從基本局重播，主鈕沒出現過「快停」。
// 呈現完送確認，所以再整理一次就不會又呈現。
test('連消播到一半重新整理：直接顯示最後一盤與結果並送確認，再整理一次不再呈現', async ({
  page,
}) => {
  await open(page, GLACIER);
  await spin(page); // 序號 0
  await page.locator('button.spin').click(); // 序號 1：基本局加兩次掉落、共 24
  await expectPlaying(page);

  await watchNextLoad(page);
  await page.reload();
  await expect(page.locator('.why')).toHaveText('掉落 2 次 · 回收 24');
  await expect(page.getByTestId('win')).toHaveText('24');
  await expect(page.getByTestId('skip')).toBeHidden();
  await page.waitForSelector('button.spin:not([aria-disabled="true"])');
  const seen = await seenSinceLoad(page);
  expect(seen.labels).not.toContain('快停');
  expect(seen.why.filter((w) => w.startsWith('基本局'))).toEqual([]);
  // 轉輪直接停在最後一盤：每輪只移動一次。轉一次是每輪每一幀都移動，數百次。
  expect(seen.moves).toBeLessThanOrEqual(10);

  await page.reload();
  await page.waitForSelector('button.spin:not([aria-disabled="true"])');
  await expect(page.locator('.why')).toHaveText('按旋轉開始');
  await expect(page.getByTestId('win')).not.toHaveText('24');
});

test('播放中按「略過全部」：直接顯示最後一盤與結果', async ({ page }) => {
  await open(page, GLACIER);
  for (let i = 0; i < 5; i++) await spin(page); // 序號 0–4
  await page.locator('button.spin').click(); // 序號 5
  await expectPlaying(page);
  await page.getByTestId('skip').click();
  await expect(page.locator('.why')).toHaveText('掉落 1 次 · 贏分 144');
  await expect(page.getByTestId('win')).toHaveText('144');
  await expect(page.getByTestId('skip')).toBeHidden();
});
