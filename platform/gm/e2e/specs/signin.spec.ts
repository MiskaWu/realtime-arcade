// E3 登入：格式錯誤不送出、金鑰錯一律同一句、成功進工作台、重新整理仍登入、登出、操作途中失效回到表單。
import { randomBytes } from 'node:crypto';
import type { Page } from '@playwright/test';
import { ACCOUNTS, expect, openAs, openForm, test } from './gm';

const stored = (page: Page): Promise<string | null> =>
  page.evaluate(() => sessionStorage.getItem('gm.session'));

test('格式錯誤標在欄位下方，不送出', async ({ page, gm }) => {
  let sent = 0;
  page.on('request', (r) => {
    if (r.url().endsWith('/v1/sessions')) {
      sent++;
    }
  });
  await page.goto(gm.url + '/gm/');
  await openForm(page);
  await page.fill('#account', 'Ops Ming');
  await page.fill('#key', 'short');
  await page.click('#signin button[type="submit"]');
  await expect(page.locator('#account')).toHaveAttribute('aria-invalid', 'true');
  await expect(page.locator('#account-hint')).toHaveText('帳號是小寫英數與連字號，例如 ops-ming');
  await expect(page.locator('#key')).toHaveAttribute('aria-invalid', 'true');
  await expect(page.locator('#key-hint')).toHaveText(
    '金鑰是 43 個字元（英數、- 與 _），請整段貼上',
  );
  await expect(page.locator('#account')).toBeFocused();
  expect(sent).toBe(0);
});

test('金鑰錯一律「帳號或金鑰不對」，清掉金鑰欄', async ({ page, gm }) => {
  await page.goto(gm.url + '/gm/');
  await openForm(page);
  for (const account of [ACCOUNTS.ops.id, 'no-such-account']) {
    await page.fill('#account', account);
    await page.fill('#key', randomBytes(32).toString('base64url'));
    await page.click('#signin button[type="submit"]');
    await expect(page.locator('#signin-msg')).toHaveText('帳號或金鑰不對。');
    await expect(page.locator('#key')).toHaveValue('');
    await expect(page.locator('#key')).toBeFocused();
  }
  await expect(page.locator('#bench')).toBeHidden();
});

test('登入後進工作台，重新整理仍登入；登出後分頁裡沒有權杖、權杖也失效', async ({ page, gm }) => {
  await page.goto(gm.url + '/gm/');
  await openForm(page);
  await page.fill('#account', ACCOUNTS.ops.id);
  // 貼上時常帶換行與空白，頁面要自己去掉
  await page.fill('#key', ' ' + gm.key('ops') + '\n');
  await page.click('#signin button[type="submit"]');
  await expect(page.locator('#bench')).toBeVisible();
  await expect(page.locator('#me-name')).toHaveText(ACCOUNTS.ops.name);
  await expect(page.locator('#key')).toHaveValue('');
  await expect(page.locator('#player-id')).toBeFocused();
  const saved = JSON.parse((await stored(page)) ?? 'null') as { token: string } | null;
  expect(saved?.token).toBeTruthy();

  await page.reload();
  await expect(page.locator('#bench')).toBeVisible();
  await expect(page.locator('#me-name')).toHaveText(ACCOUNTS.ops.name);

  await page.click('#signout');
  await expect(page.locator('#signin')).toBeVisible();
  await expect(page.locator('#signin-msg')).toHaveText('已登出。');
  await expect(page.locator('#account')).toBeFocused();
  expect(await stored(page)).toBeNull();
  await expect.poll(async () => (await gm.call('GET', 'me', saved?.token ?? '')).status).toBe(401);
});

test('操作途中登入失效：回到表單並說明，分頁裡的權杖清掉', async ({ page, gm }) => {
  await openAs(page, gm, 'ops');
  // 服務重開後記憶體裡的權杖都不算數，下一個請求回 401
  await gm.restart();
  await page.fill('#player-id', 'p-1');
  await page.click('#search button[type="submit"]');
  await expect(page.locator('#signin')).toBeVisible();
  await expect(page.locator('#signin-msg')).toHaveText('登入已過期，請重新登入。');
  await expect(page.locator('#account')).toBeFocused();
  await expect(page.locator('#bench')).toBeHidden();
  expect(await stored(page)).toBeNull();
});

test('重新整理時權杖已失效：直接回到表單', async ({ page, gm }) => {
  await openAs(page, gm, 'sup');
  await gm.restart();
  await page.reload();
  await expect(page.locator('#signin')).toBeVisible();
  await expect(page.locator('#bench')).toBeHidden();
  expect(await stored(page)).toBeNull();
});
