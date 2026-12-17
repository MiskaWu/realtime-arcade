// E9 稽核紀錄：新的在上面；「記帳中」與結果互相標出序號；「重新整理」只抓新的。
import type { Page } from '@playwright/test';
import { expect, openAs, test } from './gm';

const seqs = (page: Page): Promise<number[]> =>
  page
    .locator('#audit-rows tr [data-f="seq"]')
    .evaluateAll((els) => els.map((e) => Number(e.textContent)));

test('新的在上面，「記帳中」與結果互相標出序號', async ({ page, gm }) => {
  const ops = await gm.login('ops');
  const apv = await gm.login('apv2');
  await gm.adjust(ops, 'p-audit', 500, '活動補償');
  const req = await gm.adjust(ops, 'p-audit', 2000, '連線中斷補償');
  await gm.decide(apv, 'approve', req.request, '已確認');
  await openAs(page, gm, 'ops');
  await page.click('#nav-audit');
  await expect(page.locator('#audit-rows tr').first()).toBeVisible();
  const order = await seqs(page);
  expect(order.length).toBeGreaterThanOrEqual(5);
  expect(order).toEqual([...order].sort((a, b) => b - a));

  const rows = page.locator('#audit-rows tr');
  const applying = rows.filter({
    has: page.locator('[data-f="outcome"][data-outcome="applying"]'),
  });
  await expect(applying).toHaveCount(2);
  for (let i = 0; i < 2; i++) {
    const row = applying.nth(i);
    const seq = Number(await row.locator('[data-f="seq"]').textContent());
    const text = (await row.locator('[data-f="outcome"]').textContent()) ?? '';
    const m = /結果在第 (\d+) 筆/.exec(text);
    expect(m, `第 ${String(seq)} 筆：${text}`).not.toBeNull();
    const result = rows.filter({
      has: page.locator('[data-f="seq"]', { hasText: new RegExp(`^${m![1]!}$`) }),
    });
    await expect(result.locator('[data-f="outcome"]')).toContainText(
      `（接續第 ${String(seq)} 筆）`,
    );
    await expect(result.locator('[data-f="outcome"]')).toHaveAttribute('data-outcome', 'done');
  }
});

test('「重新整理」只抓上次之後的，新的排到最上面', async ({ page, gm }) => {
  const ops = await gm.login('ops');
  await gm.adjust(ops, 'p-audit', 500, '第一筆');
  await openAs(page, gm, 'ops');
  await page.click('#nav-audit');
  await expect(page.locator('#audit-rows tr').first()).toBeVisible();
  const before = await seqs(page);
  const last = Math.max(...before);

  await gm.adjust(ops, 'p-audit', 300, '第二筆');
  const fetched = page.waitForRequest((r) =>
    r.url().includes('/v1/audit?after=' + String(last) + '&'),
  );
  await page.click('#audit-refresh');
  await fetched;
  await expect(page.locator('#audit-rows tr')).toHaveCount(before.length + 2);
  const after = await seqs(page);
  expect(after.slice(2)).toEqual(before);
  expect(after[0]).toBeGreaterThan(last);
  await expect(page.locator('#audit-rows tr').first().locator('[data-f="reason"]')).toHaveText(
    '第二筆',
  );
});

// 正式帳號的稽核紀錄存在檔案裡（驗收 g-gm-audit-file AF2）：重新部署之後重新登入，之前做的事與等著決定的申請都還在。
test('服務重開之後，之前的稽核紀錄與待決申請都還在', async ({ page, gm }) => {
  const ops = await gm.login('ops');
  await gm.adjust(ops, 'p-keep', 500, '重開之前');
  await gm.adjust(ops, 'p-keep', 2000, '重開之前的申請');
  await gm.restart();
  await openAs(page, gm, 'ops');
  await expect(page.locator('#open-count')).toHaveText('1');
  await page.click('#nav-audit');
  const reasons = page.locator('#audit-rows tr [data-f="reason"]');
  await expect(reasons.filter({ hasText: '重開之前' }).first()).toBeVisible();
  expect((await seqs(page)).length).toBeGreaterThanOrEqual(3);
});
