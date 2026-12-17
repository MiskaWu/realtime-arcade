// L4：驗算面板（docs/acceptance/h-verify.md V5）。實際打開面板、按「驗算這一局」，在瀏覽器裡用公開的種子重算。
// 一局照常玩完要看到「相符」；伺服器送來的牌被換掉一張（在瀏覽器和伺服器之間改掉發牌訊息）要看到「不符」，並框出那張牌。
import { expect, test } from '@playwright/test';
import { betBanker, joinAtRoundStart, swapBankerSecond, waitLanded, waitPhase } from './helpers';

test('玩完一局，從「紀錄」打開那一局驗算：四項都相符', async ({ page }) => {
  await joinAtRoundStart(page);
  await betBanker(page);
  await waitPhase(page, 'result');

  await page.getByTestId('records').click();
  const panel = page.getByTestId('verify-panel');
  await expect(panel.getByRole('heading', { name: '最近的局' })).toBeFocused();
  // 自己的結算到了才是「可驗算」（還沒到是「結算未到」）
  const row = panel.locator('.rows button').filter({ hasText: '可驗算' }).first();
  await expect(row).toContainText(/你 [+−][\d,]+|不輸不贏/);
  await row.click();
  await panel.getByRole('button', { name: '驗算這一局' }).click();

  const verdict = panel.getByTestId('verdict');
  await expect(verdict).toContainText('相符');
  await expect(verdict).toContainText('牌、勝負和你的派彩，都和用公開種子重算的相同。');
  await expect(panel.locator('.steps > li')).toHaveCount(4);
  await expect(panel.locator('.steps .mk.ok')).toHaveCount(4);
  await expect(panel.locator('.steps')).toContainText('1 注照賠率都對');

  // 算式收起；按那一項（整列是按鈕，右邊寫「看怎麼算」）只展開那一項
  await panel
    .locator('[data-key=deal]')
    .getByRole('button', { name: /看怎麼算/ })
    .click();
  await expect(panel.locator('[data-key=deal] .dt')).toBeVisible();
  await expect(panel.locator('[data-key=commit] .dt')).toHaveCount(0);

  // Esc 關閉，焦點回到「紀錄」
  await page.keyboard.press('Escape');
  await expect(panel).toBeHidden();
  await expect(page.getByTestId('records')).toBeFocused();
});

// 不符的局在最小的視窗（手機橫放 844×390，tools/uicheck 的 phoneLandscapeS）上驗：結論與四項都要在第一屏，不用往下捲
// （介面審查 2026-12-15：原本承諾、勝負、派彩三項要捲才看得到）。
test.describe('手機橫放小螢幕', () => {
  test.use({ viewport: { width: 844, height: 390 }, hasTouch: true, isMobile: true });

  test('伺服器送來的牌被換掉一張：按路單打開那一局驗算，看到「不符」、後果與那張牌，四項都在第一屏', async ({
    page,
  }) => {
    const swap = await swapBankerSecond(page);
    await joinAtRoundStart(page);
    swap.arm();
    await waitPhase(page, 'result');
    await waitLanded(page);
    expect(swap.swapped()).toBe(true);

    const road = page.locator('.top button.dots');
    await expect(road).toBeEnabled();
    await road.click();
    const panel = page.getByTestId('verify-panel');
    await panel.getByRole('button', { name: '驗算這一局' }).click();

    const verdict = panel.getByTestId('verdict');
    await expect(verdict).toContainText('不符');
    await expect(verdict).toContainText('莊的第 2 張被換過');
    // 結論寫出後果：只有畫面上的牌被改，公布的勝負與種子算的相同
    await expect(verdict).toContainText('勝負沒有變');
    // 不符的排第一；畫面上的與種子算的各框出一張
    const first = panel.locator('.steps > li').first();
    await expect(first).toHaveAttribute('data-key', 'deal');
    await expect(first.locator('.mk')).toHaveText('不符');
    await expect(first.locator('.cd.dif:visible')).toHaveCount(2);
    // 框起來的牌字要完整：曾因類名和「關閉」撞名，吃到按鈕的左右留白，花色被裁掉一半（L-817）
    for (const card of await first.locator('.cd.dif:visible').all()) {
      const fit = await card.evaluate((e) => ({ sw: e.scrollWidth, cw: e.clientWidth }));
      expect(fit.sw).toBeLessThanOrEqual(fit.cw);
    }
    // 承諾還是相符：伺服器沒換種子，是牌在路上被改了
    await expect(panel.locator('[data-key=commit] .mk')).toHaveText('相符');

    // 第一屏：沒有捲動，結論與四項的底都在捲動區裡
    const scr = panel.locator('.scr');
    expect(await scr.evaluate((e) => e.scrollTop)).toBe(0);
    const area = await scr.boundingBox();
    if (area === null) throw new Error('面板沒有畫出來');
    const bottom = area.y + area.height;
    const boxes = [verdict, ...(await panel.locator('.steps > li').all())];
    expect(boxes).toHaveLength(5);
    for (const b of boxes) {
      const box = await b.boundingBox();
      if (box === null) throw new Error('看不到');
      expect(box.y + box.height).toBeLessThanOrEqual(bottom);
    }
  });
});
