// L4：四個瀏覽器同房打完一局；每個快照點四方雜湊與伺服器一致、去同步 = 0、最終雜湊與 RoundResult 相符。
//
// 對帳不在對局中從外面輪詢（lessons L-902）：每頁自己記下整局每份快照「本機算出的雜湊」與「快照帶來的伺服器雜湊」，
// 斷線到補上快照之間記成一段區間（測試鉤子 checkpoints()）。一局結束後讀一次、逐點對帳，每一點都要有交代：
// 比過且一致，或落在那一頁的斷線區間裡。測試端的步調和頁面、伺服器脫鉤（CI 機器忙）時不會漏點，也不用門檻。
// 快照帶來的雜湊和伺服器 /debug/hash 是同一個函式在同一個 tick 算的（room/encode.go 的 StateHash 與 recordHash）。
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { SNAPSHOT_INTERVAL } from '../src/shared/rules';
import { auditCheckpoints, serverConflicts } from '../src/state/checkpoints';
import type { CheckpointView } from '../src/state/checkpoints';
import {
  Phase,
  ROUND_TICKS,
  attachStates,
  autoFire,
  joinTogether,
  waitPhase,
  waitResult,
} from './helpers';

/**
 * 四頁各自用軟體繪圖（CI 沒有 GPU）。1280×720 時一局要用掉約 7.5 核（本機實測），CI 機器只有 4 核，
 * 頁面收 Frame 跟不上，斷線偵測（1 秒沒有 Frame）就會重連，一頁一局最多 5 次、用完整局失敗。
 * 這支測的是狀態一致、不是畫面，所以縮小視窗把負載壓回機器撐得住的範圍；重連還是可能發生，對帳時有交代。
 */
const VIEWPORT = { width: 640, height: 360 };

/**
 * 一頁比過的快照點少於這個比例時，在報告標警告（不算失敗）：點都落在斷線區間裡時對帳照樣通過，卻幾乎沒有比到東西。
 */
const MIN_COMPARED = 0.1;

test('四人同房：雜湊一致、去同步為 0、驗牌通過', async ({ browser }) => {
  test.setTimeout(170_000);
  const contexts = await Promise.all(
    [0, 1, 2, 3].map(() => browser.newContext({ viewport: VIEWPORT })),
  );
  const pages: Page[] = await Promise.all(contexts.map((c) => c.newPage()));
  try {
    await play(pages);
  } catch (e: unknown) {
    await attachStates(pages);
    throw e;
  } finally {
    await Promise.all(contexts.map((c) => c.close()));
  }
});

async function play(pages: Page[]): Promise<void> {
  // 四頁都載入、填好名稱後才一起按開始，落在 3 秒的湊人窗內（lessons L-040）
  const room = await joinTogether(
    pages,
    pages.map((_, i) => `e2e-${String(i + 1)}`),
  );
  const seats = await Promise.all(pages.map((p) => p.evaluate(() => window.__MR_TEST__?.seat())));
  expect(new Set(seats).size).toBe(4);

  await Promise.all(pages.map((p) => waitPhase(p, Phase.Playing)));
  await Promise.all(pages.slice(1).map((p, i) => autoFire(p, 300 + i * 40, [2, 5, 1][i] ?? 1)));

  // 被拒的開火只通知開火者本人；其他三頁不能因此去同步（netcode §7、lessons L-004）。
  // 第一頁送一發不合法押注（3），再在同一瞬間連發兩發（第二發落在冷卻內）。
  // 被拒之後到下一份快照之間，第一頁不能再有被接受的開火：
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
  // 收到退回時，第一頁的鏡像最多落後伺服器退回的那個 tick 一格；等它自己記到 tick 再晚一個快照間隔的快照，
  // 那一份一定是伺服器在退回之後才產生的。等的是頁面上的事件，不是固定的秒數。
  const rejectedAt = await shooter.evaluate(() => window.__MR_TEST__?.tick() ?? 0);
  await shooter.waitForFunction(
    (t) => window.__MR_TEST__?.checkpoints().points.some((p) => p.tick >= t) ?? false,
    rejectedAt + SNAPSHOT_INTERVAL,
    { timeout: 20_000 },
  );
  await autoFire(shooter, 260, 1);

  await Promise.all(pages.map((p) => waitResult(p)));
  const books = await Promise.all(
    pages.map((p) =>
      p.evaluate(() => {
        const h = window.__MR_TEST__;
        if (h === undefined) throw new Error('沒有測試鉤子');
        return {
          view: h.checkpoints(),
          reconnects: h.reconnectCount(),
          resumes: h.resumeCount(),
        };
      }),
    ),
  );
  auditAll(room, books);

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
  const first = pages[0];
  if (first === undefined) throw new Error('no page');
  await expect(first.getByTestId('result')).toBeVisible({ timeout: 15_000 });
  await first.getByTestId('verify').click();
  const items = first.locator('[data-verify-item]');
  await expect(items).toHaveCount(6);
  await expect(first.locator('[data-verify-item][data-ok="false"]')).toHaveCount(0);
}

/**
 * 逐頁對帳：整局 ROUND_TICKS / SNAPSHOT_INTERVAL 個快照點，每一點比過且一致，或落在那一頁的斷線區間裡；
 * 斷線區間數等於成功接回的次數（一次斷線可能重試好幾次才接上，所以不比排過幾次重連）；四頁收到的同一 tick 伺服器雜湊相同
 * （tick 0 除外，見 serverConflicts）。有重連就記在報告的註記裡，不算失敗；一頁比過的點不到 MIN_COMPARED 時另標警告。
 */
function auditAll(
  room: string,
  books: { view: CheckpointView; reconnects: number; resumes: number }[],
): void {
  const total = ROUND_TICKS / SNAPSHOT_INTERVAL;
  for (const [i, b] of books.entries()) {
    const a = auditCheckpoints(b.view, ROUND_TICKS, SNAPSHOT_INTERVAL);
    const who = `房間 ${room} 第 ${String(i + 1)} 頁（排過 ${String(b.reconnects)} 次重連、接回 ${String(b.resumes)} 次，斷線區間 ${JSON.stringify(b.view.gaps)}）`;
    expect(a.mismatched, `${who}：本機與伺服器的雜湊不同`).toEqual([]);
    expect(a.missing, `${who}：這些快照點沒收到，也不在斷線區間裡`).toEqual([]);
    expect(b.view.gaps, `${who}：斷線區間數要等於成功接回的次數`).toHaveLength(b.resumes);
    expect(a.compared + a.excused.length, `${who}：快照點總數`).toBe(total);
    if (a.compared < total * MIN_COMPARED) {
      test.info().annotations.push({
        type: '警告',
        description: `${who}：只比到 ${String(a.compared)}/${String(total)} 個快照點，這一頁幾乎沒有對到帳`,
      });
    }
    if (a.excused.length > 0) {
      test.info().annotations.push({
        type: '重連',
        description: `${who}：${String(a.excused.length)} 個快照點沒有比（${a.excused.join(', ')}）`,
      });
    }
  }
  expect(
    serverConflicts(books.map((b) => b.view)),
    `房間 ${room}：各頁收到的同一 tick 伺服器雜湊不同`,
  ).toEqual([]);
}
