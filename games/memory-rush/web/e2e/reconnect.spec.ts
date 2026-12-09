// L4：斷線重連（netcode §9）——以快照整個取代狀態、序號只往上接（lessons L-003）、不去同步。
import { type PlaywrightTestArgs, expect, test } from '@playwright/test';
import { Phase, aimAt, atLeast, joinGame, sampleAround, serverHash, waitPhase } from './helpers';

test('局中斷線：重連後追上、雜湊與伺服器一致、可繼續開火', async ({ page, request }) => {
  await joinGame(page, 'e2e-reconnect');
  await waitPhase(page, Phase.Playing);
  const angle = await aimAt(page, -100);
  let lastSeq = 0;
  for (let i = 0; i < 3; i++) {
    lastSeq = await page.evaluate((a) => window.__MR_TEST__?.fire(a, 1) ?? 0, angle);
    await atLeast(page, 250);
  }
  expect(lastSeq).toBeGreaterThan(0);

  // 在途的開火還沒確認時就斷線
  await page.evaluate((a) => {
    window.__MR_TEST__?.fire(a, 1);
    window.__MR_TEST__?.dropConnection();
  }, angle);
  await page.waitForFunction(() => (window.__MR_TEST__?.reconnectCount() ?? 0) >= 1);
  await page.waitForFunction(() => window.__MR_TEST__?.connStatus() === 'open', undefined, {
    timeout: 10_000,
  });

  // 重連後 tick 繼續前進，下一個快照點的雜湊與伺服器相同
  const t0 = await page.evaluate(() => window.__MR_TEST__?.tick() ?? 0);
  await page.waitForFunction((x) => (window.__MR_TEST__?.tick() ?? 0) >= x + 45, t0);
  const now = await page.evaluate(() => window.__MR_TEST__?.tick() ?? 0);
  const snapTick = Math.floor((now - 5) / 20) * 20;
  const room = await page.evaluate(() => window.__MR_TEST__?.roomId() ?? '');
  expect(await page.evaluate((x) => window.__MR_TEST__?.hashAt(x), snapTick)).toBe(
    await serverHash(request, room, snapTick),
  );
  expect(await page.evaluate(() => window.__MR_TEST__?.desyncCount())).toBe(0);

  // 序號不倒退：重連後的下一發大於斷線前送出的任何一發，而且被接受。
  // 「之前送過的序號」與開火在同一個 JS 工作內讀，清單裡只有這發之前的；序號被重用時直接失敗（lessons L-003、L-040）。
  const { before, seqs } = await sampleAround(page, [{ angle, bet: 1 }]);
  const next = seqs[0] ?? 0;
  expect(next).toBeGreaterThan(Math.max(lastSeq, ...before.predictions.map((p) => p.clientSeq)));
  await page.waitForFunction(
    (seq) =>
      window.__MR_TEST__?.predictions().some((p) => p.clientSeq === seq && p.status === 'bound'),
    next,
    { timeout: 2_000 },
  );
});

test('斷網 3 秒（Chromium 離線模擬）：看門狗判定斷線、恢復後重連、雜湊一致', async ({
  page,
  context,
  request,
}) => {
  await offline3s({ page, context, request }, false);
});

test('斷網 3 秒、全程按住連射：不會用完重連額度，恢復後一樣接回', async ({
  page,
  context,
  request,
}) => {
  await offline3s({ page, context, request }, true);
});

async function offline3s(
  { page, context, request }: Pick<PlaywrightTestArgs, 'page' | 'context' | 'request'>,
  holding: boolean,
): Promise<void> {
  await joinGame(page, 'e2e-offline');
  await waitPhase(page, Phase.Playing);
  await atLeast(page, 500);
  if (holding) {
    // 斷線前送出的幾發會在離線期間陸續逾時
    const vp = page.viewportSize();
    if (vp === null) throw new Error('no viewport');
    await page.mouse.move(vp.width / 2, vp.height / 3);
    await page.mouse.down();
    await page.waitForFunction(() => (window.__MR_TEST__?.predictions().length ?? 0) >= 3);
  }
  const t0 = await page.evaluate(() => window.__MR_TEST__?.tick() ?? 0);
  await context.setOffline(true);
  await atLeast(page, 3_000);
  // 離線期間收不到 Frame：tick 停住（機器慢只會走得更少）
  expect((await page.evaluate(() => window.__MR_TEST__?.tick() ?? 0)) - t0).toBeLessThan(30);
  // 1 秒看門狗觸發重連：等頁面回報，不在固定的秒數斷定已經發生（lessons L-902）
  await expect
    .poll(() => page.evaluate(() => window.__MR_TEST__?.reconnectCount() ?? 0), {
      message: '離線期間看門狗沒有觸發重連',
      timeout: 2_000, // 已經離線 3 秒、看門狗 1 秒就該觸發：不用等到預設的上限
    })
    .toBeGreaterThan(0);
  await context.setOffline(false);
  await page.waitForFunction(() => window.__MR_TEST__?.connStatus() === 'open', undefined, {
    timeout: 10_000,
  });
  const t1 = await page.evaluate(() => window.__MR_TEST__?.tick() ?? 0);
  await page.waitForFunction((x) => (window.__MR_TEST__?.tick() ?? 0) >= x + 45, t1);
  const now = await page.evaluate(() => window.__MR_TEST__?.tick() ?? 0);
  const snapTick = Math.floor((now - 5) / 20) * 20;
  const room = await page.evaluate(() => window.__MR_TEST__?.roomId() ?? '');
  expect(await page.evaluate((x) => window.__MR_TEST__?.hashAt(x), snapTick)).toBe(
    await serverHash(request, room, snapTick),
  );
  expect(await page.evaluate(() => window.__MR_TEST__?.desyncCount())).toBe(0);
}
