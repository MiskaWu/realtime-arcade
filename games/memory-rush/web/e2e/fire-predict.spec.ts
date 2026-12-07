// L4：開火預測（netcode §6）——按下當下就扣顯示籌碼並出現預測子彈，伺服器確認後綁定，不去同步。
import { expect, test } from '@playwright/test';
import { Phase, aimAt, joinGame, waitPhase } from './helpers';

test('開火：立即預測、確認後綁定、顯示籌碼與權威一致', async ({ page }) => {
  await joinGame(page, 'e2e-fire');
  await waitPhase(page, Phase.Playing);
  // 等時鐘同步有樣本
  await page.waitForFunction(() => (window.__MR_TEST__?.clock().rttMs ?? 0) > 0, undefined, {
    timeout: 5_000,
  });
  const angle = await aimAt(page, 0);

  const before = await page.evaluate(() => window.__MR_TEST__?.displayChips() ?? 0);
  const immediate = await page.evaluate((a) => {
    const h = window.__MR_TEST__;
    if (h === undefined) throw new Error('no hook');
    const seq = h.fire(a, 5);
    // 同一個 JS 工作內讀：伺服器還不可能回應
    return { seq, chips: h.displayChips(), last: h.predictions().at(-1) };
  }, angle);
  expect(immediate.seq).toBeGreaterThan(0);
  expect(immediate.chips).toBe(before - 5);
  expect(immediate.last).toMatchObject({ clientSeq: immediate.seq, status: 'pending' });

  // 1 秒 ack 逾時之內綁定到伺服器的 bullet_id
  await page.waitForFunction(
    (seq) =>
      window.__MR_TEST__?.predictions().some((p) => p.clientSeq === seq && p.status === 'bound'),
    immediate.seq,
    { timeout: 1_000 },
  );

  // 連發 5 顆（間隔大於冷卻）都要被接受
  for (let i = 0; i < 5; i++) {
    const seq = await page.evaluate((a) => window.__MR_TEST__?.fire(a, 1) ?? 0, angle + i * 40);
    expect(seq).toBeGreaterThan(0);
    await page.waitForTimeout(260);
  }
  await page.waitForFunction(
    () => window.__MR_TEST__?.predictions().every((p) => p.status === 'bound'),
    undefined,
    { timeout: 2_000 },
  );

  // 過一個快照（每 20 tick）後仍沒有去同步
  const t = await page.evaluate(() => window.__MR_TEST__?.tick() ?? 0);
  await page.waitForFunction((x) => (window.__MR_TEST__?.tick() ?? 0) >= x + 25, t);
  expect(await page.evaluate(() => window.__MR_TEST__?.desyncCount())).toBe(0);
  const chips = await page.evaluate(() => {
    const s = window.__MR_TEST__?.publicState() as { seats: { chips: number }[] };
    return s.seats[window.__MR_TEST__?.seat() ?? 0]?.chips;
  });
  expect(await page.evaluate(() => window.__MR_TEST__?.displayChips())).toBe(chips);
});
