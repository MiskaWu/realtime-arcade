// 閒置時的主畫面版面（L-1601）：預備站設定下各款都載入，每種尺寸量主畫面不超出視窗、上列元件兩兩不重疊、招牌的字不超出自己的框。
// 播放中的版面由各款按到追加流程的 spec 量（第三款 hold.spec.ts）。新增一款就在清單加一列。
import { expect, test } from '@playwright/test';
import { layout, open } from '../helpers';

for (const title of ['neon-orchard', 'neon-quarry', 'neon-geode', 'neon-glacier', 'neon-hive']) {
  test(`${title} 閒置時版面不超出、上列不重疊、招牌不被切`, async ({ page }) => {
    await open(page, `?title=${title}`);
    const l = await layout(page);
    expect(l.outside).toEqual([]);
    expect(l.headerHits).toEqual([]);
    expect(l.signCut).toBeLessThanOrEqual(0);
  });
}

// 直拿時只有接管主鍵的款式（播放中會出現「略過全部」）從閒置就替它留一列；停輪後的短演出（蜂巢）不出現那顆鍵，
// 留了就是白空一列。留不留跟著播放的 takeover 走，不跟「有沒有追加流程」走。
for (const [title, reserve] of [
  ['neon-geode', true],
  ['neon-glacier', true],
  ['neon-hive', false],
] as const) {
  test(`${title} 直拿時${reserve ? '' : '不'}替「略過全部」留位置`, async ({ page }) => {
    const v = page.viewportSize();
    test.skip(v === null || v.width >= v.height, '只量直拿');
    await open(page, `?title=${title}`);
    const after = await page
      .locator('.bet')
      .evaluate((e) => getComputedStyle(e, '::after').content);
    expect(after !== 'none' && after !== 'normal').toBe(reserve);
  });
}

// 說明頁捲到底，最後一行和捲動區的底緣要留一段空（UX 審查：橫放時最後一句貼著底緣、看起來被切掉一半）。
// 捲動區沒有下內距時，捲到底最後一行只離底緣 1px；留的空至少半行字高。
for (const title of ['neon-orchard', 'neon-quarry', 'neon-geode', 'neon-glacier', 'neon-hive']) {
  test(`${title} 說明頁捲到底，最後一行不貼底緣`, async ({ page }) => {
    await open(page, `?title=${title}`);
    await page.click('button.help');
    const gap = await page.locator('section.sheet .cols').evaluate((c) => {
      c.scrollTop = c.scrollHeight;
      const lines = [...c.querySelectorAll<HTMLElement>('p, li, td, th')].filter(
        (e) => e.offsetParent !== null,
      );
      const bottom = Math.max(...lines.map((e) => e.getBoundingClientRect().bottom));
      const lineHeight = parseFloat(getComputedStyle(c).fontSize);
      return (c.getBoundingClientRect().bottom - bottom) / lineHeight;
    });
    expect(gap).toBeGreaterThanOrEqual(0.5);
  });
}
