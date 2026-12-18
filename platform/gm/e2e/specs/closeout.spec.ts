// 驗收 g-gm-closeout CO6、CO7：遊戲換了位子或重開過，懸著的調整重送與接手都完成不了，核准人查過遊戲那邊的帳後結案。
// 本機的帳本不分位子，「換了位子」由攔下伺服器的回應做出來；結案本身照樣送到伺服器（它先重送一次，所以會照常完成）。
import type { Page } from '@playwright/test';

import { ACCOUNTS, expect, findPlayer, type Gm, openAs, test } from './gm';

/** markMoved 讓懸著的意圖都標成遊戲換了位子；actor 有值時改成那個帳號寫下的。 */
async function markMoved(page: Page, actor?: string): Promise<void> {
  await page.route('**/v1/audit/dangling', async (route) => {
    const r = await route.fetch();
    const body = (await r.json()) as { records?: Record<string, unknown>[] };
    const records = (body.records ?? []).map((x) => ({
      ...x,
      moved: true,
      ...(actor ? { actor, actor_name: '', stuck: false } : {}),
    }));
    await route.fulfill({ response: r, json: { records } });
  });
}

/** stuckApproval 留下一筆核准人停用前核准、帳還沒有結果的申請。 */
async function stuckApproval(gm: Gm): Promise<string> {
  const sup = await gm.login('sup');
  const req = await gm.adjust(sup, 'p-half', 5000, '活動獎勵');
  await gm.decide(await gm.login('apv'), 'approve', req.request, '已確認');
  await gm.strand('apv');
  return req.request;
}

test('遊戲換了位子的卡片：改成查帳結案，選了結果、寫了備註才送；先重送一次，遊戲收下了就照常完成', async ({
  page,
  gm,
}) => {
  const request = await stuckApproval(gm);
  await markMoved(page);
  let sent: Record<string, unknown> | undefined;
  await page.route('**/v1/closeout', async (route) => {
    sent = route.request().postDataJSON() as Record<string, unknown>;
    await route.continue();
  });
  await openAs(page, gm, 'apv2');
  await page.click('#nav-requests');
  const card = page.locator('#stuck article');
  await expect(card.locator('[data-f="moved"]')).toBeVisible();
  await expect(card.locator('[data-f="moved"]')).toHaveText(
    '遊戲換了位子或重開過，重送與接手都完成不了：查過遊戲那邊的帳才能結案。',
  );
  await expect(card.getByRole('button', { name: '接手完成' })).toHaveCount(0);
  await card.getByRole('button', { name: '查帳結案' }).click();
  const form = card.locator('[data-f="closeout"]');
  await expect(form.locator('[data-f="closeout-text"]')).toHaveText(
    `申請給 p-half 補發 5,000，${ACCOUNTS.apv.name}核准的。結案前會照原本的決定再送一次，遊戲收下了就照常完成；收不下才照你查到的寫結果。稽核紀錄會寫是你結案的與你的備註，完成後不能撤回。`,
  );
  await expect(form.locator('[data-f="closeout-where"]')).toHaveText(
    `到百家樂的帳上查交易鍵 gm/${request}`,
  );
  const go = form.getByRole('button', { name: '確定結案' });
  await go.click();
  await expect(form.locator('[data-f="closeout-err"]')).toHaveText('先選遊戲的帳上有沒有這筆。');
  await form.getByLabel('沒有', { exact: true }).check();
  await go.click();
  await expect(form.locator('[data-f="closeout-err"]')).toHaveText('寫下查了哪裡、哪張工單。');
  await form.getByLabel('查了哪裡、哪張工單').fill('查了百家樂的帳，工單 T-1');
  // 清單重讀重畫：開著的結案表單、選的結果與寫到一半的備註照樣擺回去
  await card.evaluate((el) => {
    el.setAttribute('data-old', '');
  });
  await page.click('#req-refresh');
  await expect(page.locator('#stuck article[data-old]')).toHaveCount(0);
  await expect(form.getByLabel('沒有', { exact: true })).toBeChecked();
  await expect(form.getByLabel('查了哪裡、哪張工單')).toHaveValue('查了百家樂的帳，工單 T-1');
  await go.click();
  await expect(page.locator('#req-msg')).toHaveText(
    '重送完成了：遊戲收下了 p-half +5,000，帳已記上，不用查帳。',
  );
  expect(sent).toMatchObject({ found: 'not_applied', note: '查了百家樂的帳，工單 T-1' });
  expect(String(sent?.['command'])).toContain(`${ACCOUNTS.apv.id}:`);
  await expect(page.locator('#stuck')).toBeHidden();
});

test('接手時才知道遊戲換了位子：卡片改成查帳結案，查到沒生效就結成套用失敗', async ({
  page,
  gm,
}) => {
  await stuckApproval(gm);
  await page.route('**/v1/takeover', (route) =>
    route.fulfill({ status: 409, json: { code: 'target_changed', retry_same_id: false } }),
  );
  await page.route('**/v1/closeout', (route) => {
    const body = route.request().postDataJSON() as { command: string };
    return route.fulfill({
      json: {
        command: body.command,
        outcome: 'refused',
        code: 'not_applied',
        request: '',
        replay: false,
        seq: 99,
      },
    });
  });
  await openAs(page, gm, 'apv2');
  await page.click('#nav-requests');
  const card = page.locator('#stuck article');
  await card.getByRole('button', { name: '接手完成' }).click();
  await card.getByRole('button', { name: '確定接手' }).click();
  await expect(card.locator('[data-f="msg"]')).toHaveText(
    '遊戲換了位子或重開過，接手完成不了；查過遊戲那邊的帳後結案。',
  );
  await expect(card.locator('[data-f="moved"]')).toBeVisible();
  await card.getByRole('button', { name: '查帳結案' }).click();
  const form = card.locator('[data-f="closeout"]');
  await form.getByLabel('沒有', { exact: true }).check();
  await form.getByLabel('查了哪裡、哪張工單').fill('百家樂的帳上沒有這筆');
  await form.getByRole('button', { name: '確定結案' }).click();
  await expect(page.locator('#req-msg')).toHaveText(
    '已結案 p-half +5,000：算沒生效，帳沒有動。要補就重新提出。',
  );
});

test('自己寫下的決定遊戲換了位子：卡片說要另一位核准人結案，沒有按鈕', async ({ page, gm }) => {
  await stuckApproval(gm);
  await markMoved(page, ACCOUNTS.apv2.id);
  await openAs(page, gm, 'apv2');
  await page.click('#nav-requests');
  const card = page.locator('#stuck article');
  await expect(card.locator('[data-f="own"]')).toBeVisible();
  await expect(card.locator('[data-f="own"]')).toHaveText(
    '這是你寫下的決定，要另一位核准人查過遊戲那邊的帳後結案。',
  );
  await expect(card.getByRole('button')).toHaveCount(1); // 只剩玩家的連結
});

test('重送時遊戲換了位子：抽屜說要查帳，不再叫人用同一個編號重送', async ({ page, gm }) => {
  await openAs(page, gm, 'ops');
  await findPlayer(page, 'p-moved');
  await page.route('**/v1/adjust', (route) =>
    route.fulfill({ status: 409, json: { code: 'target_changed', retry_same_id: false } }),
  );
  await page.click('#open-adjust');
  await page.fill('#amount', '300');
  await page.fill('#reason', '客訴補償');
  await page.click('#adjust-submit');
  await expect(page.locator('#result-title')).toHaveText('不確定有沒有生效');
  await expect(page.locator('#result-body')).toContainText(
    '遊戲換了位子或重開過，重送也完成不了；這筆有沒有生效要查遊戲那邊的帳，請核准人在「待決申請」的「卡住的調整」查帳結案。',
  );
  await expect(page.locator('#amount')).toBeEnabled();
  await expect(page.locator('#adjust-submit')).not.toHaveText('用同一個編號再送一次');
});

test('稽核紀錄：結案寫下的結果在原因欄帶出查帳的備註', async ({ page, gm }) => {
  await gm.adjust(await gm.login('ops'), 'p-noted', 300, '客訴補償');
  // 本機的帳本不會換位子，寫不出真的結案紀錄：把這筆調整的結果改成結案寫下的樣子
  await page.route(
    (url) => url.pathname.endsWith('/v1/audit'),
    async (route) => {
      const r = await route.fetch();
      const body = (await r.json()) as { records?: Record<string, unknown>[] };
      const records = (body.records ?? []).map((x) =>
        x['player'] === 'p-noted' && x['outcome'] === 'done'
          ? { ...x, note: '查了百家樂的帳，工單 T-9' }
          : x,
      );
      await route.fulfill({ response: r, json: { ...body, records } });
    },
  );
  await openAs(page, gm, 'ops');
  await page.click('#nav-audit');
  const row = page
    .locator('#audit-rows tr')
    .filter({ has: page.locator('[data-f="outcome"][data-outcome="done"]'), hasText: 'p-noted' });
  await expect(row.locator('[data-f="reason"]')).toHaveText(
    '客訴補償・查帳結案：查了百家樂的帳，工單 T-9',
  );
});
