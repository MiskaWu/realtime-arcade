// L4：按住連射與冷卻中補開一發（art-direction §8、netcode §6 第 1 步）。
// 不走測試鉤子的 fire()：要驗的正是「輸入 → 開火」這一段。按住的兩段用真實的滑鼠與鍵盤輸入；
// 冷卻中連點那段在頁面內對場地送指標事件（理由見該段）。
// 發數與「放開就停」都看頁面自己的狀態（lessons L-902）：按住到頁面開出第幾發才放開、放開後等扳機回報靜下來再數。
// 不用測試端的計時去猜頁面按了多久、補開什麼時候結束：CI 機器忙時頁面感受到的按住時間比測試端長，一幀也可能晚好幾百毫秒。
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { FIRE_COOLDOWN, TICK_MS } from '../src/shared/rules';
import { FIRE_SPACING_MS } from '../src/state/fire-spacing';
import { Phase, joinGame, quietFor, sample, triggerIdle, waitPhase } from './helpers';
import type { PredictionView } from './helpers';

/**
 * 伺服器冷卻（200 ms），兩發間隔的下限：要驗的是伺服器一定收（本地間隔 FIRE_SPACING_MS 比它多 25 ms 的抖動餘裕）。
 */
const COOLDOWN_MS = FIRE_COOLDOWN * TICK_MS;

/**
 * 本地間隔照規則值算：伺服器冷卻多留 25 ms 吸收網路抖動（netcode §6 第 1 步；fire-spacing.ts）。下面的「到期」取自它，
 * 不取自扳機自己用的常數：常數被改錯時，扳機和判斷會一起錯，測試照樣綠。
 */
const SPACING_MS = COOLDOWN_MS + 25;

/**
 * 開始記頁面畫的每一幀：requestAnimationFrame 的時間戳是那一幀開始的時間，和主迴圈的 performance.now() 同一個時鐘，
 * 主迴圈在同一幀裡讀到的時間只會更晚。回傳讀出目前記錄的函式。
 */
async function recordFrames(page: Page): Promise<() => Promise<number[]>> {
  await page.evaluate(() => {
    const frames: number[] = [];
    (window as unknown as { __e2eFrames: number[] }).__e2eFrames = frames;
    const loop = (ts: number): void => {
      frames.push(ts);
      requestAnimationFrame(loop);
    };
    requestAnimationFrame(loop);
  });
  return () => page.evaluate(() => (window as unknown as { __e2eFrames: number[] }).__e2eFrames);
}

/**
 * 按住連射不能打太慢：每一發都在本地間隔（SPACING_MS）到期後頁面畫的第一幀開出（頁面每幀才試一次）。
 * 到期到開火之間頁面畫過的幀，除了開火的那一幀都是漏掉的。不用固定的毫秒門檻：CI 的軟體繪圖一幀可以拉到
 * 一百多毫秒，門檻量到的是機器的幀長，不是扳機（lessons L-917）。
 */
function expectFirstFrame(shots: PredictionView[], frames: readonly number[]): void {
  shots.slice(1).forEach((p, i) => {
    const ready = (shots[i]?.pressedAt ?? 0) + SPACING_MS;
    const drawn = frames.filter((f) => f >= ready && f <= p.pressedAt);
    expect(
      drawn.length,
      `第 ${String(i + 2)} 發：本地間隔在 ${ready.toFixed(1)} 到期，頁面畫了 ${String(drawn.length)} 幀（${drawn.map((f) => f.toFixed(1)).join(', ')}）才在 ${p.pressedAt.toFixed(1)} 開`,
    ).toBeLessThanOrEqual(1);
  });
}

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

/** 等到 after 之後頁面開出至少 n 發。 */
async function waitShots(page: Page, after: number, n: number): Promise<void> {
  await page.waitForFunction(
    ([s, k]) => (window.__MR_TEST__?.predictions().filter((p) => p.clientSeq > s).length ?? 0) >= k,
    [after, n] as const,
    { timeout: 10_000 },
  );
}

/**
 * 做一段輸入，回傳這段打出的每一發。放開之後等扳機自己回報靜下來（冷卻中按的那一下也補開了），
 * 這時候的發數就是這段的全部；之後 500 ms 內不能多開（放開就停）。再等全部都有結果：
 * 一發都不能被伺服器退回（尤其不是太快，RATE_LIMITED），相鄰兩發的間隔也不能短於伺服器冷卻。
 */
async function segment(
  page: Page,
  act: (before: number) => Promise<void>,
): Promise<PredictionView[]> {
  const before = await maxSeq(page);
  await act(before);
  await quietFor(
    page,
    triggerIdle,
    async () => (await since(page, before)).length,
    500,
    '放開之後又多開了',
  );
  await page.waitForFunction(
    (s) =>
      window.__MR_TEST__
        ?.predictions()
        .filter((p) => p.clientSeq > s)
        .every((p) => p.status !== 'pending'),
    before,
    { timeout: 10_000 },
  );
  const settled = await since(page, before);
  expect(
    settled.filter((p) => p.status !== 'bound'),
    '有一發沒被伺服器接受',
  ).toEqual([]);
  const gaps = settled.slice(1).map((p, i) => p.pressedAt - (settled[i]?.pressedAt ?? 0));
  for (const g of gaps)
    expect(g, `相鄰兩發只隔 ${String(g)} ms`).toBeGreaterThanOrEqual(COOLDOWN_MS);
  return settled;
}

test('按住連射、冷卻中補開一發：每一發都被伺服器接受', async ({ page }) => {
  expect(FIRE_SPACING_MS, '扳機用的本地間隔要是伺服器冷卻加 25 ms').toBe(SPACING_MS);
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
  const frames = await recordFrames(page);

  await test.step('按住滑鼠：一直連射到第 4 發才放開，放開就停', async () => {
    const shots = await segment(page, async (before) => {
      await page.mouse.down();
      await waitShots(page, before, 4);
      await page.mouse.up();
    });
    expect(shots.length).toBeGreaterThanOrEqual(4);
    expectFirstFrame(shots, await frames());
  });

  await test.step('按住空白鍵：一直連射到第 4 發才放開，放開就停', async () => {
    const shots = await segment(page, async (before) => {
      await page.keyboard.down(' ');
      await waitShots(page, before, 4);
      await page.keyboard.up(' ');
    });
    expect(shots.length).toBeGreaterThanOrEqual(4);
    expectFirstFrame(shots, await frames());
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
  /** 扳機自己回報靜下來，之後 1 秒不再開；一直不靜（還認為按著）就是沒停火。 */
  const expectStopped = async (why: string): Promise<void> => {
    await quietFor(page, triggerIdle, () => maxSeq(page), 1_000, why);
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
  // macOS 按著 Cmd 時，瀏覽器收不到其他鍵的放開（#69，lessons L-921）：這裡照那個樣子只送 Meta 的按下與放開，
  // 空白鍵的放開一直不送。Cmd 一按下就停火；放開 Cmd 之後也不會自己又開起來，要重新按空白鍵
  await test.step('按著空白鍵時按 Cmd，空白鍵的放開一直沒收到', async () => {
    // 上一段的放開是直接送給瀏覽器的，Playwright 還記著空白鍵按著，下一次按下會變成自動重複（遊戲不理）。
    // 先讓 Playwright 放開；遊戲那邊已經放開了，多一個放開不影響
    await page.keyboard.up(' ');
    await page.keyboard.down(' ');
    await firing();
    await page.keyboard.down('Meta');
    await expectStopped('按下 Cmd 之後還在開火');
    await page.keyboard.up('Meta');
    await expectStopped('放開 Cmd 之後又開起來了');
    await page.keyboard.up(' ');
    await page.keyboard.down(' ');
    await firing();
    await page.keyboard.up(' ');
    await expectStopped('重新按的空白鍵放開了還在開火');
  });
});
