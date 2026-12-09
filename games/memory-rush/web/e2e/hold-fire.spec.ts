// L4：按住連射與冷卻中補開一發（art-direction §8、netcode §6 第 1 步）。
// 不走測試鉤子的 fire()：要驗的正是「輸入 → 開火」這一段。按住的兩段用真實的滑鼠與鍵盤輸入；
// 冷卻中連點那段在頁面內對場地送指標事件（理由見該段）。
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { FIRE_COOLDOWN, TICK_MS } from '../src/shared/rules';
import { Phase, joinGame, sample, waitPhase } from './helpers';
import type { PredictionView } from './helpers';

/**
 * 伺服器冷卻（200 ms）。本地冷卻（predict.ts 的 FIRE_SPACING_MS）比它多 25 ms 的抖動餘裕；
 * predict.ts 會連帶載入 JSON 資料、Playwright 載不動，所以這裡用伺服器冷卻當下限、加 100 ms 當「冷卻一定過了」。
 */
const COOLDOWN_MS = FIRE_COOLDOWN * TICK_MS;
const AFTER_COOLDOWN_MS = COOLDOWN_MS + 100;

/** 目前送出過的最大 client_seq。 */
async function maxSeq(page: Page): Promise<number> {
  return page.evaluate(() =>
    Math.max(0, ...(window.__MR_TEST__?.predictions().map((p) => p.clientSeq) ?? [])),
  );
}

/** client_seq 大於 after 的預測紀錄。 */
async function since(page: Page, after: number): Promise<PredictionView[]> {
  return page.evaluate(
    (s) => window.__MR_TEST__?.predictions().filter((p) => p.clientSeq > s) ?? [],
    after,
  );
}

/**
 * 做一段輸入，回傳這段打出的每一發。冷卻中按的那一下會在放開後一個冷卻內補開，所以放開後先等過一個冷卻；
 * 之後再等 500 ms，這段時間不該多開（放開就停）。再等全部都有結果：一發都不能被伺服器退回（尤其不是太快，RATE_LIMITED）。
 */
async function segment(page: Page, act: () => Promise<void>): Promise<PredictionView[]> {
  const before = await maxSeq(page);
  await act();
  await page.waitForTimeout(AFTER_COOLDOWN_MS);
  const settledCount = (await since(page, before)).length;
  await page.waitForTimeout(500);
  const shots = await since(page, before);
  expect(shots.length, '放開之後又多開了').toBe(settledCount);
  await page.waitForFunction(
    (s) =>
      window.__MR_TEST__
        ?.predictions()
        .filter((p) => p.clientSeq > s)
        .every((p) => p.status !== 'pending'),
    before,
    { timeout: 2_000 },
  );
  const settled = await since(page, before);
  expect(
    settled.filter((p) => p.status !== 'bound'),
    '有一發沒被伺服器接受',
  ).toEqual([]);
  return settled;
}

test('按住連射、冷卻中補開一發：每一發都被伺服器接受', async ({ page }) => {
  await joinGame(page, 'e2e-hold');
  await waitPhase(page, Phase.Playing);
  await page.waitForFunction(() => (window.__MR_TEST__?.clock().rttMs ?? 0) > 0, undefined, {
    timeout: 5_000,
  });
  const vp = page.viewportSize();
  if (vp === null) throw new Error('no viewport');
  // 場地中央偏上：不在任何 HUD 分區裡
  const x = vp.width / 2;
  const y = vp.height / 3;
  await page.mouse.move(x, y);

  await test.step('按住滑鼠 1 秒：4～6 發', async () => {
    const shots = await segment(page, async () => {
      await page.mouse.down();
      await page.waitForTimeout(1000);
      await page.mouse.up();
    });
    expect(shots.length).toBeGreaterThanOrEqual(4);
    expect(shots.length).toBeLessThanOrEqual(6);
  });

  await test.step('按住空白鍵 1 秒：4～6 發', async () => {
    const shots = await segment(page, async () => {
      await page.keyboard.down(' ');
      await page.waitForTimeout(1000);
      await page.keyboard.up(' ');
    });
    expect(shots.length).toBeGreaterThanOrEqual(4);
    expect(shots.length).toBeLessThanOrEqual(6);
  });

  await test.step('冷卻中連點三下：第一下立刻開、後兩下合成補開的一發', async () => {
    // 三下要落在第一發的冷卻內才測得到「補開、最多一發」。用 Playwright 的真實輸入，三下之間隔著
    // 每個事件一次的往返：本機忙的時候量到 242 ms，超過冷卻。所以這一段在頁面裡同一個 JS 工作內
    // 對場地送出三組指標事件（同一條 PixiJS 事件路徑），間隔與機器快慢無關；真實輸入由上面兩段驗。
    let span = Number.NaN;
    const shots = await segment(page, async () => {
      span = await page.evaluate(
        ([px, py]) => {
          const canvas = document.querySelector('#stage canvas');
          if (!(canvas instanceof HTMLCanvasElement)) throw new Error('找不到場地的 canvas');
          const t0 = performance.now();
          for (let i = 0; i < 3; i++) {
            for (const type of ['pointerdown', 'pointerup']) {
              canvas.dispatchEvent(
                new PointerEvent(type, {
                  bubbles: true,
                  cancelable: true,
                  composed: true,
                  clientX: px,
                  clientY: py,
                  pointerId: 1,
                  pointerType: 'mouse',
                  isPrimary: true,
                  button: 0,
                  buttons: type === 'pointerdown' ? 1 : 0,
                }),
              );
            }
          }
          return performance.now() - t0;
        },
        [x, y] as const,
      );
    });
    expect(span, `三下點擊花了 ${String(span)} ms，超過冷卻，測不到補開`).toBeLessThan(COOLDOWN_MS);
    expect(shots).toHaveLength(2);
  });

  const end = await sample(page);
  expect(end.desync).toBe(0);
});

test('放開的事件少了一個也會停火', async ({ page }) => {
  await joinGame(page, 'e2e-chord');
  await waitPhase(page, Phase.Playing);
  const vp = page.viewportSize();
  if (vp === null) throw new Error('no viewport');
  await page.mouse.move(vp.width / 2, vp.height / 3);
  /** 開始按之後確定在連射。 */
  const firing = async (): Promise<void> => {
    const before = await maxSeq(page);
    await expect.poll(() => maxSeq(page)).toBeGreaterThanOrEqual(before + 2);
  };
  const expectStopped = async (why: string): Promise<void> => {
    await page.waitForTimeout(AFTER_COOLDOWN_MS);
    const n = await maxSeq(page);
    await page.waitForTimeout(1_000);
    expect(await maxSeq(page), why).toBe(n);
  };

  // 滑鼠同時按兩顆鍵：瀏覽器只在第一顆按下、最後一顆放開時送 pointerdown／pointerup，中間的變化是 pointermove
  await test.step('左鍵按著時按右鍵，先放左鍵', async () => {
    await page.mouse.down();
    await firing();
    await page.mouse.down({ button: 'right' });
    await page.mouse.up();
    await expectStopped('左鍵放開了（右鍵還按著）還在開火');
    await page.mouse.up({ button: 'right' });
    await expectStopped('兩顆鍵都放開了還在開火');
  });
  await test.step('左鍵按著時點一下右鍵：照樣連射，放開左鍵才停', async () => {
    await page.mouse.down();
    await page.mouse.down({ button: 'right' });
    await page.mouse.up({ button: 'right' });
    await firing();
    await page.mouse.up();
    await expectStopped('放開左鍵之後還在開火');
  });
  // macOS 按著 Option 時，空白鍵的 key 是不換行空白（U+00A0）；實體鍵的 code 不變。
  // Playwright 用自己的鍵盤配置，按 Alt 不會換字元，所以照瀏覽器實際送的內容發
  await test.step('按著空白鍵時按 Option，再放開空白鍵', async () => {
    await page.keyboard.down(' ');
    await firing();
    const cdp = await page.context().newCDPSession(page);
    await cdp.send('Input.dispatchKeyEvent', {
      type: 'keyUp',
      key: '\u00a0',
      code: 'Space',
      windowsVirtualKeyCode: 32,
      modifiers: 1,
    });
    await expectStopped('空白鍵放開了還在開火');
  });
});
