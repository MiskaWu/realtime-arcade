// 第五款的驗算（game-rules §9.4、驗收 H11）：數字全部來自 neon-hive §10 的測試向量（和伺服器的
// internal/fair、internal/app 的 TestNeonHiveChainVectors 同一組）。這裡對不上，代表瀏覽器和伺服器算的不是同一件事。
import { describe, expect, test } from 'vitest';
import type { HistoryEntry, MeterState, Round, Win } from '../shared/domain';
import { NEON_HIVE } from '../shared/titles/neon-hive';
import { CHAIN_UNKNOWN, commitOf, replay, verifiable, verify, versionHash } from './verify';

const SERVER = '000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f';
const CLIENT = 'player-seed-01';
const K = 'dc8d33d3fafc78cd8ed9339ce7e3d9dcac0cbbca01011299c8886538abeddfb3';
const HASH = 'fc23d8ebeb8ef7fe3700a983ae34a88a158bc152ff4706f2334646bc19581555';
const COMMIT = 'be5f0ef4c8fe82c2d6549fffbf36fd8c72d697bd625580c98e277c7212c410f2';
const V = NEON_HIVE.versions[0];
if (V === undefined) throw new Error('第五款沒有版本');

/** 規格表格的盤面（上／中／下三列）轉成局紀錄的順序（第 1 輪由上到下，再第 2 輪…）。 */
function board(rows: string): string[] {
  const byCode = new Map(NEON_HIVE.symbols.map((s) => [s.code, s.id]));
  const grid = rows.split('/').map((r) => r.trim().split(' '));
  const out: string[] = [];
  for (let reel = 0; reel < NEON_HIVE.reels; reel++) {
    for (const row of grid) out.push(byCode.get(row[reel] ?? '') ?? '?');
  }
  return out;
}

const ways = (symbol: string, count: number, multiplier: number): Win => ({
  line: 0,
  symbol,
  count,
  multiplier,
  amount: multiplier,
});

test('§10.2 的版本雜湊與 §10 的承諾（標準文字含收集條的機制那一行）', () => {
  expect(versionHash(NEON_HIVE, V)).toBe(HASH);
  expect(commitOf(SERVER, HASH, 1)).toBe(COMMIT);
});

test.each([
  [2, [4, 29, 19, 12, 23], 'O N O A B / D W A Q F / D B K K O', [ways('FLOWER', 3, 6)]],
  [13, [27, 24, 29, 14, 11], 'K F N K O / Q O W B A / N A B F B', []],
  [37, [9, 27, 12, 21, 14], 'J K A W Q / K Q K J F / Q N B B J', [ways('KING', 4, 8)]],
] as const)(
  '§10 nonce %i：停點、盤面、路數（花蜜是 scatter，不進路數）',
  (nonce, stops, rows, wins) => {
    const got = replay(NEON_HIVE, V, K, nonce, 1);
    expect(got.stops).toEqual(stops);
    expect(got.window).toEqual(board(rows));
    expect(got.wins).toEqual(wins);
  },
);

// §10.1：[nonce, 線注, 局前格數, 局前存量, 花蜜, 局後格數, 局後存量, 付出, 路數贏分]
const STEPS = [
  [2, 1, 0, 0, 1, 1, 8, 0, 6],
  [4, 1, 1, 8, 1, 2, 16, 0, 0],
  [8, 1, 2, 16, 1, 3, 24, 0, 0],
  [12, 1, 3, 24, 1, 4, 32, 0, 0],
  [13, 1, 4, 32, 2, 6, 48, 0, 0],
  [15, 1, 6, 48, 1, 7, 56, 0, 0],
  [20, 5, 7, 56, 1, 8, 96, 0, 40],
  [21, 5, 8, 96, 2, 10, 176, 0, 215],
  [24, 5, 10, 176, 1, 11, 216, 0, 0],
  [27, 5, 11, 216, 1, 12, 256, 0, 40],
  [29, 5, 12, 256, 2, 14, 336, 0, 0],
  [30, 5, 14, 336, 3, 17, 456, 0, 0],
  [31, 5, 17, 456, 1, 18, 496, 0, 55],
  [37, 5, 18, 496, 1, 0, 0, 536, 40],
  [39, 5, 0, 0, 2, 2, 80, 0, 0],
] as const;
/** 沒有花蜜的局的路數贏分（積分）；沒列的是 0。 */
const PLAIN: Readonly<Record<number, number>> = {
  0: 8,
  6: 8,
  10: 6,
  11: 3,
  17: 27,
  22: 40,
  26: 40,
  32: 20,
  33: 1075,
  36: 650,
};

/** §10.1 的 40 局，照伺服器會送來的欄位組成；盤面與路數用重算（上面三局已經對過規格）。 */
function chain(): Round[] {
  if (V === undefined) return [];
  const out: Round[] = [];
  let prev: MeterState = { cells: 0, banked: 0, lastRoundId: '' };
  let balance = 5000;
  for (let n = 0; n < 40; n++) {
    const lineBet = n < 20 ? 1 : 5;
    const got = replay(NEON_HIVE, V, K, n, lineBet);
    const s = STEPS.find((x) => x[0] === n);
    const roundId = `r${n}`;
    const after: MeterState =
      s === undefined
        ? { ...prev, lastRoundId: roundId }
        : { cells: s[5], banked: s[6], lastRoundId: roundId };
    const paid = s?.[7] ?? 0;
    expect(got.totalWin, `第 ${n} 局的路數贏分`).toBe(s?.[8] ?? PLAIN[n] ?? 0);
    if (s !== undefined)
      expect(prev, `第 ${n} 局的局前`).toMatchObject({ cells: s[2], banked: s[3] });
    const totalWin = got.totalWin + paid;
    const totalBet = 25 * lineBet;
    out.push({
      roundId,
      titleId: 'neon-hive',
      versionId: 'rtp96',
      versionHash: HASH,
      rulesVersion: 1,
      lineBet,
      totalBet,
      commit: COMMIT,
      clientSeed: CLIENT,
      nonce: n,
      stops: got.stops,
      window: got.window,
      wins: got.wins,
      totalWin,
      balanceBefore: balance,
      balanceAfter: balance - totalBet + totalWin,
      timeMs: 1_765_000_000_000 + n * 1000,
      values: [],
      subs: [],
      meter: { before: prev, after, drops: s?.[4] ?? 0, paid },
    });
    balance = balance - totalBet + totalWin;
    prev = after;
  }
  return out;
}

const entry = (round: Round): HistoryEntry => ({ round, acked: true, serverSeed: SERVER });

/** 紀錄頁（由新到舊）；over 改掉其中幾局。 */
function page(over: Readonly<Record<number, (r: Round) => Round>> = {}): HistoryEntry[] {
  return chain()
    .map((r) => entry(over[r.nonce]?.(r) ?? r))
    .reverse();
}

/** 驗算 nonce 那一局，回傳不符的欄位（照步驟）。 */
function failed(nonce: number, entries: HistoryEntry[]) {
  const e = entries.find((x) => x.round.nonce === nonce);
  if (e === undefined) throw new Error(`紀錄頁沒有 ${nonce}`);
  const v = verify(NEON_HIVE, e, entries, 50, []);
  if (v === null) throw new Error('沒有揭露');
  return Object.fromEntries(
    v.steps.filter((s) => !s.ok).map((s) => [s.key, s.diffs.map((d) => d.field)]),
  );
}

const withoutMeter = (r: Round): Round => {
  const copy = { ...r };
  delete copy.meter;
  return copy;
};

const meter = (r: Round) => {
  if (r.meter === undefined) throw new Error('沒有收集條');
  return r.meter;
};

describe('第五款的整局驗算（§9.4）', () => {
  test('收集條的款式提供重算', () => {
    expect(verifiable(NEON_HIVE)).toBe(true);
  });

  test('§10.1 的 40 局每一局都相符，第 8 步（前後局）也在步驟裡', () => {
    const entries = page();
    for (const e of entries) {
      const v = verify(NEON_HIVE, e, entries, 50, []);
      expect(v?.ok, `第 ${e.round.nonce} 局`).toBe(true);
      expect(v?.steps.map((s) => s.key)).toContain('chain');
    }
  });

  test('滿格那一局（nonce 37）：付出改了是不符，寫出差在付出', () => {
    const entries = page({ 37: (r) => ({ ...r, meter: { ...meter(r), paid: 500 } }) });
    expect(failed(37, entries)).toEqual({ result: ['meter_paid'] });
  });

  test('局後改了：這一局的結果不符，下一局的前後局也不符', () => {
    const entries = page({
      31: (r) => ({ ...r, meter: { ...meter(r), after: { ...meter(r).after, cells: 17 } } }),
    });
    expect(failed(31, entries)).toEqual({ result: ['meter_after.cells'] });
    expect(failed(32, entries)).toEqual({ chain: ['meter_before.cells'] });
  });

  test('局前改了：照改過的局前算出的付出對不上，和上一局的局後也對不上', () => {
    const entries = page({
      37: (r) => ({ ...r, meter: { ...meter(r), before: { ...meter(r).before, banked: 400 } } }),
    });
    // 紀錄的總贏分是照紀錄的付出加的，重算的付出不同，總贏分也跟著不同
    expect(failed(37, entries)).toEqual({
      result: ['meter_paid', 'total_win'],
      chain: ['meter_before.banked'],
    });
  });

  test('花蜜數改了：照重算盤面上的花蜜數比，局後與付出照重算的花蜜數算', () => {
    const entries = page({ 37: (r) => ({ ...r, meter: { ...meter(r), drops: 2 } }) });
    expect(failed(37, entries)).toEqual({ result: ['meter_drops'] });
  });

  test('總贏分不等於路數加付出：不符', () => {
    const entries = page({
      37: (r) => ({ ...r, totalWin: 40, balanceAfter: r.balanceAfter - 536 }),
    });
    expect(failed(37, entries)).toEqual({ result: ['total_win'] });
  });

  test('記的上一局不是紀錄頁上的前一局：不符', () => {
    const entries = page({
      37: (r) => ({
        ...r,
        meter: { ...meter(r), before: { ...meter(r).before, lastRoundId: 'r35' } },
      }),
    });
    expect(failed(37, entries)).toEqual({ chain: ['meter_before.last_round_id'] });
  });

  test('局後記的局號不是這一局：不符', () => {
    const entries = page({
      37: (r) => ({ ...r, meter: { ...meter(r), after: { ...meter(r).after, lastRoundId: 'x' } } }),
    });
    expect(failed(37, entries)).toEqual({ result: ['meter_after.last_round_id'] });
  });

  test('鏈的第一局記的上一局不在紀錄頁：相符，但寫「這一局之前的收集條驗不到」', () => {
    const entries = page().filter((e) => e.round.nonce >= 30);
    const first = entries.at(-1);
    if (first === undefined) throw new Error('空的');
    // 紀錄頁是滿的（limit 等於筆數）：更早的局超出紀錄頁，序號那一步也只核對看得到的
    const v = verify(NEON_HIVE, first, entries, entries.length, []);
    expect(v?.ok).toBe(true);
    expect(v?.steps.find((s) => s.key === 'chain')?.note).toBe(CHAIN_UNKNOWN);
    expect(CHAIN_UNKNOWN).toBe('這一局之前的收集條驗不到');
  });

  test('上一局是空的（第一次玩）：局前必須是 0 格、0 積分', () => {
    expect(failed(0, page())).toEqual({});
    const entries = page({
      0: (r) => ({
        ...r,
        meter: { ...meter(r), before: { ...meter(r).before, cells: 3, banked: 24 } },
      }),
    });
    expect(failed(0, entries)).toMatchObject({
      chain: ['meter_before.cells', 'meter_before.banked'],
    });
  });

  test('收集條的款式卻沒有收集條的欄位：不符', () => {
    const entries = page({ 5: withoutMeter });
    expect(failed(5, entries)).toMatchObject({ result: ['meter'] });
  });
});
