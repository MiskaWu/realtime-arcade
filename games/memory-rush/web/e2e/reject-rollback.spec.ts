// L4：被拒回滾（netcode §6）。本地預檢會擋住冷卻內連發，所以用 fireUnchecked 繞過預檢、
// 在同一個 tick 內送兩發，讓伺服器以 RATE_LIMITED 拒絕第二發。
// 籌碼一律同一瞬間取樣再比較：被接受的那發隨時可能打中拿到派彩（lessons L-040）。
import { expect, test } from '@playwright/test';
import { BULLET_LIFETIME } from '../src/shared/rules';
import { Phase, aimAt, atLeast, joinGame, sample, sampleAround, waitPhase } from './helpers';

const RATE_LIMITED = 1;

test('冷卻內連發：第二發被拒並標成 rejected、顯示籌碼加回、不去同步', async ({ page }) => {
  await joinGame(page, 'e2e-reject');
  await waitPhase(page, Phase.Playing);
  await atLeast(page, 500);
  const angle = await aimAt(page, 120);

  // 兩發都先預測、各扣一次顯示籌碼
  const { before, seqs, after } = await sampleAround(page, [
    { angle, bet: 2, unchecked: true },
    { angle, bet: 2, unchecked: true },
  ]);
  const [first = 0, second = 0] = seqs;
  expect(first).toBeGreaterThan(0);
  expect(second).toBe(first + 1);
  expect(after.spendableChips).toBe(before.spendableChips - 4);

  // 兩發都有結果才取樣：被拒的通知比同一 tick 的 Frame 先到，只等它的話第一發可能還沒綁定
  await page.waitForFunction(
    (list) => {
      const ps = window.__MR_TEST__?.predictions() ?? [];
      return list.every((s) => ps.some((p) => p.clientSeq === s && p.status !== 'pending'));
    },
    seqs,
    { timeout: 2_000 },
  );
  const settled = await sample(page);
  expect(settled.predictions.find((p) => p.clientSeq === first)?.status).toBe('bound');
  expect(settled.predictions.find((p) => p.clientSeq === second)).toMatchObject({
    status: 'rejected',
    reason: RATE_LIMITED,
  });
  // 太快被退多半是網路抖動，不是押注的問題：押注鈕不抖（art-direction §6；抖過的話 class 會留著）
  await expect(page.locator('.bets')).not.toHaveClass(/\bshake\b/);
  // 被拒那發的押注加回：沒有未確認押注，顯示籌碼等於同一瞬間的權威籌碼
  expect(settled.spendableChips).toBe(settled.chips);
  // 權威只扣了被接受的那一發。第一發可能已經打中，扣掉派彩再比；
  // 到期退還不受派彩影響，所以先確認取樣時第一發還沒到期（子彈壽命，game-rules §4）。
  expect(settled.tick - before.tick).toBeLessThan(BULLET_LIFETIME);
  expect(settled.chips - settled.paidOut).toBe(before.chips - before.paidOut - 2);

  // 拒絕也會推進 last_client_seq（netcode §2）；下一個快照要對得上
  await page.waitForFunction((x) => (window.__MR_TEST__?.tick() ?? 0) >= x + 25, settled.tick);
  expect(await page.evaluate(() => window.__MR_TEST__?.desyncCount())).toBe(0);

  // 被拒之後照常可以開火，序號接續
  await atLeast(page, 300);
  const next = await page.evaluate((a) => window.__MR_TEST__?.fire(a, 1) ?? 0, angle);
  expect(next).toBeGreaterThan(second);
  await page.waitForFunction(
    (seq) =>
      window.__MR_TEST__?.predictions().some((p) => p.clientSeq === seq && p.status === 'bound'),
    next,
    { timeout: 2_000 },
  );

  // 對照：押注本身被退（沒有 3 這種押注）就要抖
  const bad = await page.evaluate((a) => window.__MR_TEST__?.fireUnchecked(a, 3) ?? 0, angle);
  await page.waitForFunction(
    (seq) =>
      window.__MR_TEST__?.predictions().some((p) => p.clientSeq === seq && p.status === 'rejected'),
    bad,
    { timeout: 2_000 },
  );
  await expect(page.locator('.bets')).toHaveClass(/\bshake\b/);
});
