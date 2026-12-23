// 慶祝的演出（game-rules §12.3，驗收 c-slots-fx F1、F4、F7、F13–F15）：在第一款上實際轉一局。
// 玩家種子是在 Go 端找的：playwright.config.ts 的固定伺服器種子下，用 fair.Play 對第一款的 rtp96 試序號 0。
// 線注 1 時：…0c 贏 10（剛好等於總押注 10）；…01 贏 30（3 倍，中獎級）；…0a 贏 253（25.3 倍，大獎門檻 20、巨獎 40）。
// 贏分照線注等比放大。固定的只有序號 0 那一局：一支測試只轉一次就要看結果，同一頁再開一次是序號 1，不會中獎。
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { PENDING_WIN, boardOnLastRow, boardTimesReadable, open, spin } from './helpers';

const PUSH = '?title=neon-orchard&test_seed=0000000000000000000000000000000c';
const BIG = '?title=neon-orchard&test_seed=0000000000000000000000000000000a';
const WIN = '?title=neon-orchard&test_seed=00000000000000000000000000000001';

/** 主畫面寫的餘額。 */
async function balanceNow(page: Page): Promise<number> {
  return Number((await page.getByTestId('balance').innerText()).replaceAll(',', ''));
}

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
  const before = await balanceNow(page);
  const after = fmt(before - 10 * bet + 253 * bet);
  await spin(page);
  await expect(page.locator('.fx')).toBeVisible();
  await expect(page.locator('.fx-tier')).toHaveText('大獎', { timeout: 3_000 });
  // 看板還在跑：贏分欄寫「跑分中」、中獎說明不出現，同一個畫面不出現兩個數字（F14、F19）；餘額還沒加上贏分（F20）
  await expect(page.getByTestId('win')).toHaveText(PENDING_WIN);
  await expect(page.locator('.why')).toHaveText('');
  await expect(page.getByTestId('balance')).toHaveText(fmt(before - 10 * bet));
  const width = await boardOnLastRow(page);
  await boardTimesReadable(page);
  const skip = page.getByTestId('fx-skip');
  await expect(skip).toBeVisible();
  expect((await skip.boundingBox())?.height).toBeGreaterThanOrEqual(48);
  await skip.click();
  await expect(page.getByTestId('fx-win')).toHaveText(total);
  await expect(page.getByTestId('win')).toHaveText(total);
  await expect(page.locator('.why')).toContainText(WHY);
  await expect(page.getByTestId('balance')).toHaveText(after);
  expect(Math.abs((await boardOnLastRow(page)) - width)).toBeLessThanOrEqual(1);
  await expect(page.locator('.fx-x')).toHaveText('25 倍押注');
  await expect(page.locator('.fx')).toBeVisible();
  await skip.click();
  await expect(page.locator('.fx')).toBeHidden();
  await expect(page.getByTestId('win')).toHaveText(total);
  await expect(page.getByTestId('balance')).toHaveText(after);
});

test('慶祝中按「旋轉」：看板收掉、直接開始下一局', async ({ page }) => {
  await open(page, BIG);
  await spin(page);
  await expect(page.locator('.fx')).toBeVisible();
  await page.locator('button.spin').click();
  await expect(page.locator('.fx')).toBeHidden();
  await expect(page.locator('button.spin')).toHaveAttribute('aria-disabled', 'true');
});

test('跑完才寫總贏分、中獎說明與餘額，停一下自己收掉，不擋下一局', async ({ page }) => {
  await open(page, BIG);
  const bet = await lineBet(page);
  const before = await balanceNow(page);
  await spin(page);
  await expect(page.locator('.fx')).toBeVisible();
  await expect(page.locator('button.spin')).toHaveAttribute('aria-disabled', 'false');
  const total = fmt(253 * bet);
  // 逐影格看：看板跑到總贏分之前，贏分欄寫「跑分中」、中獎說明是空的、餘額是押注後還沒加贏分的數字（F19、F20），
  // 兩欄都標 aria-busy="true"（F23：部署後的檢查等它變回 false 才讀）
  const early = await page.evaluate(
    async ({ want, pending, balance }) => {
      const text = (q: string): string => (document.querySelector(q)?.textContent ?? '').trim();
      const busy = (q: string): string =>
        document.querySelector(q)?.getAttribute('aria-busy') ?? '';
      const bad: string[] = [];
      let frames = 0;
      while (text('.fx-num') !== want) {
        frames++;
        const seen = [
          text('.win .num'),
          text('.why'),
          text('.bal .num'),
          busy('.win .num'),
          busy('.bal .num'),
        ];
        if (seen.join('｜') !== [pending, '', balance, 'true', 'true'].join('｜'))
          bad.push(`${text('.fx-num')}：${seen.join('｜')}`);
        await new Promise(requestAnimationFrame);
      }
      return { bad, frames };
    },
    { want: total, pending: PENDING_WIN, balance: fmt(before - 10 * bet) },
  );
  expect(early.bad).toEqual([]);
  expect(early.frames).toBeGreaterThan(30);
  await expect(page.getByTestId('win')).toHaveText(total, { timeout: 1_000 });
  await expect(page.getByTestId('balance')).toHaveText(fmt(before - 10 * bet + 253 * bet), {
    timeout: 1_000,
  });
  await expect(page.locator('.why')).toContainText(WHY, { timeout: 1_000 });
  await expect(page.getByTestId('balance')).toHaveAttribute('aria-busy', 'false');
  await expect(page.getByTestId('win')).toHaveAttribute('aria-busy', 'false');
  await expect(page.locator('.fx')).toBeVisible();
  await expect(page.locator('.fx')).toBeHidden({ timeout: 10_000 });
});

test('中獎級：贏分欄從 0 跑到總贏分，餘額等跑完才加上贏分（F20）', async ({ page }) => {
  await open(page, WIN);
  const bet = await lineBet(page);
  const before = await balanceNow(page);
  await spin(page);
  const seen = await page.evaluate(
    async ({ want, balance }) => {
      const text = (q: string): string => (document.querySelector(q)?.textContent ?? '').trim();
      const bad: string[] = [];
      let frames = 0;
      const busy = (q: string): string =>
        document.querySelector(q)?.getAttribute('aria-busy') ?? '';
      while (text('.win .num') !== want) {
        frames++;
        // 跑分剛開始那一格贏分欄是 0、餘額也還沒加：數字本身對得上，只有 aria-busy 分得出來還沒揭曉（F23、L-1610）
        const seen = [text('.bal .num'), busy('.win .num'), busy('.bal .num')];
        if (seen.join('｜') !== [balance, 'true', 'true'].join('｜'))
          bad.push(`${text('.win .num')}｜${seen.join('｜')}`);
        await new Promise(requestAnimationFrame);
      }
      return { bad, frames };
    },
    { want: fmt(30 * bet), balance: fmt(before - 10 * bet) },
  );
  expect(seen.bad).toEqual([]);
  expect(seen.frames).toBeGreaterThan(20);
  await expect(page.getByTestId('balance')).toHaveText(fmt(before - 10 * bet + 30 * bet), {
    timeout: 1_000,
  });
  await expect(page.getByTestId('balance')).toHaveAttribute('aria-busy', 'false');
  await expect(page.getByTestId('win')).toHaveAttribute('aria-busy', 'false');
  await expect(page.locator('.fx')).toBeHidden();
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
