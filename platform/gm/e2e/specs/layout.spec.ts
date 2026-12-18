// E10 版面量測：三種尺寸的玩家查詢、待決申請、稽核紀錄整頁不用左右捲；每段看得到的字對實際背景的對比到門檻。
import { expect, findPlayer, openAs, openForm, settled, SIZES, test } from './gm';
import { busyDay, fakeRush, lookUp } from './matches';
import { contrast, seedDemo, sideways } from './measure';

for (const size of SIZES) {
  test.describe(size.name, () => {
    const phone = size.width < 720;
    test.use({
      viewport: { width: size.width, height: size.height },
      isMobile: phone,
      hasTouch: phone,
    });

    test('示範身分入口：不用左右捲，對比到門檻；換人的按鈕在頂列', async ({ page, gm }) => {
      await page.goto(gm.url + '/gm/');
      await expect(page.locator('#personas .persona')).toHaveCount(4);
      // 頁首的環境標示每個尺寸都看得到（D9）
      await expect(page.locator('#env')).toBeInViewport({ ratio: 1 });
      const entry = await contrast(page);
      expect(entry.bad, `登入頁 最低 ${String(entry.min)}`).toEqual([]);
      expect(await sideways(page), '登入頁').toBe(false);
      await page.locator('#personas .persona').filter({ hasText: 'Mia' }).click();
      await expect(page.locator('#switch-list button')).toHaveCount(3);
      const bench = await contrast(page);
      expect(bench.bad, `工作台 最低 ${String(bench.min)}`).toEqual([]);
      expect(await sideways(page), '工作台').toBe(false);
      // 手機上名字與登出同一行，換人排在下一行；登出不會被擠成單獨一行
      const out = await page.locator('#signout').boundingBox();
      const name = await page.locator('#me-name').boundingBox();
      expect(out && name && Math.abs(out.y - name.y) < out.height, '登出和名字同一行').toBe(true);
    });

    // 驗收 g-gm-signin-audit SA7、SA8：「登入紀錄已滿，上次登入不準」比日期長，頁首照樣放得下
    test('登入紀錄已滿的頁首：不用左右捲，對比到門檻，登出和名字同一行', async ({ page, gm }) => {
      await page.route('**/v1/me', async (route) => {
        const r = await route.fetch();
        const me = (await r.json()) as Record<string, unknown>;
        await route.fulfill({ response: r, json: { ...me, sign_ins_full: true } });
      });
      await openAs(page, gm, 'apv');
      await expect(page.locator('#me-last')).toHaveText('登入紀錄已滿，上次登入不準');
      await expect(page.locator('#me-last')).toBeInViewport({ ratio: 1 });
      const c = await contrast(page);
      expect(c.bad, `最低 ${String(c.min)}`).toEqual([]);
      expect(await sideways(page)).toBe(false);
      const out = await page.locator('#signout').boundingBox();
      const name = await page.locator('#me-name').boundingBox();
      expect(out && name && Math.abs(out.y - name.y) < out.height, '登出和名字同一行').toBe(true);
    });

    test('登入表單：問題標在欄位下方時對比到門檻', async ({ page, gm }) => {
      await page.goto(gm.url + '/gm/');
      await openForm(page);
      await page.fill('#account', 'Ops Ming');
      await page.click('#signin button[type="submit"]');
      await expect(page.locator('#account')).toHaveAttribute('aria-invalid', 'true');
      const c = await contrast(page);
      expect(c.bad, `最低 ${String(c.min)}`).toEqual([]);
      expect(await sideways(page)).toBe(false);
    });

    test('玩家查詢、抽屜、待決申請、稽核紀錄：不用左右捲，對比到門檻', async ({ page, gm }) => {
      await seedDemo(gm);
      await openAs(page, gm, 'ops');
      await findPlayer(page, 'p-7f3a2c');
      await expect(page.locator('#adj-rows tr')).toHaveCount(4);
      const player = await contrast(page);
      expect(player.bad, `玩家查詢 最低 ${String(player.min)}`).toEqual([]);
      expect(await sideways(page), '玩家查詢').toBe(false);

      await page.click('#open-adjust');
      await page.fill('#amount', '2,000');
      await page.fill('#reason', '連線中斷補償');
      await settled(page);
      const drawer = await contrast(page, '#drawer');
      expect(drawer.bad, `抽屜 最低 ${String(drawer.min)}`).toEqual([]);
      await page.check('input[name="dir"][value="debit"]');
      await page.fill('#amount', '300');
      const debit = await contrast(page, '#drawer');
      expect(debit.bad, `抽屜（扣回） 最低 ${String(debit.min)}`).toEqual([]);
      await page.keyboard.press('Escape');

      await page.click('#nav-requests');
      await expect(page.locator('#req-list .req')).toHaveCount(2);
      const req = await contrast(page);
      expect(req.bad, `待決申請 最低 ${String(req.min)}`).toEqual([]);
      expect(await sideways(page), '待決申請').toBe(false);

      await page.click('#nav-audit');
      await expect(page.locator('#audit-rows tr').first()).toBeVisible();
      const audit = await contrast(page);
      expect(audit.bad, `稽核紀錄 最低 ${String(audit.min)}`).toEqual([]);
      expect(await sideways(page), '稽核紀錄').toBe(false);
    });

    // 驗收 g-gm-match-screen MS12
    test('局紀錄：清單、明細、標出問題與示範身分的範例，不用左右捲，對比到門檻', async ({
      page,
      gm,
    }) => {
      await fakeRush(page, busyDay);
      await openAs(page, gm, 'sup');
      const check = async (what: string): Promise<void> => {
        const c = await contrast(page);
        expect(c.bad, `${what} 最低 ${String(c.min)}`).toEqual([]);
        expect(await sideways(page), what).toBe(false);
      };
      await page.click('#nav-matches');
      await page.click('#match-go');
      await expect(page.locator('#m-reason')).toHaveAttribute('aria-invalid', 'true');
      await check('標出問題');
      await lookUp(page);
      await expect(page.locator('#match-rows tr')).toHaveCount(6);
      await check('清單');
      const wide = (id: string): Promise<boolean> =>
        page.locator(id).evaluate((el) => el.scrollWidth > el.clientWidth);
      expect(await wide('#match-wrap'), '清單的表要左右捲').toBe(false);
      await page.locator('#match-rows tr').first().locator('button').click();
      await expect(page.locator('#shot-rows tr')).toHaveCount(14);
      await check('明細');
      expect(await wide('#shot-wrap'), '明細的表要左右捲').toBe(false);
      await page.click('#signout');
      await page.locator('#personas .persona').filter({ hasText: '阿哲' }).click();
      await page.click('#nav-matches');
      await expect(page.locator('#match-blocked')).toBeVisible();
      await expect(page.locator('#match-rows tr')).toHaveCount(3);
      await check('示範身分的說明與範例清單');
      expect(await wide('#match-wrap'), '範例清單的表要左右捲').toBe(false);
      await page.locator('#match-rows tr').first().locator('button').click();
      await expect(page.locator('#shot-rows tr')).toHaveCount(14);
      await check('範例明細');
      expect(await wide('#shot-wrap'), '範例明細的表要左右捲').toBe(false);
    });

    test('核准角色展開確認步驟時：對比到門檻', async ({ page, gm }) => {
      await seedDemo(gm);
      await openAs(page, gm, 'apv');
      await page.click('#nav-requests');
      await page.locator('#req-list .req').nth(1).locator('[data-act="ask-reject"]').click();
      await expect(page.locator('#req-list .req').first().locator('[data-f="wait"]')).toBeVisible();
      const c = await contrast(page);
      expect(c.bad, `最低 ${String(c.min)}`).toEqual([]);
      expect(await sideways(page)).toBe(false);
    });
  });
}
