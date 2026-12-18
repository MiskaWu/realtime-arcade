// L4 弱網路（RULES「弱網路門檻」、docs/acceptance/h-weak-network.md W1–W4）：
// 四種網路條件（tools/netsim）各一位玩家同桌玩三局，每局在收注時間的開頭、中間與截止前不到 1 秒各押一注
// （最後一注照頁面自己的介面截止按確認，見 net.ts 的 lastBet 與 L-828）；
// 另一位在中等條件下每局斷網 5 秒兩次（跨過截止、跨過下一局開局），量網路恢復到畫面追上伺服器的時間。
// 伺服器的實況取自 netsim 和伺服器之間（e2e/net.ts 的 Wire）：每局結束前畫面要和伺服器給的結果、餘額一致，
// 伺服器收到的每一注都要有明確結果，且在結果階段之前畫面上不再有「送出中」。
import { PROFILE_NAMES, percentile, startSampler, stopSampler } from '@arcade/netsim';
import type { ProfileName, Sample } from '@arcade/netsim';
import { expect, test } from '@playwright/test';
import { BetRejectReason } from '../src/gen/baccarat/v1/common_pb';
import {
  LAST_BET_MS,
  LETTERS,
  expectedScreen,
  lastBet,
  probe,
  readScreen,
  seat,
  sleepUntil,
  tryBet,
} from './net';
import type { LastBet, Player, Screen } from './net';

const ROUNDS = 3;
/** 每局前兩注的時機：收注時間的比例（0 是伺服器送出開局、1 是伺服器截止）。 */
const AT = [0.15, 0.5] as const;
/** 最後一注先點押注區的時機（離介面截止至少 1.4 秒：lead 最多 1 秒）；確認由頁面自己在最後一秒內按（lastBet）。 */
const LAST_AREA_AT = 0.8;
/** 每局押幾注。 */
const BETS = AT.length + 1;
/** RULES「仍可下注」：截止前不到 1 秒的注要被收下。最後一注要在伺服器截止前這麼久以內按到確認。 */
const LAST_SECOND_MS = 1_000;
/**
 * 伺服器截止前這麼久再試一次：介面截止至少早 100 ms（規格 table.md §6 的 lead 下限），確認時就該被擋下、送不出去。
 * 看伺服器有沒有收到，不看按鈕：畫面每 100 ms 才更新一次，截止後按鈕可能還亮著，但確認時會再判斷一次。
 */
const PROBE_BEFORE_CUTOFF_MS = 70;
/** 斷網的長度，與每次斷網在階段切換前多久開始。 */
const OUTAGE_MS = 5_000;
const OUTAGE_LEAD_MS = 2_500;
/** RULES：網路恢復到畫面繼續的時間 p95 不超過 2 秒。 */
const RECOVERY_P95_MS = 2_000;
/** RULES：中等（輕度同中等）在介面截止前確認、卻被判晚到的注不超過 1%。 */
const LATE_MAX = 0.01;
/** 這幾種條件要一直維持「連線良好」（仍可下注）；惡劣允許降級成「網路不穩」，但不能重連。 */
const STEADY: readonly ProfileName[] = ['baseline', 'light', 'medium'];
const LATE_CHECKED: readonly ProfileName[] = ['light', 'medium'];

/** 一局對帳：伺服器給的結果與畫面最後顯示的（結果階段結束前一直不一致才算去同步）。 */
interface RoundCheck {
  readonly round: string;
  readonly want: Screen | null;
  readonly got: Screen;
  readonly stuckSending: number;
  /** 截止前那一次有沒有送到伺服器。 */
  readonly probeSent: boolean;
  /** 最後一注。 */
  readonly last: LastBet;
}

function sameScreen(a: Screen, b: Screen): boolean {
  return (
    a.balance === b.balance &&
    a.amount === b.amount &&
    LETTERS.every((l) => a.tags[l].join('|') === b.tags[l].join('|'))
  );
}

/** 押注的玩家：三局、每局三注，結果階段結束前對帳。 */
async function play(p: Player, start: number): Promise<RoundCheck[]> {
  const out: RoundCheck[] = [];
  let after = start;
  for (let i = 0; i < ROUNDS; i++) {
    const o = await p.wire.opened(after);
    after = o.t;
    const span = o.closesAtMs - o.t;
    for (const [k, f] of AT.entries()) {
      await sleepUntil(o.t + f * span);
      await tryBet(p.page, LETTERS[(k + i) % LETTERS.length] ?? 'B');
    }
    await sleepUntil(o.t + LAST_AREA_AT * span);
    const last = await lastBet(
      p.page,
      LETTERS[(AT.length + i) % LETTERS.length] ?? 'B',
      o.closesAtMs,
    );
    await sleepUntil(o.closesAtMs - PROBE_BEFORE_CUTOFF_MS);
    const beforeProbe = p.wire.betsReceived().length;
    await tryBet(p.page, 'P');
    // 截止之後、結果階段之前：每一注都要從「送出中」變成已收下或退回
    const dealt = await p.wire.dealt(o.roundId);
    // 發牌時截止早就過了，截止前送出的都已經到伺服器（伺服器只看到達時刻判晚到）
    const probeSent = p.wire.betsReceived().length > beforeProbe;
    let stuckSending = 0;
    await expect
      .poll(async () => (stuckSending = (await readScreen(p.page)).sending), {
        timeout: Math.max(1_000, dealt.untilMs - Date.now()),
      })
      .toBe(0)
      .catch(() => undefined);
    // 結果階段結束前，畫面要和伺服器給這位玩家的結果一致
    const r = await p.wire.roundResult(o.roundId);
    await sleepUntil(r.t + 500);
    const mine = p.wire.result(o.roundId);
    const want = mine === undefined ? null : expectedScreen(mine);
    let got = await readScreen(p.page);
    // 最後一次讀在結果階段結束前：基準網路下一過結束時刻，下一局的開局就到了，畫面會換掉
    while (want !== null && !sameScreen(got, want) && Date.now() < r.resultUntilMs - 300) {
      await p.page.waitForTimeout(100);
      got = await readScreen(p.page);
    }
    out.push({ round: o.roundId, want, got, stuckSending, probeSent, last });
  }
  return out;
}

/** 斷網的玩家：每局兩次，跨過截止與跨過下一局開局；回傳每次恢復的時刻。 */
async function cutOut(p: Player, start: number): Promise<number[]> {
  const ends: number[] = [];
  let after = start;
  for (let i = 0; i < ROUNDS; i++) {
    const o = await p.wire.opened(after);
    after = o.t;
    await sleepUntil(o.closesAtMs - OUTAGE_LEAD_MS);
    ends.push((await p.net.outage(OUTAGE_MS)).end);
    const r = await p.wire.roundResult(o.roundId);
    await sleepUntil(r.resultUntilMs - OUTAGE_LEAD_MS);
    ends.push((await p.net.outage(OUTAGE_MS)).end);
  }
  // 最後一次恢復之後還要再取樣一段，才量得到它的恢復時間
  await sleepUntil((ends.at(-1) ?? 0) + RECOVERY_P95_MS + 1_000);
  return ends;
}

const ORDER = ['open', 'closing', 'dealing', 'result'];

/** 恢復時間：從網路恢復到畫面的階段追上伺服器在恢復當下的階段（或更後面）。 */
function recoveryOf(samples: readonly Sample[], end: number, target: string): number | null {
  for (const s of samples) {
    if (s.t < end) continue;
    const ph = String(s['phase']);
    const caught =
      ph === target ||
      (target !== 'open' && ph !== 'open' && ORDER.indexOf(ph) > ORDER.indexOf(target));
    if (caught) return s.t - end;
  }
  return null;
}

/** 第一次連線良好之後的樣本（載入中的「連線中」不算）。 */
function afterReady(samples: readonly Sample[]): Sample[] {
  const i = samples.findIndex((s) => s['net'] === 'ok');
  return i < 0 ? [] : samples.slice(i);
}

test('四種網路條件同桌三局：不誤判重連、不去同步、每注都有結果；斷網 5 秒後畫面很快追上', async ({
  browser,
}, info) => {
  test.setTimeout(300_000);
  const baseURL = info.project.use.baseURL;
  if (baseURL === undefined) throw new Error('playwright.config.ts 沒有 baseURL');

  const players = await Promise.all(PROFILE_NAMES.map((p) => seat(browser, baseURL, p, p)));
  const cutter = await seat(browser, baseURL, 'medium', '斷網');
  const everyone = [...players, cutter];
  await Promise.all(everyone.map((p) => startSampler(p.page, probe)));

  const start = Date.now();
  const problems: string[] = [];
  // 一位玩家等不到伺服器的訊息（例如一直重連）時，記下原因與連線次數，其他人照樣跑完
  const failed = (p: Player, e: unknown): void => {
    const why = e instanceof Error ? e.message : String(e);
    problems.push(`${p.label}：${why}；連線開了 ${String(p.net.stats.wsOpened)} 次`);
  };
  const [checks, ends] = await Promise.all([
    Promise.all(
      players.map((p) =>
        play(p, start).catch((e: unknown) => {
          failed(p, e);
          return [];
        }),
      ),
    ),
    cutOut(cutter, start).catch((e: unknown) => {
      failed(cutter, e);
      return [];
    }),
  ]);
  const samples = await Promise.all(everyone.map(async (p) => (await stopSampler(p.page)).samples));

  const report: string[] = [];
  for (const [i, p] of players.entries()) {
    const seen = afterReady(samples[i] ?? []);
    const name = p.label;
    if (p.net.stats.wsOpened !== 1)
      problems.push(`${name}：連線開了 ${String(p.net.stats.wsOpened)} 次（誤判重連）`);
    const recon = seen.filter((s) => s['net'] === 'recon' || s['over'] !== '').length;
    if (recon > 0) problems.push(`${name}：連上之後有 ${String(recon)} 個畫面顯示重連或遮罩`);
    const weak = seen.filter((s) => s['net'] === 'weak').length;
    if (STEADY.includes(p.profile) && weak > 0) {
      problems.push(`${name}：有 ${String(weak)} 個畫面顯示網路不穩（應維持可下注）`);
    }
    // 去同步
    for (const c of checks[i] ?? []) {
      if (c.want !== null && !sameScreen(c.got, c.want)) {
        problems.push(
          `${name}：局 ${c.round} 結果階段結束時畫面 ${JSON.stringify(c.got)}，伺服器 ${JSON.stringify(c.want)}`,
        );
      }
      if (c.stuckSending > 0) {
        problems.push(`${name}：局 ${c.round} 到結果階段還有 ${String(c.stuckSending)} 注送出中`);
      }
      // 介面沒有提早停用：最後一秒內還按得到確認（介面比伺服器早停的 lead 由規格的公式決定，測試照頁面的截止押）
      if (STEADY.includes(p.profile) && !(c.last.pressed && c.last.toServerMs < LAST_SECOND_MS)) {
        problems.push(
          `${name}：局 ${c.round} 的最後一注沒在截止前 ${String(LAST_SECOND_MS)} ms 內按到確認（${c.last.pressed ? `離截止 ${String(Math.round(c.last.toServerMs))} ms 才按` : '沒按到'}，介面早 ${String(Math.round(c.last.leadMs))} ms 停用）`,
        );
      }
    }
    // 每注都有明確結果；晚到比例
    const sent = p.wire.betsReceived();
    const open = sent.filter((id) => p.wire.outcome(id) === null);
    if (open.length > 0) problems.push(`${name}：${String(open.length)} 注伺服器收到了卻沒有回覆`);
    const late = sent.filter((id) => p.wire.outcome(id) === BetRejectReason.LATE).length;
    const accepted = sent.filter((id) => p.wire.outcome(id) === 'accepted').length;
    // 穩定的三種條件每注都要收下（截止前不到 1 秒那注也是：介面沒有提早停用），惡劣至少每局兩注
    const enough = STEADY.includes(p.profile) ? ROUNDS * BETS : ROUNDS * 2;
    if (accepted < enough) {
      problems.push(`${name}：只有 ${String(accepted)} 注被收下（至少 ${String(enough)}）`);
    }
    const probes = (checks[i] ?? []).filter((c) => c.probeSent).length;
    if (STEADY.includes(p.profile) && probes > 0) {
      problems.push(
        `${name}：伺服器截止前 ${String(PROBE_BEFORE_CUTOFF_MS)} ms 確認的 ${String(probes)} 注送到了伺服器（介面截止太晚）`,
      );
    }
    if (LATE_CHECKED.includes(p.profile) && late > LATE_MAX * sent.length) {
      problems.push(
        `${name}：${String(sent.length)} 注裡 ${String(late)} 注晚到，超過 ${String(LATE_MAX * 100)}%`,
      );
    }
    const lasts = (checks[i] ?? []).map((c) => c.last);
    const ms = (v: number): string => (Number.isNaN(v) ? '?' : String(Math.round(v)));
    report.push(
      `${name}：送出 ${String(sent.length)}、收下 ${String(accepted)}、晚到 ${String(late)}、網路不穩畫面 ${String(weak)}、` +
        `最後一注離截止 ${lasts.map((l) => (l.pressed ? ms(l.toServerMs) : '沒按到')).join('／')} ms、` +
        `介面早停 ${lasts.map((l) => ms(l.leadMs)).join('／')} ms`,
    );
  }

  // 斷網 5 秒後恢復
  const cut = afterReady(samples[players.length] ?? []);
  if (cutter.net.stats.wsOpened !== 1)
    problems.push(`斷網：連線開了 ${String(cutter.net.stats.wsOpened)} 次（斷網 5 秒不該重連）`);
  if (cut.some((s) => s['net'] === 'recon')) problems.push('斷網：畫面出現重連中');
  const recovered: number[] = [];
  for (const end of ends) {
    const target = cutter.wire.phaseAt(end);
    const ms = target === null ? null : recoveryOf(cut, end, target);
    if (ms === null)
      problems.push(`斷網：${String(end)} 恢復後畫面一直沒追上伺服器（${String(target)}）`);
    else recovered.push(ms);
  }
  if (recovered.length === ends.length && ends.length > 0) {
    const p95 = percentile(recovered, 0.95);
    report.push(
      `斷網：${String(ends.length)} 次，恢復 ${recovered.join('、')} ms，p95 ${String(p95)} ms`,
    );
    if (p95 > RECOVERY_P95_MS)
      problems.push(`斷網：恢復時間 p95 ${String(p95)} ms，超過 ${String(RECOVERY_P95_MS)} ms`);
  }
  info.annotations.push({ type: 'weak-network', description: report.join('；') });
  // 量到的數字附在報告裡（playwright-report/data），PR 的證據直接引用
  await info.attach('weak-network', {
    body: `[weak-network] ${report.join('；')}`,
    contentType: 'text/plain',
  });

  expect(problems, report.join('\n')).toEqual([]);
  await Promise.all(everyone.map((p) => p.ctx.close()));
});

/** 扣住伺服器送出的下一個 Pong：送出的當下斷網 ms 毫秒，這一個時鐘樣本的往返就多出 ms。 */
async function holdNextPong(p: Player, ms: number): Promise<void> {
  const after = Date.now();
  await p.wire.when(
    'Pong',
    (x) => x.t > after && x.msg.payload.case === 'pong',
    () => {
      p.net.startOutage();
    },
  );
  await sleepUntil(Date.now() + ms);
  p.net.endOutage();
}

/** 扣住幾個 Pong、各多久：中等條件 9 個樣本裡有 2 個多 0.8 秒，lead 約 0.67～1 秒（規格 table.md §6 的公式），比 LAST_BET_MS 大。 */
const SLOW_PONGS = 2;
const SLOW_PONG_MS = 800;

test('中等條件下有幾次往返特別慢、介面依規格提早停用時，最後一注照樣押得到、被收下（L-828）', async ({
  browser,
}, info) => {
  const baseURL = info.project.use.baseURL;
  if (baseURL === undefined) throw new Error('playwright.config.ts 沒有 baseURL');
  const p = await seat(browser, baseURL, 'medium', '往返變慢');
  // 連上時連發 5 個 Ping、之後每 2 秒一個：連上 8 秒後才開的局，扣之前已經有 9 個樣本（樣本越少，慢的那兩個佔越重）
  const o = await p.wire.opened(Date.now() + 8_000);
  await sleepUntil(o.t + 1_500);
  for (let i = 0; i < SLOW_PONGS; i++) await holdNextPong(p, SLOW_PONG_MS);
  await sleepUntil(o.t + LAST_AREA_AT * (o.closesAtMs - o.t));
  const last = await lastBet(p.page, 'B', o.closesAtMs);
  await p.wire.dealt(o.roundId);
  const sent = p.wire.betsReceived();
  expect(last.pressed, '介面還收注時沒有按到確認').toBe(true);
  expect(sent).toHaveLength(1);
  expect(p.wire.outcome(sent[0] ?? '')).toBe('accepted');
  // 重現條件有生效：介面比伺服器早停的時間超過 LAST_BET_MS，固定在伺服器截止前 LAST_BET_MS 押就押不到
  expect(last.leadMs).toBeGreaterThan(LAST_BET_MS);
  await p.ctx.close();
});
