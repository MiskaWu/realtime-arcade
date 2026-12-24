// 回大廳膠囊（協調線的 lobby-link-spec）：連結、href、觸控目標、對局中先確認；四種視窗尺寸的重疊與被蓋住。
import { VIEWPORTS, expectUiClean, viewportOptions } from '@arcade/uicheck';
import type { IgnoreRule } from '@arcade/uicheck';
import { expect, test } from '@playwright/test';
import type { Page, TestInfo } from '@playwright/test';
import { Phase, joinTogether, openGame, quietFor, waitPhase, waitResult } from './helpers';

const HREF = '/#memory-rush';
/** 規格指定的四種尺寸：手機橫向兩種、桌機兩種。 */
const SIZES: readonly string[] = ['phoneLandscapeS', 'phoneLandscapeL', 'desktop', 'desktopL'];
const views = VIEWPORTS.filter((v) => SIZES.includes(v.name));
/** 伺服器截到 16 個字（protocol.md §3）：用最長的名字，名牌最寬，最容易碰到左上角的膠囊。 */
const LONG_NAMES = ['一', '二', '三', '四'].map((n) => `記憶體大亨長長的名字測試用的${n}號`);

/** 規格要的是重疊與被蓋住 0 筆；字級、觸控目標等其他規則由各自的驗收管。 */
async function layoutClean(
  page: Page,
  testInfo: TestInfo,
  name: string,
  ignore: readonly IgnoreRule[] = [],
): Promise<void> {
  await expectUiClean(page, testInfo, name, { rules: ['overlap', 'occluded'], ignore });
}

/**
 * 改這版之前就有、和回大廳無關：結算面板在矮螢幕（844×390）撐到最高，疊在右下角的押注按鈕上。
 * 改前在 844×390 量到 5 筆；面板改放到膠囊下方之後不再蓋住右上的「承諾」，剩押注按鈕。修法另案處理，這裡只豁免押注按鈕。
 * 左下角的籌碼與分數同一個原因也被面板蓋住：面板是容器，原本量不到；動作列裡加了帶標記的純積分聲明之後，
 * 844×390 量到聲明和籌碼交疊（m-closeout）。面板不透明、在上層，玩家看到的是聲明，看不到底下的數字。
 */
const RESULT_KNOWN: readonly IgnoreRule[] = [
  {
    selector: '.bets button',
    rules: ['overlap', 'occluded'],
    reason: '既有：結算面板疊在押注按鈕上（另案）',
  },
  {
    selector: '.hud-bottom-left [data-testid]',
    rules: ['overlap'],
    reason: '既有：結算面板疊在左下角的籌碼與分數上（同押注按鈕，另案）',
  },
];

/**
 * LL1：膠囊從安全區內緣起算，左 ≤ 16 px、上 ≤ 12 px，也不跑進安全區外（沒有安全區的裝置，內緣就是畫面邊緣）。
 * 安全區在頁面裡讀 env(safe-area-inset-*)；回傳讀到的內縮，讓模擬安全區的測試確認模擬有生效。
 */
async function linkInCorner(page: Page, label: string): Promise<{ left: number; top: number }> {
  const m = await page.evaluate(() => {
    const probe = document.createElement('div');
    probe.style.cssText =
      'position:fixed;visibility:hidden;padding-left:env(safe-area-inset-left,0px);padding-top:env(safe-area-inset-top,0px)';
    document.body.append(probe);
    const cs = getComputedStyle(probe);
    const inset = { left: parseFloat(cs.paddingLeft), top: parseFloat(cs.paddingTop) };
    probe.remove();
    const r = document.querySelector('[data-testid="lobby-link"]')?.getBoundingClientRect();
    return { inset, x: r?.x ?? Number.POSITIVE_INFINITY, y: r?.y ?? Number.POSITIVE_INFINITY };
  });
  const dx = m.x - m.inset.left;
  const dy = m.y - m.inset.top;
  expect(dx, `${label}：膠囊離安全區左緣`).toBeGreaterThanOrEqual(0);
  expect(dx, `${label}：膠囊離安全區左緣`).toBeLessThanOrEqual(16);
  expect(dy, `${label}：膠囊離安全區上緣`).toBeGreaterThanOrEqual(0);
  expect(dy, `${label}：膠囊離安全區上緣`).toBeLessThanOrEqual(12);
  return m.inset;
}

/** 畫布裡的名牌（uicheck 看不到畫布內容）和膠囊不交疊。 */
async function platesClearOfLink(page: Page, label: string): Promise<void> {
  const link = await page.getByTestId('lobby-link').boundingBox();
  expect(link, `${label}：找不到膠囊`).not.toBeNull();
  if (link === null) return;
  const plates = await page.evaluate(() => window.__MR_TEST__?.plateRects() ?? []);
  expect(plates.length, `${label}：名牌數`).toBe(4);
  for (const r of plates) {
    const hit =
      r.x < link.x + link.width &&
      r.x + r.w > link.x &&
      r.y < link.y + link.height &&
      r.y + r.h > link.y;
    expect(hit, `${label}：${String(r.seat + 1)}P 名牌 ${JSON.stringify(r)} 碰到膠囊`).toBe(false);
  }
}

test('配對前：左上角的膠囊連到大廳，44×44 以上，按下直接走', async ({ page }) => {
  await openGame(page);
  const link = page.getByTestId('lobby-link');
  await expect(link).toBeVisible();
  await expect(link).toHaveAttribute('href', HREF);
  await expect(link).toHaveAccessibleName('回大廳');
  await expect(link).toContainText('大廳');
  const box = await link.boundingBox();
  expect(box?.width ?? 0).toBeGreaterThanOrEqual(44);
  expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);
  await linkInCorner(page, '配對前');
  await link.click();
  await expect(page.getByTestId('dialog')).toBeHidden();
  await expect(page).toHaveURL(/\/#memory-rush$/);
});

test('有安全區：膠囊從安全區內緣起算仍在左上角', async ({ browser }) => {
  // 橫拿的瀏海手機：瀏海那側內縮 44、上方 20。Chromium 才有這個模擬（CDP），沒有安全區的情況由其他測試量
  const v = views[0];
  if (v === undefined) throw new Error('沒有尺寸');
  const ctx = await browser.newContext(viewportOptions(v));
  try {
    const page = await ctx.newPage();
    const cdp = await ctx.newCDPSession(page);
    await cdp.send('Emulation.setSafeAreaInsetsOverride', {
      insets: { left: 44, top: 20, right: 44, bottom: 21 },
    });
    await openGame(page);
    const inset = await linkInCorner(page, `安全區@${v.name}`);
    expect(inset, '模擬的安全區有生效').toEqual({ left: 44, top: 20 });
  } finally {
    await ctx.close();
  }
});

test('四種尺寸：配對前、對局中、結算都不重疊；對局中先確認，結算直接走', async ({
  browser,
}, testInfo) => {
  test.setTimeout(220_000);
  const contexts = await Promise.all(views.map((v) => browser.newContext(viewportOptions(v))));
  try {
    const pages: Page[] = await Promise.all(contexts.map((c) => c.newPage()));
    const name = (i: number): string => views[i]?.name ?? String(i);

    for (const [i, p] of pages.entries()) {
      await openGame(p);
      await layoutClean(p, testInfo, `lobby@${name(i)}`);
      // 膠囊放在不縮放的 DOM 層（畫布才縮放），每種尺寸都是真的 44 px（規格補充：放進縮放的舞台就會縮小）
      const box = await p.getByTestId('lobby-link').boundingBox();
      expect(box?.width ?? 0, `${name(i)}：膠囊寬`).toBeGreaterThanOrEqual(44);
      expect(box?.height ?? 0, `${name(i)}：膠囊高`).toBeGreaterThanOrEqual(44);
      await linkInCorner(p, `lobby@${name(i)}`);
    }

    await joinTogether(pages, LONG_NAMES);
    await Promise.all(pages.map((p) => waitPhase(p, Phase.Playing)));
    for (const [i, p] of pages.entries()) {
      await layoutClean(p, testInfo, `playing@${name(i)}`);
      await platesClearOfLink(p, `playing@${name(i)}`);
      await linkInCorner(p, `playing@${name(i)}`);
    }

    // 對局中：先問一次；「留在這局」、Esc、點背景都留下，「回大廳」才走
    const p = pages[0];
    const vp = views[0];
    if (p === undefined || vp === undefined) throw new Error('沒有頁面');
    const link = p.getByTestId('lobby-link');
    const dialog = p.getByTestId('dialog');
    const stay = p.getByTestId('dialog-secondary');
    const go = p.getByTestId('dialog-primary');
    const url = p.url();
    const room = await p.evaluate(() => window.__MR_TEST__?.roomId() ?? '');

    // 按住空白鍵連射時打開確認框：框開著時不能在後面繼續開火（輸入跟著框一起暫停）
    const lastSeq = (): Promise<number> =>
      p.evaluate(() =>
        Math.max(0, ...(window.__MR_TEST__?.predictions() ?? []).map((x) => x.clientSeq)),
      );
    await p.keyboard.down(' ');
    // 按到頁面開出第 2 發再開框：確定框打開時扳機真的在連射（lessons L-902：等頁面上的事，不數測試端的時間）
    await p.waitForFunction(
      () => Math.max(0, ...(window.__MR_TEST__?.predictions() ?? []).map((x) => x.clientSeq)) >= 2,
      undefined,
      { timeout: 10_000 },
    );
    await link.click();
    await expect(dialog).toBeVisible();
    // 開框會放開扳機（triggerIdle 成立）；之後 1.2 秒內開火序號不變。冷卻 225 ms，沒暫停的話這段會再開 5 發
    const seqOpen = await quietFor(
      p,
      () => window.__MR_TEST__?.triggerIdle() === true,
      lastSeq,
      1200,
      '框開著時沒有再開火',
    );
    expect(seqOpen, '按住期間有開火').toBeGreaterThanOrEqual(2);
    // 開框時的放開只管「已經按著的」；框開著時重新按下，要靠遊戲自己的輸入判斷擋（看暫停原因）。
    // 平常焦點一直在框裡（點框裡的內文，焦點落在框本身），按鍵被框攔下、到不了遊戲，這是第一層；
    // 這裡讓焦點離開框，按鍵才會送到遊戲的按鍵處理，咬住第二層
    await p.evaluate(() => {
      const a = document.activeElement;
      if (a instanceof HTMLElement) a.blur();
    });
    expect(await p.evaluate(() => document.activeElement === document.body), '焦點離開對話框').toBe(
      true,
    );
    await p.keyboard.up(' ');
    await p.keyboard.down(' ');
    const seqAgain = await quietFor(
      p,
      () => window.__MR_TEST__?.triggerIdle() === true,
      lastSeq,
      1200,
      '框開著時再按空白鍵也沒有開火',
    );
    expect(seqAgain, '框開著時再按空白鍵也沒有開火').toBe(seqOpen);
    // 焦點在頁面上時，Esc 一樣關得掉框
    await p.keyboard.press('Escape');
    await p.keyboard.up(' ');
    await expect(dialog).toBeHidden();

    await link.click();
    await expect(dialog).toBeVisible();
    await expect(dialog).toHaveAccessibleName('離開這一局？');
    await expect(dialog).toContainText('不能再回到這一場');
    await expect(stay).toBeFocused(); // 預設停在不會失去東西的那一顆
    const sb = await stay.boundingBox();
    const gb = await go.boundingBox();
    expect(
      sb !== null && gb !== null && sb.x + sb.width <= gb.x,
      '「留在這局」在左、「回大廳」在右',
    ).toBe(true);
    for (const b of [sb, gb]) {
      expect(b?.height ?? 0).toBeGreaterThanOrEqual(44);
      expect((b?.y ?? -1) >= 0 && (b?.y ?? 0) + (b?.height ?? 0) <= vp.height, '按鈕在畫面內').toBe(
        true,
      );
    }
    await stay.click();
    await expect(dialog).toBeHidden();

    await link.click();
    await expect(dialog).toBeVisible();
    await p.keyboard.press('Escape');
    await expect(dialog).toBeHidden();

    await link.click();
    await expect(dialog).toBeVisible();
    await p.mouse.click(vp.width / 2, vp.height - 3); // 背景
    await expect(dialog).toBeHidden();

    expect(p.url(), '留下時網址不變').toBe(url);
    expect(await p.evaluate(() => window.__MR_TEST__?.roomId() ?? ''), '留下時還在同一房').toBe(
      room,
    );
    await link.click();
    await go.click();
    await expect(p).toHaveURL(/\/#memory-rush$/);

    // 框開著時這局結束：結算面板出現前框自己關掉，框裡「看不到結算」的話不會留在結算面板上
    const r = pages[3];
    if (r === undefined) throw new Error('沒有頁面');
    await r.getByTestId('lobby-link').click();
    await expect(r.getByTestId('dialog')).toBeVisible();

    // 結算：直接走，不問
    await Promise.all(pages.map((q) => waitResult(q)));
    // 結果資料到了，面板還要等防誤觸的時間才出現；量的是面板出現之後的畫面
    await Promise.all(
      pages.map((q) => expect(q.getByTestId('result')).toBeVisible({ timeout: 15_000 })),
    );
    await expect(r.getByTestId('dialog')).toBeHidden();
    for (const [i, q] of pages.entries()) {
      await layoutClean(q, testInfo, `result@${name(i)}`, RESULT_KNOWN);
    }
    // 第 1 頁剛才按「回大廳」走了，量留下來看結算的三頁
    for (const [i, q] of pages.entries()) {
      if (i > 0) await linkInCorner(q, `result@${name(i)}`);
    }
    const q = pages[1];
    if (q === undefined) throw new Error('沒有頁面');
    await q.getByTestId('lobby-link').click();
    await expect(q.getByTestId('dialog')).toBeHidden();
    await expect(q).toHaveURL(/\/#memory-rush$/);
  } finally {
    await Promise.all(contexts.map((c) => c.close()));
  }
});
