// L4 斷線時的行為（RULES「斷線時的行為」、規格 table.md §9、docs/acceptance/h-weak-network.md D1–D6）：
// 一位玩家在基準網路下，於一局的各個時機被切斷連線（tools/netsim 的 cut：頁面收到異常關閉，伺服器那端也關掉，
// 還沒送出的訊息丟掉），重連後看畫面。切斷的時刻用伺服器那一端的紀錄（e2e/net.ts 的 Wire）對準：
// 伺服器一送出「收下」就切，這則回覆就送不到頁面；斷網中確認的注，切斷時一起丟掉，伺服器沒收到。
import { startSampler, stopSampler } from '@arcade/netsim';
import { expect, test } from '@playwright/test';
import { Area } from '../src/gen/baccarat/v1/common_pb';
import { SHOW } from '../src/state/show';
import { expectedScreen, hex, probe, readScreen, seat, sleepUntil, tryBet } from './net';

/** 翻牌時刻的容許誤差：畫面每 100 ms 更新一次，加上取樣與時鐘估計。 */
const REVEAL_TOL_MS = 300;

/**
 * 即時收到的局，每張牌在畫面上翻開的時刻（art-direction §6.1 的時間軸表；r 是伺服器的翻牌時刻，順序閒、莊、閒、莊、補牌）：
 * 先翻閒家兩張再翻莊家，所以只有前四張會晚；補牌不晚。
 */
function liveFaces(r: readonly number[]): number[] {
  const [p1, b1, p2, b2, ...third] = r;
  if (p1 === undefined || b1 === undefined || p2 === undefined || b2 === undefined) {
    throw new Error(`發牌只有 ${String(r.length)} 張`);
  }
  const banker = Math.max(b1, p2 + SHOW.PAIR_GAP);
  return [
    Math.max(p1, p2 - SHOW.PAIR_GAP),
    banker,
    p2,
    Math.max(b2, banker + SHOW.BANKER_GAP),
    ...third,
  ];
}

test('斷線時的行為：按確認前、送出後、發牌中、結果中、錯過一局', async ({ browser }, info) => {
  test.setTimeout(240_000);
  const baseURL = info.project.use.baseURL;
  if (baseURL === undefined) throw new Error('playwright.config.ts 沒有 baseURL');
  const p = await seat(browser, baseURL, 'baseline', '斷線');
  // 旁觀的人一直連著：斷線那位離線時伺服器不送它任何訊息，之後幾局何時開局看旁觀者那端
  const watcher = await seat(browser, baseURL, 'baseline', '旁觀');
  const { page, net, wire } = p;
  const stage = page.locator('.stage');
  const toast = page.locator('[data-h=toast]');
  const back = async (): Promise<void> => {
    await expect(stage).toHaveAttribute('data-net', 'recon');
    await expect(stage).toHaveAttribute('data-net', 'ok', { timeout: 15_000 });
  };
  await startSampler(page, probe);
  await startSampler(watcher.page, probe);

  const a = await wire.opened(Date.now());
  await sleepUntil(a.t + 1_000);

  // D1 下注中、按確認之前：未確認的籌碼收回，不送出
  await page.locator('button[data-area=P]').click();
  await expect(page.locator('[data-my=P] .draft')).toHaveText('押 100');
  net.cut();
  await expect(toast).toHaveText('未確認的籌碼已收回');
  await back();
  await expect(page.locator('[data-my=P] span')).toHaveCount(0);

  // D2 送出後、收到回覆前，伺服器收到了：一送出「收下」就切斷，回覆送不到；重連後照快照顯示已收下
  const t2 = Date.now();
  const accepted = wire.when(
    '「收下」',
    (h) => h.t > t2 && h.msg.payload.case === 'betAccepted',
    () => {
      net.cut();
    },
  );
  expect(await tryBet(page, 'B')).toBe(true);
  const acc = (await accepted).msg.payload;
  if (acc.case !== 'betAccepted' || acc.value.bet === undefined) throw new Error('不是收下');
  const keptId = hex(acc.value.bet.betId);
  await back();
  await expect(page.locator('[data-my=B] span')).toHaveText(['100']);
  await expect(page.locator('[data-my=B] .placed')).toHaveCount(1);

  // D3 送出後、伺服器沒收到：斷網中確認，切斷時這注跟著丟掉；重連後說沒有送到、沒有扣積分，不自動補送
  const before = await readScreen(page);
  net.startOutage();
  expect(await tryBet(page, 'T')).toBe(true);
  await expect(page.locator('[data-my=T] .sending')).toHaveText('100 送出中');
  net.cut();
  net.endOutage();
  await expect(toast).toContainText('沒有送到，沒有扣積分');
  await expect(stage).toHaveAttribute('data-net', 'ok', { timeout: 15_000 });
  await expect(page.locator('[data-my=T] span')).toHaveCount(0);
  expect((await readScreen(page)).balance).toBe(before.balance);

  // D4 已截止、發牌中：第一張翻開後切斷；回來時已翻開的牌照樣顯示，其餘依原時刻翻
  const d = await wire.dealt(a.roundId);
  const firstReveal = d.reveals[0];
  if (firstReveal === undefined) throw new Error('發牌沒有牌');
  await sleepUntil(firstReveal + 300);
  const cutAt = Date.now();
  net.cut();
  await back();

  // D5 結果展示中：切斷後回來，看到這局的結果、自己的回報與新餘額
  const r = await wire.roundResult(a.roundId);
  await sleepUntil(r.t + 800);
  net.cut();
  await back();
  const mineA = wire.result(a.roundId);
  if (mineA === undefined) throw new Error(`伺服器沒有給局 ${a.roundId} 的結果`);
  const wantA = expectedScreen(mineA);
  await expect
    .poll(() => readScreen(page))
    .toMatchObject({
      balance: wantA.balance,
      amount: wantA.amount,
      tags: wantA.tags,
    });

  // D6 錯過一局以上：下一局押一注後斷網，整整錯過那局的結算和再下一局，回來時看到最近一局有自己注的結果
  // 兩邊記下同一則開局的時刻差幾毫秒：從 1 秒之後找，才不會又找到同一局
  const b = await watcher.wire.opened(a.t + 1_000);
  await sleepUntil(b.t + 1_500);
  expect(await tryBet(page, 'P')).toBe(true);
  await expect(page.locator('[data-my=P] .placed')).toHaveText('100');
  net.startOutage();
  net.cut();
  const c = await watcher.wire.opened(b.t + 1_000);
  const dRound = await watcher.wire.opened(c.t + 1_000);
  net.endOutage();
  await expect(stage).toHaveAttribute('data-net', 'ok', { timeout: 20_000 });
  const mineB = wire.result(b.roundId);
  if (mineB === undefined) throw new Error(`重連的快照沒有附局 ${b.roundId} 的結果`);
  const wantB = expectedScreen(mineB);
  await expect(toast).toHaveText(`上一局${wantB.amount}`);
  expect((await readScreen(page)).balance).toBe(wantB.balance);

  // 發牌中斷線那段：每個畫面翻開的牌都不早於伺服器的翻牌時刻；接回來之前照即時的節奏（先閒後莊），
  // 每張最晚到那張牌在時間軸上的時刻；接回來之後（快照帶來的局）就跟伺服器的翻牌時刻一致。
  // 斷線的那位不到一秒就接回來，即時那一半幾乎量不到；旁觀的人一直連著，整局（含補牌）都照即時的節奏量
  const { samples } = await stopSampler(page);
  const dealing = samples.filter((s) => s.t >= cutAt && s.t <= d.untilMs);
  const reconAt = dealing.find((s) => s['net'] === 'recon')?.t ?? Infinity;
  const onlineAt = dealing.find((s) => s.t > reconAt && s['net'] === 'ok')?.t ?? Infinity;
  const shown = (t: number, at: readonly number[] = d.reveals): number =>
    at.filter((x) => x <= t).length;
  const live = liveFaces(d.reveals);
  /** 翻開的牌數不對的取樣：比伺服器的翻牌時刻早，或比 latest（每張最晚的時刻）晚。 */
  const wrong = (of: typeof samples, latest: (t: number) => readonly number[]): string[] =>
    of
      .filter(
        (s) =>
          Number(s['cards']) < shown(s.t - REVEAL_TOL_MS, latest(s.t)) ||
          Number(s['cards']) > shown(s.t + REVEAL_TOL_MS),
      )
      .map((s) => `${String(s.t)}:${String(s['cards'])}/${String(shown(s.t))}`);
  expect(wrong(dealing, (t) => (t < onlineAt ? live : d.reveals))).toEqual([]);
  expect(dealing.filter((s) => s.t < onlineAt).length).toBeGreaterThan(0);
  expect(dealing.filter((s) => s.t >= onlineAt).length).toBeGreaterThan(10);
  const watched = (await stopSampler(watcher.page)).samples.filter(
    (s) => s.t >= d.t + REVEAL_TOL_MS && s.t <= d.untilMs,
  );
  expect(wrong(watched, () => live)).toEqual([]);
  expect(watched.length).toBeGreaterThan(20);

  // 不自動補送：伺服器收到的注沒有重複；斷網中確認的那注（和）始終沒有送到
  const got = wire.betsReceived();
  expect(new Set(got).size).toBe(got.length);
  expect(got.filter((id) => id === keptId)).toHaveLength(1);
  const ties = wire.up.filter(
    (h) => h.msg.payload.case === 'placeBet' && h.msg.payload.value.area === Area.TIE,
  );
  expect(ties).toHaveLength(0);
  const summary = `局 ${a.roundId}、${b.roundId}（錯過 ${c.roundId}，回到 ${dRound.roundId}）；連線開了 ${String(net.stats.wsOpened)} 次`;
  info.annotations.push({ type: 'disconnect', description: summary });
  await info.attach('disconnect', { body: `[disconnect] ${summary}`, contentType: 'text/plain' });
  await Promise.all([p.ctx.close(), watcher.ctx.close()]);
});
