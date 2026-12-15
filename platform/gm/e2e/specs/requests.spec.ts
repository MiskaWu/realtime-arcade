// E8 待決申請：核准、駁回、自己提的與客服沒有按鈕、一次只確認一筆、決定的回應弄丟時用同一個編號重送。
import type { Page } from '@playwright/test';
import { expect, openAs, test } from './gm';

const PLAYER = 'p-req';
const card = (page: Page, i: number) => page.locator('#req-list .req').nth(i);

test('核准：確認步驟寫出餘額變化，核准後筆數歸零、帳記上', async ({ page, gm }) => {
  const ops = await gm.login('ops');
  expect((await gm.adjust(ops, PLAYER, 2000, '連線中斷補償')).outcome).toBe('pending');
  await openAs(page, gm, 'apv');
  await expect(page.locator('#open-count')).toHaveText('1');
  await page.click('#nav-requests');
  const c = card(page, 0);
  await expect(c.locator('[data-f="reason"]')).toHaveText('連線中斷補償');
  await expect(c.locator('[data-f="by"]')).toHaveText('營運測試');
  await c.locator('[data-act="ask-approve"]').click();
  await expect(c.locator('[data-f="confirm-text"]')).toContainText(
    `確定核准？給 ${PLAYER} 補發 2,000。`,
  );
  await expect(c.locator('[data-f="confirm-text"]')).toContainText(
    '玩家目前餘額 0，核准後 2,000。',
  );
  await expect(c.locator('[data-f="note-input"]')).toBeFocused();
  const go = c.locator('[data-act="confirm"]');
  await expect(go).toHaveText('確定核准');
  await expect(go).toHaveClass(/\bprimary\b/);
  await c.locator('[data-f="note-input"]').fill('已對過斷線紀錄');
  await go.click();
  await expect(page.locator('#req-msg')).toContainText('已核准');
  await expect(page.locator('#req-msg')).toContainText('帳已記上');
  await expect(page.locator('#open-count')).toHaveText('0');
  await expect(page.locator('#req-empty')).toBeVisible();
  await expect(page.locator('#req-done li [data-f="line"]').first()).toHaveText(
    '已核准（核准測試）：已對過斷線紀錄',
  );
  expect(await gm.balance(ops, PLAYER)).toBe(2000);
});

test('駁回：理由空白不送；駁回後帳不變', async ({ page, gm }) => {
  let rejects = 0;
  page.on('request', (r) => {
    if (r.url().endsWith('/v1/reject')) {
      rejects++;
    }
  });
  const sup = await gm.login('sup');
  expect((await gm.adjust(sup, PLAYER, 5000, '活動獎勵')).outcome).toBe('pending');
  await openAs(page, gm, 'apv');
  await page.click('#nav-requests');
  const c = card(page, 0);
  await c.locator('[data-act="ask-reject"]').click();
  const go = c.locator('[data-act="confirm"]');
  await expect(go).toHaveText('確定駁回');
  await expect(go).toHaveClass(/\bdanger\b/);
  await expect(go).not.toHaveClass(/\bprimary\b/);
  await go.click();
  await expect(c.locator('[data-f="confirm-err"]')).toHaveText('請寫駁回理由');
  await expect(c.locator('[data-f="note-input"]')).toHaveAttribute('aria-invalid', 'true');
  await expect(c.locator('[data-f="note-input"]')).toBeFocused();
  expect(rejects).toBe(0);
  await c.locator('[data-f="note-input"]').fill('金額太大，請附活動名單再提');
  await go.click();
  await expect(page.locator('#req-msg')).toContainText('已駁回');
  await expect(page.locator('#req-done li [data-f="line"]').first()).toHaveText(
    '已駁回（核准測試）：金額太大，請附活動名單再提',
  );
  expect(rejects).toBe(1);
  expect(await gm.balance(sup, PLAYER)).toBe(0);
});

test('自己提的申請看得到但沒有按鈕；客服看別人的申請也沒有按鈕', async ({ page, gm }) => {
  const ops = await gm.login('ops');
  const sup = await gm.login('sup');
  await gm.adjust(ops, PLAYER, 2000, '營運提的');
  await gm.adjust(sup, PLAYER, 3000, '客服提的');
  await openAs(page, gm, 'sup');
  await page.click('#nav-requests');
  await expect(page.locator('#req-list .req')).toHaveCount(2);
  const others = card(page, 0);
  await expect(others.locator('[data-f="reason"]')).toHaveText('營運提的');
  await expect(others.locator('[data-f="note"]')).toHaveText('等核准角色決定；你的角色不能核准。');
  await expect(others.locator('[data-f="decide"]')).toBeHidden();
  const own = card(page, 1);
  await expect(own.locator('[data-f="note"]')).toHaveText(
    '這是你提出的申請，不能自己決定，要另一位核准人決定。',
  );
  await expect(own.locator('[data-f="decide"]')).toBeHidden();
});

test('一次只確認一筆：展開一張的確認，其他張的按鈕收起；取消後恢復', async ({ page, gm }) => {
  const ops = await gm.login('ops');
  await gm.adjust(ops, PLAYER, 2000, '第一筆');
  await gm.adjust(ops, 'p-other', 3000, '第二筆');
  await openAs(page, gm, 'apv');
  await page.click('#nav-requests');
  const first = card(page, 0);
  const second = card(page, 1);
  await second.locator('[data-act="ask-reject"]').click();
  await expect(second.locator('[data-f="confirm"]')).toBeVisible();
  await expect(first.locator('[data-f="decide"]')).toBeHidden();
  await expect(first.locator('[data-f="wait"]')).toHaveText(
    '先完成或取消正在確認的那一筆，再決定這一筆。',
  );
  await expect(first.locator('[data-f="wait"]')).toBeVisible();
  await second.locator('[data-act="cancel"]').click();
  for (const c of [first, second]) {
    await expect(c.locator('[data-f="decide"]')).toBeVisible();
    await expect(c.locator('[data-f="wait"]')).toBeHidden();
  }
  await expect(second.locator('[data-act="ask-reject"]')).toBeFocused();
});

test('決定的回應弄丟：用同一個編號重送，只核准一次', async ({ page, gm }) => {
  const ops = await gm.login('ops');
  await gm.adjust(ops, PLAYER, 2000, '連線中斷補償');
  const ids: string[] = [];
  page.on('request', (r) => {
    if (r.url().endsWith('/v1/approve')) {
      ids.push((r.postDataJSON() as { id: string }).id);
    }
  });
  await page.route(
    '**/v1/approve',
    async (route) => {
      await route.fetch();
      await route.abort('connectionreset');
    },
    { times: 1 },
  );
  await openAs(page, gm, 'apv');
  await page.click('#nav-requests');
  const c = card(page, 0);
  await c.locator('[data-act="ask-approve"]').click();
  await c.locator('[data-act="confirm"]').click();
  await expect(c.locator('[data-f="msg"]')).toContainText('不確定有沒有生效');
  await expect(c.locator('[data-act="confirm"]')).toHaveText('用同一個編號再送一次');
  await c.locator('[data-act="confirm"]').click();
  await expect(page.locator('#req-msg')).toContainText('已核准');
  expect(ids).toHaveLength(2);
  expect(ids[1]).toBe(ids[0]);
  expect(await gm.balance(ops, PLAYER)).toBe(2000);
});
