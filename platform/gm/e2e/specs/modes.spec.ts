// GM 分成正式與示範兩份時這一側的頁面（docs/acceptance/g-gm-split-modes.md SM6）：
// 只正式的登入頁最上面一顆「用示範身分進入」帶到示範那一份、不載示範人物，帳號＋金鑰的表單直接展開；
// 只示範的登入頁只有示範人物，點一位就進工作台，遊戲清單沒有示範帳本。兩種都不能出現錯誤訊息或腳本例外。
import type { Page } from '@playwright/test';
import { ACCOUNTS, expect, findPlayer, test } from './gm';

/** 登入頁的錯誤或提示訊息：開頁時一則都不該出現。 */
const noAlerts = async (page: Page): Promise<void> => {
  await expect(page.locator('[role="alert"]:visible')).toHaveCount(0);
};

test.describe('只正式', () => {
  test.use({ mode: 'official' });

  test('預備站：最上面帶到示範那一份，帳號＋金鑰直接填、登得進去', async ({ page, gm }) => {
    const asked: string[] = [];
    page.on('request', (r) => asked.push(new URL(r.url()).pathname));
    await page.goto(gm.url + '/gm/');
    const link = page.locator('#demo-link');
    await expect(link).toBeVisible();
    await expect(link).toHaveText('用示範身分進入');
    await expect(link).toHaveAttribute('href', '/gm-demo/');
    await expect(page.locator('#personas')).toHaveCount(0);
    await expect(page.locator('#headline')).toHaveText('用帳號與金鑰登入');
    await expect(page.locator('#account')).toBeVisible();
    await noAlerts(page);
    expect(
      asked.filter((p) => p.includes('/demo/')),
      '只正式不該去拿示範人物',
    ).toEqual([]);

    await page.fill('#account', ACCOUNTS.ops.id);
    await page.fill('#key', gm.key('ops'));
    await page.click('#signin button[type="submit"]');
    await expect(page.locator('#bench')).toBeVisible();
    await expect(page.locator('#me-name')).toHaveText(ACCOUNTS.ops.name);
    await page.click('#signout');
    await expect(page.locator('#account')).toBeFocused();
    await expect(page.locator('#signin-msg')).toHaveText('已登出。');
  });

  test.describe('正式站', () => {
    test.use({ stage: 'prod' });

    test('還沒有正式帳號：標題寫明，只剩帶到示範的那一顆', async ({ page, gm }) => {
      await page.goto(gm.url + '/gm/');
      await expect(page.locator('#env')).toHaveText('正式站');
      await expect(page.locator('#headline')).toHaveText('正式帳號還沒開放');
      await expect(page.locator('#signin-more')).toBeHidden();
      await expect(page.locator('#demo-link')).toBeVisible();
      await noAlerts(page);
    });
  });
});

test.describe('只示範', () => {
  test.use({ mode: 'demo' });

  test('沒有帳號＋金鑰，點一位進工作台，遊戲清單沒有示範帳本', async ({ page, gm }) => {
    // 示範那一份是自己的服務 gm-demo（驗收 b-gm-demo-service DS3）：頁面、樣式表、腳本與 API 都在 /gm-demo/ 底下，
    // 一個請求打到 /gm/ 就是打到正式那一份
    const paths: string[] = [];
    page.on('request', (r) => paths.push(new URL(r.url()).pathname));
    await page.goto(gm.home);
    expect(gm.home).toBe(gm.url + '/gm-demo/');
    await expect(page.locator('#personas .persona')).toHaveCount(4);
    await expect(page.locator('#signin')).toHaveCount(0);
    await expect(page.locator('#demo-link')).toHaveCount(0);
    await expect(page.locator('#env')).toHaveText('預備環境・示範：資料是示範用，不會動到玩家帳');
    await noAlerts(page);

    await page.locator('#personas .persona').filter({ hasText: 'Mia' }).click();
    await expect(page.locator('#bench')).toBeVisible();
    await expect(page.locator('#me-roles')).toHaveText('營運・示範');
    const games = await page.locator('#game option').allTextContents();
    expect(games.length).toBeGreaterThan(0);
    expect(games.join('、')).not.toContain('示範帳本');
    await findPlayer(page, 'p-1024');
    await page.click('#signout');
    await expect(page.locator('#demo-msg')).toHaveText('已登出。');
    expect(paths.length).toBeGreaterThan(3);
    expect(paths.filter((p) => !p.startsWith('/gm-demo/'))).toEqual([]);
  });
});
