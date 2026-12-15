// E4 導覽與角色：每個角色看得到的項目；不能調整的角色看不到「調整積分」並寫明原因。
import { ACCOUNTS, expect, findPlayer, openAs, test, type Who } from './gm';

const CASES: readonly { who: Who; views: readonly string[]; blocked: string }[] = [
  { who: 'ops', views: ['player', 'requests', 'audit'], blocked: '' },
  { who: 'sup', views: ['player', 'requests'], blocked: '' },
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
  for (const v of ['requests', 'audit', 'player'] as const) {
    await page.click(`#nav-${v}`);
    await expect(page.locator(`#view-${v}`)).toBeVisible();
    await expect(page.locator(`#nav-${v}`)).toHaveAttribute('aria-current', 'page');
    for (const other of ['player', 'requests', 'audit'].filter((o) => o !== v)) {
      await expect(page.locator(`#view-${other}`)).toBeHidden();
      await expect(page.locator(`#nav-${other}`)).not.toHaveAttribute('aria-current', 'page');
    }
  }
});
