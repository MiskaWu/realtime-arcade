// 閒置時的主畫面版面（L-1601）：預備站設定下各款都載入，每種尺寸量主畫面不超出視窗、上列元件兩兩不重疊、招牌的字不超出自己的框。
// 播放中的版面由各款按到追加流程的 spec 量（第三款 hold.spec.ts）。新增一款就在清單加一列。
import { expect, test } from '@playwright/test';
import { layout, open } from '../helpers';

for (const title of ['neon-orchard', 'neon-quarry', 'neon-geode']) {
  test(`${title} 閒置時版面不超出、上列不重疊、招牌不被切`, async ({ page }) => {
    await open(page, `?title=${title}`);
    const l = await layout(page);
    expect(l.outside).toEqual([]);
    expect(l.headerHits).toEqual([]);
    expect(l.signCut).toBeLessThanOrEqual(0);
  });
}
