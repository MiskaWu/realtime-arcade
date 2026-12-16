// 自訂玩家種子（game-rules §2.3 第 1 點、§2.4；docs/acceptance/c-slots-custom-seed.md S6）：紀錄頁的換種子區可以填自己的玩家種子。
import { expect, test } from '@playwright/test';
import { open } from './helpers';

const CUSTOM = 'my_custom-seed1';

test('填自己的玩家種子換種子：送出的是填的；格式不對、伺服器看過的擋下並說原因，重新整理後還記得', async ({
  page,
}) => {
  await open(page);
  await page.click('button.rec');
  const box = page.locator('.seedbox');
  const input = box.getByLabel('下一期的玩家種子');
  const hint = box.locator('.csh');
  const reseed = box.locator('.reseed');
  await expect(input).toHaveValue('');
  await expect(reseed).toHaveAttribute('aria-disabled', 'false');

  // 格式不對：欄位下方說原因，換種子鍵停用，按了也不送出
  await input.fill('a b');
  await expect(hint).toHaveText(/^只能用英文字母/);
  await expect(input).toHaveAttribute('aria-invalid', 'true');
  await expect(reseed).toHaveAttribute('aria-disabled', 'true');
  // 停用的鍵 Playwright 不會去點（aria-disabled）：強制點一下，確認按了也不送出
  await reseed.click({ force: true });
  await expect(box).not.toContainText('上一期公開的伺服器種子');

  // 好猜的自訂種子：多一句說哪裡好猜，換種子鍵照樣能按（game-rules §2.4；擁有者 2026-12-17：提醒、不擋）
  await input.fill('12345678');
  await expect(hint).toContainText('全是數字，很好猜');
  await expect(hint).toContainText('每一期都要換一個');
  await expect(input).toHaveAttribute('aria-invalid', 'false');
  await expect(reseed).toHaveAttribute('aria-disabled', 'false');

  // 合格的自訂種子：提示每一期都要換，送出的是填的，送出後欄位清空
  await input.fill(CUSTOM);
  await expect(hint).not.toContainText('很好猜');
  await expect(hint).toContainText('每一期都要換一個');
  await expect(input).toHaveAttribute('aria-invalid', 'false');
  await expect(reseed).toHaveAttribute('aria-disabled', 'false');
  await reseed.click();
  await expect(box).toContainText('上一期公開的伺服器種子');
  await expect(box.locator('.now')).toContainText(CUSTOM);
  await expect(input).toHaveValue('');

  // 同一個再填一次：伺服器看過，請玩家換一個
  await input.fill(CUSTOM);
  await expect(hint).toContainText('請換一個');
  await expect(reseed).toHaveAttribute('aria-disabled', 'true');

  // 留空再換一次（隨機產生），重新整理後這一頁已經不記得那一期，送出過的清單還記得
  await input.fill('');
  await reseed.click();
  await expect(box.locator('.now')).not.toContainText(CUSTOM);
  await page.reload();
  await page.waitForSelector('button.spin:not([aria-disabled="true"])');
  await page.click('button.rec');
  await input.fill(CUSTOM);
  await expect(hint).toContainText('請換一個');
  await expect(reseed).toHaveAttribute('aria-disabled', 'true');
});
