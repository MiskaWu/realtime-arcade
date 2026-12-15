// E11 README 與驗收條件 O10 的截圖（make gm-shots；不屬於 L4）：寫進 platform/gm/screens/。
// 示範身分入口（登入頁、Mia 送出申請、換成老周核准）、登入表單（問題標在欄位下方）、玩家查詢、抽屜（填好會成為申請的一筆）、待決申請（核准角色展開第一筆的確認）、稽核紀錄，各三種尺寸。
import { fileURLToPath } from 'node:url';
import { expect, findPlayer, openAs, openForm, settled, SIZES, test } from './gm';
import { seedDemo } from './measure';

const out = fileURLToPath(new URL('../../screens/', import.meta.url));

for (const size of SIZES) {
  test.describe(size.name, () => {
    const phone = size.width < 720;
    test.use({
      viewport: { width: size.width, height: size.height },
      isMobile: phone,
      hasTouch: phone,
    });

    test('截圖', async ({ page, gm }) => {
      const shot = async (name: string, fullPage: boolean): Promise<void> => {
        await settled(page);
        await page.evaluate(() => {
          window.scrollTo(0, 0);
        });
        await page.screenshot({ path: `${out}${name}-${size.name}.png`, fullPage });
      };
      // 示範身分入口（驗收 g-gm-demo-entry D7）：登入頁、Mia 送出申請、換成老周核准
      await page.goto(gm.url + '/gm/');
      await expect(page.locator('#personas .persona')).toHaveCount(4);
      await shot('gm-demo-signin', true);
      await page.locator('#personas .persona').filter({ hasText: 'Mia' }).click();
      await findPlayer(page, 'p-1024');
      await page.click('#open-adjust');
      await page.fill('#amount', '5000');
      await page.fill('#reason', '週末活動獎勵');
      await page.click('#adjust-submit');
      await expect(page.locator('#result-title')).toContainText('已送出申請');
      await shot('gm-demo-request', false);
      await page.keyboard.press('Escape');
      await page.locator('#switch-list button').filter({ hasText: '老周' }).click();
      await expect(page.locator('#me-name')).toHaveText('老周');
      await page.locator('#req-list .req').first().locator('[data-act="ask-approve"]').click();
      await page
        .locator('#req-list .req')
        .first()
        .locator('[data-f="note-input"]')
        .fill('活動名單對過');
      await shot('gm-demo-approve', true);
      await page.click('#signout');

      await openForm(page);
      await page.fill('#account', 'Ops Ming');
      await page.click('#signin button[type="submit"]');
      await expect(page.locator('#account')).toHaveAttribute('aria-invalid', 'true');
      await shot('gm-console-signin', true);

      await seedDemo(gm);
      await openAs(page, gm, 'ops');
      await findPlayer(page, 'p-7f3a2c');
      await shot('gm-ops-player', true);
      await page.click('#open-adjust');
      await page.fill('#amount', '2，000');
      await page.fill('#reason', '連線中斷補償');
      await shot('gm-ops-drawer', false);
      await page.keyboard.press('Escape');

      await page.click('#signout');
      await openAs(page, gm, 'apv');
      await page.click('#nav-requests');
      await page.locator('#req-list .req').first().locator('[data-act="ask-approve"]').click();
      await expect(
        page.locator('#req-list .req').first().locator('[data-f="confirm-text"]'),
      ).toContainText('核准後');
      await shot('gm-ops-requests', true);
      await page.click('#nav-audit');
      await expect(page.locator('#audit-rows tr').first()).toBeVisible();
      await shot('gm-ops-audit', !phone);
    });
  });
}
