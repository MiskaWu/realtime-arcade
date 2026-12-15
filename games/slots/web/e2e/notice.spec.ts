// 純積分聲明（憲法、D-2026-12-08-G0-02；conformance-pending 的 points-only-notice）：主畫面、說明、紀錄與停止畫面都看得到。
import { expect, test } from '@playwright/test';
import { open } from './helpers';

const NOTICE = '純積分遊戲：無儲值、無兌換';

test('主畫面、說明與紀錄都有純積分聲明', async ({ page }) => {
  await open(page);
  await expect(page.getByTestId('points-only-notice')).toHaveText(NOTICE);
  await page.click('button.help');
  await expect(page.locator('.sheet[aria-label="說明"] .notice')).toHaveText(NOTICE);
  await page.click('.sheet[aria-label="說明"] header button');
  await page.click('button.rec');
  await expect(page.locator('.hist .notice')).toHaveText(NOTICE);
});

test('停止畫面也有：同一個玩家在另一個分頁打開，原本的分頁停下來', async ({ context }) => {
  const first = await context.newPage();
  await open(first);
  const second = await context.newPage();
  await open(second);
  const stop = first.locator('.stop');
  await expect(stop).toBeVisible();
  await expect(stop.locator('h2')).toHaveText('已在其他地方開啟');
  await expect(stop.locator('.notice')).toHaveText(NOTICE);
});
