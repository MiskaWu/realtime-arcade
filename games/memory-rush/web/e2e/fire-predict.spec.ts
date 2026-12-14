// L4：開火預測（netcode §6）——按下當下就扣顯示籌碼並出現預測子彈，伺服器確認後綁定，不去同步。
// 籌碼一律同一瞬間取樣再比較：命中派彩隨時會到，分兩次讀就會夾到它（lessons L-040）。
import { expect, test } from '@playwright/test';
import { Phase, aimAt, atLeast, joinGame, sample, sampleAround, waitPhase } from './helpers';

test('開火：立即預測、確認後綁定、顯示籌碼與權威一致', async ({ page }) => {
  await joinGame(page, 'e2e-fire');
  await waitPhase(page, Phase.Playing);
  // 等時鐘同步有樣本
  await page.waitForFunction(() => (window.__MR_TEST__?.clock().rttMs ?? 0) > 0, undefined, {
    timeout: 5_000,
  });
  const angle = await aimAt(page, 0);

  // 按下前後在同一個 JS 工作內讀：伺服器還不可能回應，權威籌碼不會動
  const { before, seqs, after } = await sampleAround(page, [{ angle, bet: 5 }]);
  const seq = seqs[0] ?? 0;
  expect(seq).toBeGreaterThan(0);
  expect(after.chips).toBe(before.chips);
  expect(after.spendableChips).toBe(before.spendableChips - 5);
  expect(after.predictions.at(-1)).toMatchObject({ clientSeq: seq, status: 'pending' });

  // 1 秒 ack 逾時之內綁定到伺服器的 bullet_id
  await page.waitForFunction(
    (s) => window.__MR_TEST__?.predictions().some((p) => p.clientSeq === s && p.status === 'bound'),
    seq,
    { timeout: 1_000 },
  );

  // 連發 5 顆都要被接受。每發「之前」先等過本地開火間隔（225 ms）：上面那發到這裡只隔了綁定的時間，
  // 近乎零延遲時不到 225 ms，先開再等的話第一發會被本地預檢擋下、回 −RATE_LIMITED。
  for (let i = 0; i < 5; i++) {
    await atLeast(page, 260);
    const next = await page.evaluate((a) => window.__MR_TEST__?.fire(a, 1) ?? 0, angle + i * 40);
    expect(next).toBeGreaterThan(0);
  }
  await page.waitForFunction(
    () => window.__MR_TEST__?.predictions().every((p) => p.status === 'bound'),
    undefined,
    { timeout: 2_000 },
  );

  // 過一個快照（每 20 tick）後仍沒有去同步
  const t = await page.evaluate(() => window.__MR_TEST__?.tick() ?? 0);
  await page.waitForFunction((x) => (window.__MR_TEST__?.tick() ?? 0) >= x + 25, t);
  const end = await sample(page);
  expect(end.desync).toBe(0);
  // 全部綁定、沒有未確認押注：顯示籌碼等於同一瞬間的權威籌碼
  expect(end.predictions.every((p) => p.status === 'bound')).toBe(true);
  expect(end.spendableChips).toBe(end.chips);
});
