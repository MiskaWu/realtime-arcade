// L4：行動版（frontend §10）——橫向可玩、觸控按下即開火、按鈕 ≥ 44 px、直向顯示轉向提示。
import { type Page, expect, test } from '@playwright/test';
import {
  Phase,
  atLeast,
  joinGame,
  markShotsAt,
  quietFor,
  shotsAtMark,
  triggerIdle,
  waitPhase,
} from './helpers';

test('橫向手機：觸控開火、按鈕夠大', async ({ page }) => {
  await joinGame(page, 'e2e-mobile');
  await expect(page.locator('.rotate-hint')).toBeHidden();
  // 開局倒數的圓在最上層（版面稿 §5.2）：矮的橫向手機上，行情列與庫存曾經蓋住大字與承諾。
  // HUD 不接指標事件，命中測試會穿過去；量的時候暫時讓每個元素都接，命中的就是畫在最上面的那個
  await waitPhase(page, Phase.Countdown);
  // 階段一變 HUD 要到下一幀才畫：先等圓出現再量，機器忙時兩者之間隔得比較久
  await expect(page.getByTestId('start-countdown'), '開局倒數的圓要出現').toBeVisible();
  const covered = await page.evaluate(() => {
    const box = document.querySelector('[data-testid="start-countdown"]');
    if (!(box instanceof HTMLElement) || box.hidden) return '開局倒數的圓沒有出現';
    const probe = document.createElement('style');
    probe.textContent = '* { pointer-events: auto !important; }';
    document.head.append(probe);
    try {
      for (const sel of ['b', '.start-lock']) {
        const t = box.querySelector(sel);
        if (t === null) return `找不到 ${sel}`;
        const r = t.getBoundingClientRect();
        const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
        if (top === null || !t.contains(top)) return `${sel} 被 ${top?.className ?? '（無）'} 蓋住`;
      }
      return '';
    } finally {
      probe.remove();
    }
  });
  expect(covered, '開局倒數的大字與承諾不能被別的元件蓋住').toBe('');
  await waitPhase(page, Phase.Playing);
  await atLeast(page, 300);

  for (const b of await page.locator('[data-bet]').all()) {
    const box = await b.boundingBox();
    expect(box?.width ?? 0).toBeGreaterThanOrEqual(44);
    expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);
  }
  await page.locator('[data-bet="2"]').tap();
  await expect(page.locator('[data-bet="2"]')).toHaveAttribute('aria-pressed', 'true');

  // 點在場地中央偏上：按下就開火（art-direction §8）
  const vp = page.viewportSize();
  if (vp === null) throw new Error('no viewport');
  await page.touchscreen.tap(vp.width / 2, vp.height / 3);
  await page.waitForFunction(() => (window.__MR_TEST__?.predictions().length ?? 0) > 0, undefined, {
    timeout: 2_000,
  });
  const p = await page.evaluate(() => window.__MR_TEST__?.predictions().at(-1));
  expect(p?.bet).toBe(2);
  await page.waitForFunction(
    () => window.__MR_TEST__?.predictions().at(-1)?.status === 'bound',
    undefined,
    { timeout: 2_000 },
  );

  // 第一指按著連射，第二指照樣換押注（art-direction §8）。多指時瀏覽器不合成 click；
  // page.touchscreen 只有單指，所以直接送觸控事件。
  const five = page.locator('[data-bet="5"]');
  const box = await five.boundingBox();
  if (box === null) throw new Error('量不到押注鈕');
  const cdp = await page.context().newCDPSession(page);
  const field = { x: vp.width / 2, y: vp.height / 3, id: 0 };
  const second = { x: box.x + box.width / 2, y: box.y + box.height / 2, id: 1 };
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [field] });
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [field, second] });
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [second] });
  await expect(five).toHaveAttribute('aria-pressed', 'true');
  await page.waitForFunction(() => window.__MR_TEST__?.predictions().at(-1)?.bet === 5, undefined, {
    timeout: 2_000,
  });
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [field] });
});

/** 目前為止開了幾發（client_seq 從 1 起連續遞增）。 */
function shots(page: Page): Promise<number> {
  return page.evaluate(() =>
    Math.max(0, ...(window.__MR_TEST__?.predictions().map((p) => p.clientSeq) ?? [])),
  );
}

test('觸控被系統取消：停火，之後點一下照樣只開一發', async ({ page }) => {
  await joinGame(page, 'e2e-cancel');
  await waitPhase(page, Phase.Playing);
  await atLeast(page, 300);
  const vp = page.viewportSize();
  if (vp === null) throw new Error('no viewport');
  const field = { x: vp.width / 2, y: vp.height / 3 };
  const cdp = await page.context().newCDPSession(page);

  // 來電、系統手勢、通知下拉都會取消觸控：瀏覽器送 pointercancel，不會再送 pointerup
  // 按著到頁面連開兩發再取消：看頁面開了幾發，不用固定秒數猜（lessons L-902）
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [field] });
  await expect.poll(() => shots(page), { message: '按著沒有連射' }).toBeGreaterThanOrEqual(2);
  await markShotsAt(page, 'pointercancel');
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchCancel', touchPoints: [] });
  const held = await quietFor(
    page,
    triggerIdle,
    () => shots(page),
    1_000,
    '取消之後沒有手指還在開火',
  );
  // 觸控取消照一般放開處理（fire-input.ts 的 pointerUp）：冷卻中記住的那一發照樣補開，所以最多多 1 發
  expect(held, '取消之後多開了不只一發').toBeLessThanOrEqual((await shotsAtMark(page)) + 1);

  await page.touchscreen.tap(field.x, field.y);
  await expect.poll(() => shots(page)).toBe(held + 1);
  await quietFor(page, triggerIdle, () => shots(page), 1_000, '點一下之後停不下來');
});

test('按住連射：第二指不搶，失焦與轉成直向都停火', async ({ page }) => {
  await joinGame(page, 'e2e-hold');
  await waitPhase(page, Phase.Playing);
  await atLeast(page, 300);
  const vp = page.viewportSize();
  if (vp === null) throw new Error('no viewport');
  const field = { x: vp.width / 2, y: vp.height / 3, id: 0 };
  const other = { x: vp.width / 4, y: vp.height / 3, id: 1 };
  const cdp = await page.context().newCDPSession(page);
  type Point = typeof field;
  const touch = async (type: 'touchStart' | 'touchEnd', touchPoints: Point[]): Promise<void> => {
    await cdp.send('Input.dispatchTouchEvent', { type, touchPoints });
  };
  /**
   * 手指還按著，但不該再開火：扳機自己回報靜下來，之後 1 秒不再開。
   * 失焦與轉直向是「全部放開」（連冷卻中記住的那一發也丟掉），靜下來時的發數不能比事件當下多。
   */
  const expectStopped = async (why: string, atEvent: number): Promise<void> => {
    const settled = await quietFor(page, triggerIdle, () => shots(page), 1_000, why);
    expect(
      settled,
      `${why}：事件當下 ${String(atEvent)} 發，靜下來時 ${String(settled)} 發`,
    ).toBeLessThanOrEqual(atEvent);
  };

  await test.step('第二指點場地：不改瞄準，放開它照樣連射', async () => {
    await touch('touchStart', [field]);
    await expect.poll(() => shots(page)).toBeGreaterThanOrEqual(2);
    const aim = await page.evaluate(() => window.__MR_TEST__?.aimAngle());
    await touch('touchStart', [field, other]);
    await atLeast(page, 300);
    expect(await page.evaluate(() => window.__MR_TEST__?.aimAngle()), '瞄準被第二指帶走').toBe(aim);
    await touch('touchEnd', [other]);
    const n = await shots(page);
    await expect.poll(() => shots(page)).toBeGreaterThanOrEqual(n + 2);
  });
  await test.step('失焦', async () => {
    // 發數與失焦在同一個 JS 工作裡讀與送，中間不跑任何一幀
    const atBlur = await page.evaluate(() => {
      const n = Math.max(0, ...(window.__MR_TEST__?.predictions().map((p) => p.clientSeq) ?? []));
      window.dispatchEvent(new Event('blur'));
      return n;
    });
    await expectStopped('失焦之後還在開火', atBlur);
    await touch('touchEnd', [field]);
  });
  await test.step('轉成直向', async () => {
    await touch('touchStart', [field]);
    const n = await shots(page);
    await expect.poll(() => shots(page)).toBeGreaterThanOrEqual(n + 2);
    await markShotsAt(page, 'portrait');
    await page.setViewportSize({ width: vp.height, height: vp.width });
    await expect(page.locator('.rotate-hint')).toBeVisible();
    await expectStopped('「請轉橫向」蓋住畫面還在開火', await shotsAtMark(page));
    await touch('touchEnd', [field]);
  });
  await test.step('轉回橫向：點一下照樣開火', async () => {
    await page.setViewportSize(vp);
    await expect(page.locator('.rotate-hint')).toBeHidden();
    const n = await shots(page);
    await page.touchscreen.tap(field.x, field.y);
    await expect.poll(() => shots(page)).toBe(n + 1);
  });
});

test('直向手機：顯示「請轉橫向」', async ({ page }) => {
  const vp = page.viewportSize();
  if (vp === null) throw new Error('no viewport');
  await page.setViewportSize({
    width: Math.min(vp.width, vp.height),
    height: Math.max(vp.width, vp.height),
  });
  await page.goto('/');
  await expect(page.locator('.rotate-hint')).toBeVisible();
});
