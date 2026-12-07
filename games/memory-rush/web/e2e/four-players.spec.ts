// L4：四個瀏覽器同房打完一局；每個快照點四方雜湊與伺服器一致、去同步 = 0、最終雜湊與 RoundResult 相符。
import { expect, test } from '@playwright/test';
import type { APIRequestContext, Page } from '@playwright/test';
import {
  Phase,
  ROUND_TICKS,
  attachStates,
  autoFire,
  joinGame,
  serverHash,
  waitPhase,
  waitResult,
} from './helpers';

test('四人同房：雜湊一致、去同步為 0、驗牌通過', async ({ browser, request }) => {
  test.setTimeout(170_000);
  const contexts = await Promise.all([0, 1, 2, 3].map(() => browser.newContext()));
  const pages: Page[] = await Promise.all(contexts.map((c) => c.newPage()));
  try {
    await play(pages, request);
  } catch (e: unknown) {
    await attachStates(pages);
    throw e;
  } finally {
    await Promise.all(contexts.map((c) => c.close()));
  }
});

async function play(pages: Page[], request: APIRequestContext): Promise<void> {
  // 3 秒的湊人窗內一起按開始
  await Promise.all(pages.map((p, i) => joinGame(p, `e2e-${String(i + 1)}`)));

  const rooms = await Promise.all(pages.map((p) => p.evaluate(() => window.__MR_TEST__?.roomId())));
  expect(new Set(rooms).size, `房間：${rooms.join(', ')}`).toBe(1);
  const seats = await Promise.all(pages.map((p) => p.evaluate(() => window.__MR_TEST__?.seat())));
  expect(new Set(seats).size).toBe(4);
  const room = rooms[0] ?? '';

  await Promise.all(pages.map((p) => waitPhase(p, Phase.Playing)));
  await Promise.all(pages.slice(1).map((p, i) => autoFire(p, 300 + i * 40, [2, 5, 1][i] ?? 1)));

  // 被拒的開火只通知開火者本人；其他三頁不能因此去同步（netcode §7、lessons L-004）。
  // 第一頁送一發不合法押注（3），再在同一瞬間連發兩發（第二發落在冷卻內）。
  // 被拒之後到下一份快照（每 20 tick）之間，第一頁不能再有被接受的開火：
  // 否則其他頁會從那發的 BulletFired 補上序號，雜湊碰巧又對上，測不到（2026-12-05 突變實測過）。
  const shooter = pages[0];
  if (shooter === undefined) throw new Error('no page');
  const seqs = await shooter.evaluate(() => {
    const h = window.__MR_TEST__;
    if (h === undefined) return [];
    const [lo, hi] = h.aimRange();
    const a = Math.floor((lo + hi) / 2);
    return [h.fireUnchecked(a, 3), h.fireUnchecked(a, 1), h.fireUnchecked(a, 1)];
  });
  await expect
    .poll(
      () =>
        shooter.evaluate(
          (s) =>
            window.__MR_TEST__
              ?.predictions()
              .filter((p) => s.includes(p.clientSeq) && p.status === 'rejected').length ?? 0,
          seqs,
        ),
      { message: '第一頁的不合法開火應被伺服器拒絕' },
    )
    .toBeGreaterThanOrEqual(2);
  await shooter.waitForTimeout(1500);
  await autoFire(shooter, 260, 1);

  // 每個快照點（每 20 tick = 每秒）都比：四頁的 hashAt(t) 彼此相同，也等於伺服器的。
  // 四個頁面同時跑 PixiJS 時 evaluate 很慢，逐秒輪詢會漏點；改成每 3 秒批次讀回保留窗（200 tick）內的所有快照點。
  const first = pages[0];
  if (first === undefined) throw new Error('no page');
  let checked = 0;
  let lastChecked = 0;
  for (let done = false; !done;) {
    done = await first.evaluate(() => window.__MR_TEST__?.result() !== null);
    const views = await Promise.all(
      pages.map((p) =>
        p.evaluate((after) => {
          const h = window.__MR_TEST__;
          const out: Record<number, string> = {};
          if (h === undefined) return { desync: -1, out };
          const top = Math.floor(h.tick() / 20) * 20;
          for (let t = Math.max(after + 20, top - 180); t <= top; t += 20) {
            const v = h.hashAt(t);
            if (v !== null) out[t] = v;
          }
          return { desync: h.desyncCount(), out };
        }, lastChecked),
      ),
    );
    for (const v of views) expect(v.desync).toBe(0);
    const ticks = Object.keys(views[0]?.out ?? {})
      .map(Number)
      .filter((t) => views.every((v) => v.out[t] !== undefined))
      .sort((a, b) => a - b);
    for (const t of ticks) {
      const server = await serverHash(request, room, t);
      if (server === null) continue; // 已超出伺服器保留窗或房間已收掉
      for (const v of views) expect(v.out[t], `tick ${String(t)}`).toBe(server);
      checked++;
      lastChecked = t;
    }
    if (!done) await first.waitForTimeout(3000);
  }
  // 整局 1800 tick 有 90 個快照點；允許頭尾少數幾個落在保留窗之外
  expect(checked).toBeGreaterThanOrEqual(80);

  await Promise.all(pages.map((p) => waitResult(p)));
  for (const p of pages) {
    expect(await p.evaluate(() => window.__MR_TEST__?.desyncCount())).toBe(0);
    expect(await p.evaluate(() => window.__MR_TEST__?.tick())).toBe(ROUND_TICKS);
    const r = (await p.evaluate(() => window.__MR_TEST__?.result())) as { finalStateHash: string };
    expect(await p.evaluate((t) => window.__MR_TEST__?.hashAt(t), ROUND_TICKS)).toBe(
      r.finalStateHash,
    );
    expect(await p.evaluate(() => window.__MR_TEST__?.errorCount())).toBe(0);
  }

  // 其中一位按「我要驗牌」：六項全部吻合
  await expect(first.getByTestId('result')).toBeVisible({ timeout: 15_000 });
  await first.getByTestId('verify').click();
  const items = first.locator('[data-verify-item]');
  await expect(items).toHaveCount(6);
  await expect(first.locator('[data-verify-item][data-ok="false"]')).toHaveCount(0);
}
