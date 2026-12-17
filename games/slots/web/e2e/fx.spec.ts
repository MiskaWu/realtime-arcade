// 慶祝的演出（game-rules §12.3，驗收 c-slots-fx F1、F4、F7、F13–F15）：在第一款上實際轉一局。
// 玩家種子是在 Go 端找的：playwright.config.ts 的固定伺服器種子下，用 fair.Play 對第一款的 rtp96 試序號 0。
// 線注 1 時：…0c 贏 10（剛好等於總押注 10）；…0a 贏 253（25.3 倍，大獎門檻 20、巨獎 40）。贏分照線注等比放大。
// 固定的只有序號 0 那一局：一支測試只轉一次就要看結果，同一頁再開一次是序號 1，不會中獎。
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { boardOnLastRow, open, spin } from './helpers';

const PUSH = '?title=neon-orchard&test_seed=0000000000000000000000000000000c';
const BIG = '?title=neon-orchard&test_seed=0000000000000000000000000000000a';

/** 主畫面寫的線注。 */
async function lineBet(page: Page): Promise<number> {
  const text = await page.locator('.bet .lb').innerText();
  const m = /線注 (\d+)/.exec(text);
  if (m === null) throw new Error(`讀不到線注：${text}`);
  return Number(m[1]);
}

const fmt = (n: number): string => n.toLocaleString('en-US');

/** 中獎說明：剛呈現完是「n 條線中獎」，之後輪播每一條線。 */
const WHY = /條線中獎|第 \d+ 線/;

test('贏分剛好等於總押注：寫「回收」，不亮中獎、沒有看板', async ({ page }) => {
  await open(page, PUSH);
  const bet = await lineBet(page);
  await spin(page);
  await expect(page.locator('.win .lb')).toHaveText('回收');
  await expect(page.getByTestId('win')).toHaveText(fmt(10 * bet));
  await expect(page.locator('main.g')).not.toHaveClass(/\bwon\b/);
  await expect(page.locator('.fx')).toBeHidden();
  await expect(page.getByTestId('fx-skip')).toBeHidden();
});

test('大獎：看板跑分，「略過」第一下跳到總贏分、第二下收掉；積分不因略過改變', async ({ page }) => {
  await open(page, BIG);
  const bet = await lineBet(page);
  const total = fmt(253 * bet);
  await spin(page);
  const balance = await page.getByTestId('balance').innerText();
  await expect(page.locator('.fx')).toBeVisible();
  await expect(page.locator('.fx-tier')).toHaveText('大獎', { timeout: 3_000 });
  // 看板還在跑：贏分欄與中獎說明都還不寫，同一個畫面不出現兩個數字（F14）
  await expect(page.getByTestId('win')).toHaveText('');
  await expect(page.locator('.why')).toHaveText('');
  const width = await boardOnLastRow(page);
  const skip = page.getByTestId('fx-skip');
  await expect(skip).toBeVisible();
  expect((await skip.boundingBox())?.height).toBeGreaterThanOrEqual(48);
  await skip.click();
  await expect(page.getByTestId('fx-win')).toHaveText(total);
  await expect(page.getByTestId('win')).toHaveText(total);
  await expect(page.locator('.why')).toContainText(WHY);
  expect(Math.abs((await boardOnLastRow(page)) - width)).toBeLessThanOrEqual(1);
  await expect(page.locator('.fx-x')).toHaveText('25 倍押注');
  await expect(page.locator('.fx')).toBeVisible();
  await skip.click();
  await expect(page.locator('.fx')).toBeHidden();
  await expect(page.getByTestId('win')).toHaveText(total);
  await expect(page.getByTestId('balance')).toHaveText(balance);
});

test('慶祝中按「旋轉」：看板收掉、直接開始下一局', async ({ page }) => {
  await open(page, BIG);
  await spin(page);
  await expect(page.locator('.fx')).toBeVisible();
  await page.locator('button.spin').click();
  await expect(page.locator('.fx')).toBeHidden();
  await expect(page.locator('button.spin')).toHaveAttribute('aria-disabled', 'true');
});

test('跑完才寫總贏分與中獎說明，停一下自己收掉，不擋下一局', async ({ page }) => {
  await open(page, BIG);
  const bet = await lineBet(page);
  await spin(page);
  await expect(page.locator('.fx')).toBeVisible();
  await expect(page.locator('button.spin')).toHaveAttribute('aria-disabled', 'false');
  const total = fmt(253 * bet);
  // 逐影格看：看板跑到總贏分之前，贏分欄與中獎說明都是空的
  const early = await page.evaluate(async (want) => {
    const text = (q: string): string => (document.querySelector(q)?.textContent ?? '').trim();
    const bad: string[] = [];
    while (text('.fx-num') !== want) {
      if (text('.win .num') !== '' || text('.why') !== '')
        bad.push(`${text('.fx-num')}：${text('.win .num')}｜${text('.why')}`);
      await new Promise(requestAnimationFrame);
    }
    return bad;
  }, total);
  expect(early).toEqual([]);
  await expect(page.getByTestId('win')).toHaveText(total, { timeout: 1_000 });
  await expect(page.locator('.why')).toContainText(WHY, { timeout: 1_000 });
  await expect(page.locator('.fx')).toBeVisible();
  await expect(page.locator('.fx')).toBeHidden({ timeout: 10_000 });
});

test('用鍵盤略過：收掉之後焦點回到旋轉鍵，接著按就是下一局', async ({ page }) => {
  const spinButton = page.locator('button.spin');
  await open(page, BIG);
  await spin(page);
  const skip = page.getByTestId('fx-skip');
  await skip.focus();
  await page.keyboard.press('Enter');
  await expect(skip).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.locator('.fx')).toBeHidden();
  await expect(spinButton).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(spinButton).toHaveAttribute('aria-disabled', 'true');
});

test('焦點停在略過鍵上、看板自己收掉：焦點也回到旋轉鍵', async ({ page }) => {
  await open(page, BIG);
  await spin(page);
  const skip = page.getByTestId('fx-skip');
  await skip.focus();
  await expect(skip).toBeFocused();
  await expect(page.locator('.fx')).toBeHidden({ timeout: 10_000 });
  await expect(page.locator('button.spin')).toBeFocused();
});

test('減少動態：看板一出來就是總贏分，不噴晶屑，略過一下就收掉', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await open(page, BIG);
  const bet = await lineBet(page);
  await spin(page);
  await expect(page.locator('.fx')).toBeVisible();
  await expect(page.getByTestId('fx-win')).toHaveText(fmt(253 * bet));
  await expect(page.locator('.fx-tier')).toHaveText('大獎');
  await expect(page.getByTestId('win')).toHaveText(fmt(253 * bet));
  await expect(page.locator('.why')).toContainText(WHY);
  await expect(page.locator('.fx-shards')).toBeHidden();
  await page.getByTestId('fx-skip').click();
  await expect(page.locator('.fx')).toBeHidden();
});
