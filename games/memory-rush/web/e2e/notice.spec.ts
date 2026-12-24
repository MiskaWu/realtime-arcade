// L4：純積分聲明（憲法第 12 條、D-2026-12-08-G0-02；conformance-pending 的 points-only-notice 由這條守住）。
// 元件規格在 platform/web/ui-kit/design/screens-and-states.md §4：大廳一行短句、遊戲中左上角膠囊（點開展開完整句，
// 收合時讀屏也讀短句）、結算與驗牌一段完整句。結算與驗牌要打完一局，放在 verify-seed.spec.ts 一起驗。
import { expect, test } from '@playwright/test';
import { Phase, joinGame, openGame, waitPhase } from './helpers';

/** L4 比對用的短句（screens-and-states.md §4：「以短句為準」）。 */
const NOTICE = '純積分，無儲值、無兌換';
const NOTICE_FULL =
  '這裡的遊戲只使用遊戲內積分：不能儲值、不能兌換成現金或任何有價物，也不能轉讓。';

test('大廳：一行純積分聲明，說明寫出按住連射、拖曳瞄準', async ({ page }) => {
  await openGame(page);
  const lobby = page.locator('.lobby');
  await expect(lobby.getByTestId('points-only-notice')).toHaveText(NOTICE);
  await expect(lobby.getByTestId('points-only-notice')).toBeVisible();
  // #69：玩家在大廳就知道怎麼操作
  await expect(lobby.locator('.hint').first()).toContainText('按住連射、拖曳瞄準');
});

test('遊戲中：左上角的膠囊，點開展開完整句', async ({ page }) => {
  await joinGame(page, 'e2e-notice');
  await waitPhase(page, Phase.Playing);
  const pill = page.locator('.hud').getByTestId('points-only-notice');
  await expect(pill).toBeVisible();
  await expect(pill).toHaveText('純積分');
  await expect(pill).toHaveAttribute('aria-label', NOTICE);
  await expect(pill).toHaveAttribute('aria-expanded', 'false');
  // 膠囊在左上角，不和回大廳膠囊疊在一起
  const box = await pill.boundingBox();
  const back = await page.locator('.lobby-link').boundingBox();
  const vp = page.viewportSize();
  if (box === null || back === null || vp === null) throw new Error('量不到聲明或回大廳膠囊');
  expect(box.x + box.width).toBeLessThan(vp.width / 4);
  expect(box.y + box.height).toBeLessThan(vp.height / 4);
  const overlap =
    box.x < back.x + back.width &&
    back.x < box.x + box.width &&
    box.y < back.y + back.height &&
    back.y < box.y + box.height;
  expect(overlap, '聲明和回大廳膠囊疊在一起').toBe(false);

  await pill.click();
  await expect(pill).toHaveAttribute('aria-expanded', 'true');
  await expect(pill).toHaveText(NOTICE_FULL);
  await pill.click();
  await expect(pill).toHaveText('純積分');
});
