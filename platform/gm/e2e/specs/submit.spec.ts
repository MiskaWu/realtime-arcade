// E7 送出：直接生效、成為申請、回應弄丟時用同一個編號重送只記一次。
import { expect, findPlayer, openAs, test } from './gm';

const PLAYER = 'p-submit';

test('門檻以內直接生效：餘額與調整清單更新', async ({ page, gm }) => {
  const ops = await openAs(page, gm, 'ops');
  await findPlayer(page, PLAYER);
  await expect(page.locator('#p-balance')).toHaveText('0');
  await expect(page.locator('#adj-empty')).toBeVisible();
  await page.click('#open-adjust');
  await page.fill('#amount', '500');
  await page.fill('#reason', '活動補償');
  await page.click('#adjust-submit');
  await expect(page.locator('#result-title')).toHaveText(`已生效：${PLAYER} +500`);
  await expect(page.locator('#result-body')).toContainText('餘額 0 → 500');
  // 送出後欄位清空，可以接著填下一筆
  await expect(page.locator('#amount')).toHaveValue('');
  await expect(page.locator('#reason')).toHaveValue('');
  await page.keyboard.press('Escape');
  await expect(page.locator('#p-balance')).toHaveText('500');
  await expect(page.locator('#adj-rows tr')).toHaveCount(1);
  await expect(page.locator('#adj-rows tr [data-f="amount"]')).toHaveText('+500');
  await expect(page.locator('#adj-rows tr [data-f="src"]')).toHaveText('直接調整');
  expect(await gm.balance(ops, PLAYER)).toBe(500);
});

test('超過門檻成為申請：餘額不變、導覽的待決筆數加一', async ({ page, gm }) => {
  const ops = await openAs(page, gm, 'ops');
  await expect(page.locator('#open-count')).toHaveText('0');
  await findPlayer(page, PLAYER);
  await page.click('#open-adjust');
  await page.fill('#amount', '2，000');
  await page.fill('#reason', '連線中斷補償');
  await expect(page.locator('#adjust-submit')).toHaveText('送出申請');
  await page.click('#adjust-submit');
  await expect(page.locator('#result-title')).toContainText('已送出申請');
  await expect(page.locator('#result-title')).toContainText(`${PLAYER} +2,000`);
  await expect(page.locator('#result-body')).toContainText('核准前餘額不變');
  // 正式帳號照舊：按鈕留在送出與取消，不會出現換人（換人只給示範身分，D8）；原因欄沒有示範資料的提醒
  await expect(page.locator('#adjust-submit')).toHaveText('送出調整');
  await expect(page.locator('#adjust-cancel')).toHaveText('取消');
  await expect(page.locator('#reason-hint')).not.toContainText('示範');
  await expect(page.locator('#open-count')).toHaveText('1');
  expect(await gm.balance(ops, PLAYER)).toBe(0);
});

test('回應弄丟：鎖住欄位，用同一個編號重送只記一次', async ({ page, gm }) => {
  const ops = await openAs(page, gm, 'ops');
  await findPlayer(page, PLAYER);
  const ids: string[] = [];
  page.on('request', (r) => {
    if (r.url().endsWith('/v1/adjust')) {
      ids.push((r.postDataJSON() as { id: string }).id);
    }
  });
  // 第一次：請求送到服務、服務記上了，但回應在路上斷掉
  await page.route(
    '**/v1/adjust',
    async (route) => {
      await route.fetch();
      await route.abort('connectionreset');
    },
    { times: 1 },
  );
  await page.click('#open-adjust');
  await page.fill('#amount', '300');
  await page.fill('#reason', '客訴補償');
  await page.click('#adjust-submit');
  await expect(page.locator('#result-title')).toHaveText('不確定有沒有生效');
  for (const f of [
    '#amount',
    '#reason',
    'input[name="dir"][value="credit"]',
    'input[name="dir"][value="debit"]',
  ]) {
    await expect(page.locator(f)).toBeDisabled();
  }
  await expect(page.locator('#adjust-submit')).toHaveText('用同一個編號再送一次');
  await expect(page.locator('#adjust-submit')).toBeFocused();
  await expect(page.locator('#adjust-cancel')).toHaveText('放棄這筆');
  // 關掉再打開仍然是這一筆
  await page.keyboard.press('Escape');
  await page.click('#open-adjust');
  await expect(page.locator('#amount')).toBeDisabled();
  await expect(page.locator('#adjust-submit')).toBeFocused();

  await page.click('#adjust-submit');
  await expect(page.locator('#result-title')).toHaveText(`已生效：${PLAYER} +300`);
  await expect(page.locator('#amount')).toBeEnabled();
  expect(ids).toHaveLength(2);
  expect(ids[1]).toBe(ids[0]);
  expect(await gm.balance(ops, PLAYER)).toBe(300);
  await page.keyboard.press('Escape');
  await expect(page.locator('#adj-rows tr')).toHaveCount(1);
});

test('回應弄丟後放棄：不再重送，重新讀玩家讓清單說了算', async ({ page, gm }) => {
  await openAs(page, gm, 'ops');
  await findPlayer(page, PLAYER);
  await page.route(
    '**/v1/adjust',
    async (route) => {
      await route.fetch();
      await route.abort('connectionreset');
    },
    { times: 1 },
  );
  await page.click('#open-adjust');
  await page.fill('#amount', '300');
  await page.fill('#reason', '客訴補償');
  await page.click('#adjust-submit');
  await expect(page.locator('#adjust-cancel')).toHaveText('放棄這筆');
  await page.click('#adjust-cancel');
  await expect(page.locator('#result-title')).toHaveText('已放棄這筆');
  await expect(page.locator('#amount')).toBeEnabled();
  await expect(page.locator('#amount')).toBeFocused();
  // 那一筆其實記上了：抽屜上的餘額照服務的
  await expect(page.locator('#d-balance')).toHaveText('餘額 300');
});
