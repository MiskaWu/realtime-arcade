// L4：驗算面板（docs/acceptance/h-verify.md V5）。實際打開面板、按「驗算這一局」，在瀏覽器裡用公開的種子重算。
// 一局照常玩完要看到「相符」；伺服器送來的牌被換掉一張（在瀏覽器和伺服器之間改掉發牌訊息）要看到「不符」，並框出那張牌。
import { expect, test } from '@playwright/test';
import { betBanker, joinAtRoundStart, swapBankerSecond, waitPhase } from './helpers';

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

  // 算式收起；按「看算式」只展開那一項
  await panel.locator('[data-key=deal]').getByRole('button', { name: '看算式' }).click();
  await expect(panel.locator('[data-key=deal] .dt')).toBeVisible();
  await expect(panel.locator('[data-key=commit] .dt')).toHaveCount(0);

  // Esc 關閉，焦點回到「紀錄」
  await page.keyboard.press('Escape');
  await expect(panel).toBeHidden();
  await expect(page.getByTestId('records')).toBeFocused();
});

test('伺服器送來的牌被換掉一張：按路單打開那一局驗算，看到「不符」並框出那張牌', async ({
  page,
}) => {
  const swap = await swapBankerSecond(page);
  await joinAtRoundStart(page);
  swap.arm();
  await waitPhase(page, 'result');
  expect(swap.swapped()).toBe(true);

  const road = page.locator('.top button.dots');
  await expect(road).toBeEnabled();
  await road.click();
  const panel = page.getByTestId('verify-panel');
  await panel.getByRole('button', { name: '驗算這一局' }).click();

  const verdict = panel.getByTestId('verdict');
  await expect(verdict).toContainText('不符');
  await expect(verdict).toContainText('莊的第 2 張被換過');
  // 不符的排第一，上下兩排各框出一張
  const first = panel.locator('.steps > li').first();
  await expect(first).toHaveAttribute('data-key', 'deal');
  await expect(first.locator('.mk')).toHaveText('不符');
  await expect(first.locator('.cd.x')).toHaveCount(2);
  // 承諾還是相符：伺服器沒換種子，是牌在路上被改了
  await expect(panel.locator('[data-key=commit] .mk')).toHaveText('相符');
});
