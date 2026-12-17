// E4 導覽與角色：每個角色看得到的項目；不能調整的角色看不到「調整積分」並寫明原因。
import { ACCOUNTS, expect, findPlayer, openAs, test, type Who } from './gm';

const CASES: readonly { who: Who; views: readonly string[]; blocked: string }[] = [
  { who: 'ops', views: ['player', 'matches', 'requests', 'audit'], blocked: '' },
  { who: 'sup', views: ['player', 'matches', 'requests'], blocked: '' },
  {
    who: 'apv',
    views: ['player', 'requests', 'audit'],
    blocked: '核准角色不能提出調整：提出與核准由不同的人做。',
  },
  { who: 'view', views: ['player'], blocked: '你的角色只能查詢，不能調整。' },
];

for (const c of CASES) {
  test(`${ACCOUNTS[c.who].role}：導覽 ${String(c.views.length)} 項${c.blocked ? '，不能調整' : '，可以調整'}`, async ({
    page,
    gm,
  }) => {
    await openAs(page, gm, c.who);
    await expect(page.locator('#me-name')).toHaveText(ACCOUNTS[c.who].name);
    const shown = await page
      .locator('.nav-item:visible')
      .evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset['view']));
    expect(shown).toEqual(c.views);
    await findPlayer(page, 'p-roles');
    if (c.blocked) {
      await expect(page.locator('#open-adjust')).toBeHidden();
      await expect(page.locator('#adjust-blocked')).toHaveText(c.blocked);
    } else {
      await expect(page.locator('#open-adjust')).toBeVisible();
      await expect(page.locator('#adjust-blocked')).toBeHidden();
    }
  });
}

test('切換導覽：只顯示選中的那一頁，導覽標出目前在哪', async ({ page, gm }) => {
  await openAs(page, gm, 'ops');
  for (const v of ['matches', 'requests', 'audit', 'player'] as const) {
    await page.click(`#nav-${v}`);
    await expect(page.locator(`#view-${v}`)).toBeVisible();
    await expect(page.locator(`#nav-${v}`)).toHaveAttribute('aria-current', 'page');
    for (const other of ['player', 'matches', 'requests', 'audit'].filter((o) => o !== v)) {
      await expect(page.locator(`#view-${other}`)).toBeHidden();
      await expect(page.locator(`#nav-${other}`)).not.toHaveAttribute('aria-current', 'page');
    }
  }
});

// 識別碼和服務的格式檢查相同：不合格式的在頁面上就擋下、寫明原因，不送出查詢（lessons L-1315）。
test('玩家識別碼不合格式：寫明原因、不送出查詢', async ({ page, gm }) => {
  await openAs(page, gm, 'ops');
  let asked = 0;
  page.on('request', (r) => {
    if (r.url().includes('/v1/players/')) {
      asked++;
    }
  });
  for (const id of ['a b', '.', '..']) {
    await page.fill('#player-id', id);
    await page.click('#search button[type="submit"]');
    await expect(page.locator('#player-hint')).toHaveText(
      '識別碼是 1 到 128 個英數字或 . _ : -，不含空白，也不能只有 . 或 ..',
    );
  }
  expect(asked).toBe(0);
  await findPlayer(page, 'p-ok');
});
