// L4：被拒回滾（netcode §6）。本地預檢會擋住冷卻內連發，所以用 fireUnchecked 繞過預檢、
// 在同一個 tick 內送兩發，讓伺服器以 RATE_LIMITED 拒絕第二發。
import { expect, test } from '@playwright/test';
import { Phase, aimAt, joinGame, waitPhase } from './helpers';

const RATE_LIMITED = 1;

test('冷卻內連發：第二發被拒、預測子彈移除、顯示籌碼加回、不去同步', async ({ page }) => {
  await joinGame(page, 'e2e-reject');
  await waitPhase(page, Phase.Playing);
  await page.waitForTimeout(500);
  const angle = await aimAt(page, 120);
  const chipsBefore = await page.evaluate(() => window.__MR_TEST__?.displayChips() ?? 0);

  const seqs = await page.evaluate((a) => {
    const h = window.__MR_TEST__;
    if (h === undefined) throw new Error('no hook');
    return [h.fireUnchecked(a, 2), h.fireUnchecked(a, 2)];
  }, angle);
  expect(seqs[0]).toBeGreaterThan(0);
  expect(seqs[1]).toBe((seqs[0] ?? 0) + 1);

  await page.waitForFunction(
    (seq) =>
      window.__MR_TEST__?.predictions().some((p) => p.clientSeq === seq && p.status === 'rejected'),
    seqs[1],
    { timeout: 2_000 },
  );
  const outcomes = await page.evaluate(() => window.__MR_TEST__?.predictions() ?? []);
  expect(outcomes.find((p) => p.clientSeq === seqs[0])?.status).toBe('bound');
  expect(outcomes.find((p) => p.clientSeq === seqs[1])?.reason).toBe(RATE_LIMITED);
  // 只扣了被接受的那一發
  expect(await page.evaluate(() => window.__MR_TEST__?.displayChips())).toBe(chipsBefore - 2);

  // 拒絕也會推進 last_client_seq（netcode §2）；下一個快照要對得上
  const t = await page.evaluate(() => window.__MR_TEST__?.tick() ?? 0);
  await page.waitForFunction((x) => (window.__MR_TEST__?.tick() ?? 0) >= x + 25, t);
  expect(await page.evaluate(() => window.__MR_TEST__?.desyncCount())).toBe(0);

  // 被拒之後照常可以開火，序號接續
  await page.waitForTimeout(300);
  const next = await page.evaluate((a) => window.__MR_TEST__?.fire(a, 1) ?? 0, angle);
  expect(next).toBeGreaterThan(seqs[1] ?? 0);
  await page.waitForFunction(
    (seq) =>
      window.__MR_TEST__?.predictions().some((p) => p.clientSeq === seq && p.status === 'bound'),
    next,
    { timeout: 2_000 },
  );
});
