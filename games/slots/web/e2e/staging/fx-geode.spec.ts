// 第三款的頂級慶祝與晶洞守衛切入（game-rules §12.3，驗收 c-slots-fx F2、F6、F12–F14）：在預備站的設定下打開第三款，實際轉一局。
// 玩家種子是在 Go 端找的：playwright.config.ts 的固定伺服器種子下，用 fair.Play 對第三款的 rtp96 試序號 0，
// 線注 1 時贏 9,000（360 倍總押注；大獎 40、巨獎 75、頂級 200），沒有觸發鎖定重轉。
import { expect, test } from '@playwright/test';
import type { Locator, Page } from '@playwright/test';
import { PENDING_WIN, boardOnLastRow, boardTimesReadable, open, spin } from '../helpers';

const TOP = '?title=neon-geode&test_seed=00000000000000000000000000000a65';

/** 守衛的臉在切入圖上的範圍（佔圖寬、圖高的比例）：從角頂到下巴，照 art/slots 的 S11 量的。換圖要重量。 */
const FACE = { left: 0.34, top: 0.11, right: 0.49, bottom: 0.32 };

/** 守衛從出現到離場，逐影格看看板與略過鍵蓋住臉的面積；回傳看了幾個影格與最多蓋住多少（佔臉的比例）。 */
async function faceCovered(page: Page): Promise<{ frames: number; worst: number }> {
  return page.evaluate(async (f) => {
    const img = document.querySelector('.fx-cutin');
    const over = [...document.querySelectorAll('.fx-board, .fx-skip')];
    if (img === null || over.length !== 2) throw new Error('找不到守衛、看板或略過鍵');
    let frames = 0;
    let worst = 0;
    while (img.getClientRects().length > 0) {
      const r = img.getBoundingClientRect();
      const [l, t] = [r.left + r.width * f.left, r.top + r.height * f.top];
      const [w, h] = [r.width * (f.right - f.left), r.height * (f.bottom - f.top)];
      for (const e of over) {
        const b = e.getBoundingClientRect();
        const x = Math.min(l + w, b.right) - Math.max(l, b.left);
        const y = Math.min(t + h, b.bottom) - Math.max(t, b.top);
        if (x > 0 && y > 0) worst = Math.max(worst, (x * y) / (w * h));
      }
      frames++;
      await new Promise(requestAnimationFrame);
    }
    return { frames, worst };
  }, FACE);
}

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

test('頂級：看板逐級升級，巨獎時晶洞守衛出場；略過跳到「頂級」與總贏分；看板與略過都在轉輪區裡', async ({
  page,
}) => {
  await open(page, TOP);
  await expect(page.locator('.sign')).toHaveText('霓虹晶洞');
  const bet = await lineBet(page);
  await spin(page);
  const mach = page.locator('.mach');
  await expect(page.locator('.fx-tier')).toHaveText('大獎', { timeout: 3_000 });
  await inside(page.locator('.fx-board'), mach);
  await boardOnLastRow(page);
  await boardTimesReadable(page);
  await expect(page.getByTestId('win')).toHaveText(PENDING_WIN);
  await expect(page.locator('.why')).toHaveText('');
  await inside(page.getByTestId('fx-skip'), mach);
  await expect(page.locator('.fx-cutin')).toBeVisible({ timeout: 6_000 });
  await expect(page.locator('.fx-tier')).toHaveText('巨獎', { timeout: 6_000 });
  // 跑分要到 10 秒才完；這時（約 4.3 秒）按略過一定是「跳到最後」
  await page.getByTestId('fx-skip').click();
  await expect(page.locator('.fx-tier')).toHaveText('頂級');
  await expect(page.getByTestId('fx-win')).toHaveText((9000 * bet).toLocaleString('en-US'));
  await expect(page.locator('.fx-x')).toHaveText('360 倍押注');
  await expect(page.getByTestId('win')).toHaveText((9000 * bet).toLocaleString('en-US'));
  await expect(page.locator('.why')).toContainText('菊石 5 連');
  await expect(page.locator('.fx-cutin')).toBeHidden();
  await page.getByTestId('fx-skip').click();
  await expect(page.locator('.fx')).toBeHidden();
});

test('守衛在場的每一幀，看板與略過鍵都不蓋守衛的臉', async ({ page }) => {
  await open(page, TOP);
  await spin(page);
  await expect(page.locator('.fx-cutin')).toBeVisible({ timeout: 6_000 });
  const got = await faceCovered(page);
  expect(got.frames).toBeGreaterThan(30);
  expect(got.worst).toBe(0);
});
