// 第三款「霓虹晶洞」的鎖定重轉（驗收 s2-neon-geode G14；L-1601）：在預備站的設定下打開第三款，實際按「旋轉」到觸發。
// 前端算不了鎖定重轉，所以玩家種子是在 Go 端找的：playwright.config.ts 的固定伺服器種子下，用 fair.Play 對第三款的
// rtp96 試玩家種子，這一個在序號 0 就觸發。線注 1 時：觸發 6 顆晶簇共 725；第 1 轉新鎖 1 格（50）、次數補回 3；
// 第 2–4 轉沒有新的；收下 7 顆共 775，沒有路數贏分，也沒有全滿。
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { expectPlaying, facts, layout, open } from '../helpers';

const GEODE_SEED = '00000000000000000000000000000265';
const GEODE = `?title=neon-geode&test_seed=${GEODE_SEED}`;

test('按「旋轉」到鎖定重轉：觸發、補回次數，結束後贏分與紀錄頁一致', async ({ page }) => {
  await open(page, GEODE);
  await expect(page.locator('.sign')).toHaveText('霓虹晶洞');

  const idle = await layout(page);
  expect(idle.outside).toEqual([]);
  expect(idle.headerHits).toEqual([]);
  expect(idle.signCut).toBeLessThanOrEqual(0);

  await page.locator('button.spin').click();

  // 觸發那一刻：提示行寫觸發的一行，大字是格子上的面額加總。這個狀態只有一秒多，逐格檢查。
  await page.waitForFunction(
    () =>
      document.querySelector('.why')?.textContent === '6 顆晶簇，鎖定重轉 3 次' &&
      document.querySelector('[data-testid="win"]')?.textContent === '725',
    null,
    { polling: 'raf', timeout: 10_000 },
  );
  await expect(page.locator('.hold')).toBeVisible();
  await expectPlaying(page);
  const during = await layout(page);
  expect(during.outside).toEqual([]);
  expect(during.headerHits).toEqual([]);
  expect(during.signCut).toBeLessThanOrEqual(0);
  expect(during.reelTop).toBe(idle.reelTop);

  // 第 1 轉：新鎖 1 格、次數補回 3
  await page.waitForFunction(
    () => {
      const why = document.querySelector('.why')?.textContent ?? '';
      return (
        why.includes('剩 3 次 · 鎖住 7／15') &&
        why.includes('這一轉新鎖 1 格，次數補回 3') &&
        document.querySelector('[data-testid="win"]')?.textContent === '775'
      );
    },
    null,
    { polling: 'raf', timeout: 10_000 },
  );

  // 播完：結束那行、大字、鎖住的格子
  await expect(page.locator('.why')).toHaveText('收下 7 顆 · 775', { timeout: 30_000 });
  await expect(page.getByTestId('win')).toHaveText('775');
  await expect(page.locator('.hold .h.on')).toHaveCount(7);
  await expect(page.getByTestId('skip')).toBeHidden();
  await expect(page.locator('button.spin')).toHaveText('旋轉');

  // 紀錄頁：觸發加 4 轉，累計和大字一致
  await page.click('button.rec');
  const row = page.locator('.rounds button').first();
  await row.waitFor();
  await row.click();
  const rows = page.locator('.hdt .rsp li');
  await expect(rows).toHaveCount(5);
  await expect(rows.nth(0).locator('.rn')).toContainText('觸發');
  await expect(rows.nth(0).locator('.rn')).toContainText('6 顆晶簇，鎖定重轉 3 次・累計 725');
  await expect(rows.nth(1).locator('.rn')).toContainText(
    '新鎖住 1 格・剩 3 次・鎖住 7／15・累計 775',
  );
  await expect(rows.nth(4).locator('.rn')).toContainText('剩 0 次・鎖住 7／15・累計 775');
  const f = new Map(await facts(page));
  expect(f.get('總贏分')).toBe('775');
});

test('播放中按「略過全部」：直接顯示最後的盤面與結果', async ({ page }) => {
  await open(page, GEODE);
  await page.locator('button.spin').click();
  await expectPlaying(page);
  await page.getByTestId('skip').click();
  await expect(page.locator('.why')).toHaveText('收下 7 顆 · 775');
  await expect(page.getByTestId('win')).toHaveText('775');
  await expect(page.locator('.hold .h.on')).toHaveCount(7);
  await expect(page.getByTestId('skip')).toBeHidden();
});
interface Seen {
  labels: string[];
  why: string[];
  moves: number;
}

/** 這一頁下一次載入起（頁面的程式還沒跑就開始）記下：主鈕出現過的字、提示行出現過的字、轉輪移動了幾次。 */
async function watchNextLoad(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const seen = { labels: [] as string[], why: [] as string[], moves: 0 };
    (window as unknown as { loadSeen: typeof seen }).loadSeen = seen;
    new MutationObserver((records) => {
      for (const r of records) {
        const el = r.target instanceof Element ? r.target : r.target.parentElement;
        if (el === null) continue;
        if (r.type === 'attributes' && el.classList.contains('strip')) seen.moves++;
        const spin = el.closest('button.spin');
        if (spin !== null) seen.labels.push(spin.textContent);
        const why = el.closest('.why');
        if (why !== null) seen.why.push(why.textContent);
      }
    }).observe(document, {
      subtree: true,
      childList: true,
      characterData: true,
      attributes: true,
      attributeFilter: ['style'],
    });
  });
}

const seenSinceLoad = (page: Page): Promise<Seen> =>
  page.evaluate(() => (window as unknown as { loadSeen: Seen }).loadSeen);

// 播放途中重新整理（§12.5「播放途中斷線：……重連後依 Welcome 帶回的局直接顯示最後的盤面與總贏分」；L-1604）：
// 接回的局直接是結束的那一盤。舊的呈現只有「照常演出」和「補看」兩種，接回的局落進照常演出，轉輪再轉一次、
// 鎖定重轉從觸發整段重播約 9 秒，播完主鈕再停用 2 秒。
test('播放中重新整理：直接顯示最後的盤面與結果，不從頭重播', async ({ page }) => {
  await open(page, GEODE);
  await page.locator('button.spin').click();
  await expectPlaying(page);
  await watchNextLoad(page);
  await page.reload();
  await expect(page.locator('.why')).toHaveText('收下 7 顆 · 775');
  await expect(page.getByTestId('win')).toHaveText('775');
  await expect(page.locator('.hold .h.on')).toHaveCount(7);
  await expect(page.getByTestId('skip')).toBeHidden();
  await expect(page.locator('button.spin')).toHaveText('旋轉');
  await expect(page.locator('button.spin')).toHaveAttribute('aria-disabled', 'false');
  const seen = await seenSinceLoad(page);
  expect(seen.labels).not.toContain('快停');
  expect(seen.why).not.toContain('6 顆晶簇，鎖定重轉 3 次');
  // 轉輪直接停在最後一盤：每輪只移動一次。轉一次是每輪每一幀都移動，數百次。
  expect(seen.moves).toBeLessThanOrEqual(10);

  // 這一局已經確認：再整理一次不再呈現。
  await page.reload();
  await expect(page.locator('.why')).toHaveText('按旋轉開始');
});

// 補看（§2.2 第 2.3 步、§2.4「補看的演出」；L-1604）：播放中關掉分頁，同一個瀏覽器再打開一個分頁（沒有那個分頁的待決的局），
// Welcome 帶回的局標成「斷線期間完成的局」，鎖定重轉不播、直接畫最後的結果。改之前這裡會整段播鎖定重轉。
test('關掉分頁再打開：補看的局直接畫最後的結果，不播鎖定重轉', async ({ context }) => {
  const first = await context.newPage();
  await open(first, GEODE);
  await first.locator('button.spin').click();
  await expectPlaying(first);
  await first.close();

  const second = await context.newPage();
  await watchNextLoad(second);
  await second.goto(`/${GEODE}`);
  await expect(second.locator('.why')).toHaveText('斷線期間完成的局：贏 775');
  await expect(second.getByTestId('win')).toHaveText('775');
  await expect(second.locator('.hold .h.on')).toHaveCount(7);
  await expect(second.locator('button.spin')).toHaveAttribute('aria-disabled', 'false');
  const seen = await seenSinceLoad(second);
  expect(seen.labels).not.toContain('快停');
  expect(seen.why).not.toContain('6 顆晶簇，鎖定重轉 3 次');
});
