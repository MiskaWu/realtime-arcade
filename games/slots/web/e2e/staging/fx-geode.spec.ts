// 第三款的頂級慶祝與晶洞守衛切入（game-rules §12.3，驗收 c-slots-fx F2、F6）：在預備站的設定下打開第三款，實際轉一局。
// 玩家種子是在 Go 端找的：playwright.config.ts 的固定伺服器種子下，用 fair.Play 對第三款的 rtp96 試序號 0，
// 線注 1 時贏 9,000（360 倍總押注；大獎 40、巨獎 75、頂級 200），沒有觸發鎖定重轉。
import { expect, test } from '@playwright/test';
import type { Locator, Page } from '@playwright/test';
import { open, spin } from '../helpers';

const TOP = '?title=neon-geode&test_seed=00000000000000000000000000000a65';

async function lineBet(page: Page): Promise<number> {
  const m = /線注 (\d+)/.exec(await page.locator('.bet .lb').innerText());
  if (m === null) throw new Error('讀不到線注');
  return Number(m[1]);
}

/** a 整個落在 b 裡面（容許 1 px 的捨入）。 */
async function inside(a: Locator, b: Locator): Promise<void> {
  const [x, y] = await Promise.all([a.boundingBox(), b.boundingBox()]);
  expect(x).not.toBeNull();
  expect(y).not.toBeNull();
  if (x === null || y === null) return;
  expect(x.x).toBeGreaterThanOrEqual(y.x - 1);
  expect(x.y).toBeGreaterThanOrEqual(y.y - 1);
  expect(x.x + x.width).toBeLessThanOrEqual(y.x + y.width + 1);
  expect(x.y + x.height).toBeLessThanOrEqual(y.y + y.height + 1);
}

test('頂級：看板逐級升級，巨獎時晶洞守衛衝進來；略過跳到「頂級」與總贏分；看板與略過都在轉輪區裡', async ({
  page,
}) => {
  await open(page, TOP);
  await expect(page.locator('.sign')).toHaveText('霓虹晶洞');
  const bet = await lineBet(page);
  await spin(page);
  const mach = page.locator('.mach');
  await expect(page.locator('.fx-tier')).toHaveText('大獎', { timeout: 3_000 });
  await inside(page.locator('.fx-board'), mach);
  await inside(page.getByTestId('fx-skip'), mach);
  await expect(page.locator('.fx-cutin')).toBeVisible({ timeout: 6_000 });
  await expect(page.locator('.fx-tier')).toHaveText('巨獎', { timeout: 6_000 });
  // 跑分要到 10 秒才完；這時（約 4.3 秒）按略過一定是「跳到最後」
  await page.getByTestId('fx-skip').click();
  await expect(page.locator('.fx-tier')).toHaveText('頂級');
  await expect(page.getByTestId('fx-win')).toHaveText((9000 * bet).toLocaleString('en-US'));
  await expect(page.locator('.fx-x')).toHaveText('360 倍押注');
  await expect(page.locator('.fx-cutin')).toBeHidden();
  await page.getByTestId('fx-skip').click();
  await expect(page.locator('.fx')).toBeHidden();
});
