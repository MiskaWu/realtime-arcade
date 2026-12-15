// 沒有積分的遊戲（驗收 g-mr-gm-lookup ML3）：搶記憶體每局每人從頭算，沒有跨局的積分。
// 工作台不出現調整按鈕與抽屜（元素不存在，不是停用），原地顯示遊戲清單寫的說明；換回有積分的遊戲，按鈕與抽屜回到原位、照常能用。
import { expect, findPlayer, openAs, test } from './gm';

const NOTE = '這款每局每人從 1,000 起算，沒有跨局的積分可以調整。';
const PLAYER = '0c5b2f9e-7d1a-4e3b-9f2c-5a6b7c8d9e0f';

test('搶記憶體：沒有調整按鈕與抽屜，原地顯示說明；換回百家樂就回來', async ({ page, gm }) => {
  await openAs(page, gm, 'ops');
  await expect(page.locator('#game option[value="memory-rush"]')).toHaveText(
    '搶記憶體（沒有積分）',
  );
  await page.selectOption('#game', 'memory-rush');
  await expect(page.locator('#game-hint')).toHaveText('沒有跨局的積分可以調整');
  await findPlayer(page, PLAYER);
  await expect(page.locator('#p-label')).toHaveText('玩家・搶記憶體');
  await expect(page.locator('#p-kind-note')).toHaveText(NOTE);
  await expect(page.locator('#open-adjust')).toHaveCount(0);
  await expect(page.locator('#drawer')).toHaveCount(0);
  await expect(page.locator('#adjust')).toHaveCount(0);
  for (const id of ['#p-balance-box', '#p-kind-box', '#adj-part', '#adjust-blocked']) {
    await expect(page.locator(id)).toBeHidden();
  }

  await page.selectOption('#game', 'baccarat');
  await findPlayer(page, 'p-back');
  await expect(page.locator('#open-adjust')).toBeVisible();
  await expect(page.locator('#p-balance-box')).toBeVisible();
  await expect(page.locator('#adj-part')).toBeVisible();
  await page.click('#open-adjust');
  await expect(page.locator('#drawer')).toBeVisible();
  await expect(page.locator('#d-player')).toHaveText('p-back');
});

// 稽核紀錄寫出被拒的調整：對沒有積分的遊戲送調整（繞過畫面直接打 API）回 not_adjustable，紀錄頁照實列出。
test('對搶記憶體送調整：被拒，稽核紀錄寫明這款沒有積分', async ({ page, gm }) => {
  const s = await openAs(page, gm, 'ops');
  const r = await gm.call('POST', 'adjust', s.token, {
    id: 'cmd-nopoints-0001',
    game: 'memory-rush',
    player: PLAYER,
    amount: 300,
    reason: '斷線補償',
  });
  expect(r.status).toBe(200);
  expect(r.data['code']).toBe('not_adjustable');
  await page.click('#nav-audit');
  await expect(page.locator('#audit-rows tr').first()).toContainText('這款沒有跨局的積分可以調整');
});
