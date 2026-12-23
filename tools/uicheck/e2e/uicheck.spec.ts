// 在真的 Chromium 裡擺出各種版面，確認每條規則抓得到、乾淨的版面不誤報（README「自測」）。
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { checkUi, expectUiClean, VIEWPORTS, viewportOptions } from '../src/index';
import type { CheckOptions, Violation } from '../src/index';

const phone = VIEWPORTS[0]!; // 844×390，最窄的手機橫向
test.use(viewportOptions(phone));

const NOTICE =
  '<p data-testid="disclaimer" style="position:absolute;left:8px;bottom:8px;margin:0;font-size:13px">純積分，無儲值、無兌換</p>';

async function show(page: Page, body: string, withNotice = true): Promise<void> {
  await page.setContent(
    `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1">` +
      `<style>body{margin:0;font:16px/1.4 sans-serif}.b{position:absolute;width:48px;height:48px;padding:0}</style>` +
      `</head><body>${body}${withNotice ? NOTICE : ''}</body></html>`,
  );
}

async function check(page: Page, opts?: CheckOptions): Promise<readonly Violation[]> {
  return (await checkUi(page, opts)).violations;
}

const rules = (vs: readonly Violation[]): string[] => vs.map((v) => v.rule).sort();

const CLEAN = `
  <button class="b" style="left:16px;top:16px">開始</button>
  <button class="b" style="left:80px;top:16px">設定</button>
  <div data-testid="score" style="position:absolute;left:16px;top:100px;font-size:14px">分數 120</div>`;

test('乾淨的版面沒有違規', async ({ page }) => {
  await show(page, CLEAN);
  expect(await check(page)).toEqual([]);
});

test('重疊：兩個元件交疊，報出交疊的大小', async ({ page }) => {
  await show(
    page,
    `<div data-testid="balance" style="position:absolute;left:16px;top:16px;width:120px;height:24px">積分 300</div>
     <div data-testid="timer" style="position:absolute;left:100px;top:20px;width:80px;height:24px">00:30</div>`,
  );
  const vs = await check(page);
  expect(rules(vs)).toEqual(['overlap']);
  expect(vs[0]!.detail).toContain('36×20');
  expect(`${vs[0]!.target} ${vs[0]!.other ?? ''}`).toContain('timer');
});

test('超出畫面：報出哪一邊超出多少', async ({ page }) => {
  await show(page, '<button class="b" style="left:820px;top:16px">下一局</button>');
  const vs = await check(page);
  expect(rules(vs)).toEqual(['offscreen']);
  expect(vs[0]!.detail).toContain('右 24');
});

test('觸控目標小於 44×44', async ({ page }) => {
  await show(
    page,
    '<button style="position:absolute;left:16px;top:16px;width:30px;height:30px;padding:0;font-size:14px">×</button>',
  );
  const vs = await check(page);
  expect(rules(vs)).toEqual(['touch-target']);
  expect(vs[0]!.detail).toContain('30×30');
});

test('兩個互動元件間距小於 8', async ({ page }) => {
  await show(
    page,
    '<button class="b" style="left:16px;top:16px">押</button><button class="b" style="left:68px;top:16px">停</button>',
  );
  const vs = await check(page);
  expect(rules(vs)).toEqual(['spacing']);
  expect(vs[0]!.detail).toContain('間距 4');
});

test('字級：直接設小字與用 transform 縮小的字都抓得到', async ({ page }) => {
  await show(
    page,
    `<div data-testid="hint" style="position:absolute;left:16px;top:16px;font-size:10px">小字</div>
     <div style="position:absolute;left:16px;top:60px;font-size:16px;transform:scale(.5);transform-origin:0 0">縮小的字</div>`,
  );
  const vs = await check(page);
  expect(rules(vs)).toEqual(['font-size', 'font-size']);
  expect(vs.map((v) => v.detail).join(' ')).toMatch(/字級 10 px[\s\S]*字級 8 px/);
});

test('遮罩蓋住聲明與按鈕：聲明與命中檢查都報，並說出被誰蓋住', async ({ page }) => {
  await show(
    page,
    `<button class="b" style="left:16px;top:16px">下注</button>
     <div class="scrim" style="position:fixed;inset:0;background:rgba(0,0,0,.6);z-index:10"></div>
     <div data-testid="result-panel" style="position:fixed;left:200px;top:80px;width:400px;height:200px;background:#222;color:#fff;z-index:11">
       結算 <button class="b" style="position:static">下一局</button></div>`,
  );
  const vs = await check(page);
  expect(rules(vs)).toEqual(['notice', 'occluded']);
  expect(vs.find((v) => v.rule === 'notice')!.detail).toContain('div.scrim');
  expect(vs.find((v) => v.rule === 'occluded')!.target).toContain('下注');
});

test('透明的上層沒設 pointer-events: none 時，底下的按鈕算被蓋住', async ({ page }) => {
  await show(
    page,
    `<button class="b" style="left:16px;top:16px">暫停</button>
     <div data-testid="overlay" style="position:absolute;inset:0"></div>`,
  );
  const vs = await check(page, { rules: ['occluded'] });
  expect(rules(vs)).toEqual(['occluded']);
  expect(vs[0]!.detail).toContain('overlay');
});

test('遊戲場與 HUD 疊在一起（HUD 不吃點擊、按鈕吃）：不算重疊也不算被蓋', async ({ page }) => {
  await show(
    page,
    `<canvas data-testid="field" width="844" height="390" style="position:absolute;inset:0;width:100%;height:100%"></canvas>
     <div data-testid="hud" style="position:absolute;inset:0;pointer-events:none">
       <button class="b" style="left:16px;top:16px;pointer-events:auto">暫停</button>
       <div data-testid="score" style="position:absolute;right:16px;top:16px;font-size:14px">分數 0</div>
     </div>`,
  );
  expect(await check(page)).toEqual([]);
});

test('對話框開著：背後 inert 與 aria-hidden 的元件不收，對話框自己的元件照常檢查（#122）', async ({
  page,
}) => {
  await show(
    page,
    `<main inert>
       <button class="b" style="left:16px;top:16px">下注</button>
       <div data-testid="balance" style="position:absolute;left:80px;top:16px;font-size:14px">積分 300</div>
     </main>
     <div aria-hidden="true"><button class="b" style="left:16px;top:120px">設定</button></div>
     <div class="scrim" style="position:fixed;inset:0;background:rgba(0,0,0,.6);z-index:10"></div>
     <div role="dialog" data-testid="confirm" style="position:fixed;left:200px;top:80px;width:400px;height:200px;background:#222;color:#fff;z-index:11">
       確定離開？<button class="b" style="left:16px;top:120px">確定</button><button class="b" style="left:68px;top:120px">取消</button></div>`,
  );
  // 聲明在背後被遮罩蓋住是另一回事（不在這裡測），只跑元件的規則
  const vs = await check(page, {
    rules: ['occluded', 'overlap', 'spacing', 'touch-target', 'offscreen'],
  });
  expect(rules(vs)).toEqual(['spacing']);
  expect(`${vs[0]!.target} ${vs[0]!.other ?? ''}`).toContain('確定');
  // 對照：同一個畫面拿掉 inert 與 aria-hidden，背後的兩顆按鈕算被遮罩蓋住
  await page.evaluate(() => {
    document.querySelector('main')!.removeAttribute('inert');
    document.querySelector('[aria-hidden]')!.removeAttribute('aria-hidden');
  });
  const all = await check(page, { rules: ['occluded'] });
  expect(rules(all)).toEqual(['occluded', 'occluded']);
});

test('聲明：沒有就報', async ({ page }) => {
  await show(page, CLEAN, false);
  const vs = await check(page);
  expect(rules(vs)).toEqual(['notice']);
  expect(vs[0]!.detail).toContain('找不到');
});

test('聲明：透明度 0 算看不見', async ({ page }) => {
  await show(
    page,
    `${CLEAN}<p style="position:absolute;left:8px;bottom:8px;margin:0;font-size:13px;opacity:0">純積分，無儲值、無兌換</p>`,
    false,
  );
  const vs = await check(page);
  expect(rules(vs)).toEqual(['notice']);
  expect(vs[0]!.detail).toContain('看不見');
});

test('聲明：超出畫面', async ({ page }) => {
  await show(
    page,
    `${CLEAN}<p data-testid="disclaimer" style="position:absolute;left:8px;bottom:-30px;margin:0;font-size:13px">純積分，無儲值、無兌換</p>`,
    false,
  );
  const vs = await check(page);
  expect(rules(vs)).toEqual(['notice', 'offscreen']);
  expect(vs.find((v) => v.rule === 'notice')!.detail).toContain('下');
});

test('聲明：只有 aria-label 帶整句的小膠囊也算', async ({ page }) => {
  await show(
    page,
    `${CLEAN}<div role="note" aria-label="純積分，無儲值、無兌換" style="position:absolute;right:8px;top:8px;font-size:12px;padding:4px 8px;border-radius:99px;background:#333;color:#fff">純積分</div>`,
    false,
  );
  const { violations, snapshot } = await checkUi(page);
  expect(violations).toEqual([]);
  expect(snapshot.notice?.label).toContain('純積分，無儲值、無兌換');
});

test('聲明：字被拆成好幾段、前面還有給讀屏軟體的隱藏副本，仍找到看得見的那份', async ({ page }) => {
  await show(
    page,
    `${CLEAN}<span style="position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0,0,0,0)">純積分，無儲值、無兌換</span>
     <p style="position:absolute;left:8px;bottom:8px;margin:0;font-size:13px">純積分，<b>無儲值</b>、無兌換</p>`,
    false,
  );
  const { violations, snapshot } = await checkUi(page);
  expect(violations).toEqual([]);
  expect(snapshot.notice?.label.startsWith('p')).toBe(true);
});

test('豁免只免掉指定的規則；rules 只跑指定的規則', async ({ page }) => {
  await show(
    page,
    `<div data-testid="balance" style="position:absolute;left:16px;top:16px;width:120px;height:24px">積分 300</div>
     <div data-testid="timer" style="position:absolute;left:100px;top:20px;width:80px;height:24px;font-size:10px">00:30</div>`,
  );
  const ignore = [
    { selector: '[data-testid="timer"]', rules: ['overlap'] as const, reason: '自測' },
  ];
  expect(rules(await check(page, { ignore }))).toEqual(['font-size']);
  expect(await check(page, { ignore, rules: ['overlap', 'notice'] })).toEqual([]);
});

test('expectUiClean：有違規就丟錯，並附上報告與標記截圖', async ({ page }, testInfo) => {
  await show(
    page,
    '<button class="b" style="left:16px;top:16px;width:30px;height:30px">×</button>',
  );
  await expect(expectUiClean(page, testInfo, 'small', {})).rejects.toThrow(/touch-target/);
  const names = testInfo.attachments.map((a) => a.name);
  expect(names).toEqual(['uicheck-small.json', 'uicheck-small.png']);
  expect(await page.locator('#__uicheck_marks__').count()).toBe(0);
});
