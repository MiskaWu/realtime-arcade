import { describe, expect, test } from 'vitest';
import { cascadeOf, cascadePlan, hits } from './cascade';
import type { Cascade, Round, Win } from './domain';
import { NEON_GLACIER } from './titles/neon-glacier';

const t = NEON_GLACIER;
const f = cascadeOf(t);
if (f === null) throw new Error('第四款要有連消');

/** 規格 §10 的寫法：上／中／下三列，每列第 1 到第 5 輪；換成盤面（第 1 輪由上到下，再第 2 輪…）。 */
function board(s: string): string[] {
  const rows = s.split('／').map((r) => r.trim().split(' '));
  const id = (c: string) => t.symbols.find((x) => x.code === c)?.id ?? c;
  return Array.from({ length: 15 }, (_, i) => id(rows[i % 3]?.[Math.floor(i / 3)] ?? ''));
}

const win = (symbol: string, count: number, multiplier: number, bet = 1): Win => ({
  line: 0,
  symbol,
  count,
  multiplier,
  amount: multiplier * bet,
});

function round(base: string, wins: Win[], drops: [string, Win[]][], bet = 1): Round {
  const subs = drops.map(([b, w], i) => ({
    index: i + 1,
    stops: [0, 0, 0, 0, 0],
    window: board(b),
    wins: w,
    values: [],
  }));
  const total = [...wins, ...subs.flatMap((s) => s.wins)].reduce((a, w) => a + w.amount, 0);
  return {
    roundId: 'r',
    titleId: t.id,
    versionId: 'rtp96',
    versionHash: '',
    rulesVersion: 1,
    lineBet: bet,
    totalBet: 25 * bet,
    commit: '',
    clientSeed: '',
    nonce: 0,
    stops: [0, 0, 0, 0, 0],
    window: board(base),
    wins,
    totalWin: total,
    balanceBefore: 0,
    balanceAfter: 0,
    timeMs: 0,
    values: [],
    subs,
  };
}

// neon-glacier 規格 §10 nonce 17：AXE 4 連（第 4 輪是冰晶），掉 1 次 KING 3 連 ×2，再掉 1 次沒有中獎。
const n17 = round(
  'Q X J W K ／ X A P F F ／ K K X I A',
  [win('AXE', 4, 36)],
  [
    ['J F K J K ／ Q A J F F ／ K K P I A', [win('KING', 3, 10)]],
    ['K P I J K ／ J F J F F ／ Q A P I A', []],
  ],
);

describe('cascadePlan', () => {
  test('沒有子局的局不播', () => {
    expect(cascadePlan(t, round('K A X S J ／ F K F S I ／ A S A S F', [], []), f)).toBeNull();
  });

  test('規格 §10 nonce 17：每一盤中獎的格子、掉了幾列、倍數與累計', () => {
    const p = cascadePlan(t, n17, f);
    expect(p?.drops).toBe(2);
    expect(p?.capped).toBe(false);
    const [b0, b1, b2] = p?.boards ?? [];
    // 第 1 輪中間、第 2 輪上、第 3 輪下的冰斧，加上第 4 輪上的冰晶。
    expect(b0).toMatchObject({ hit: [1, 3, 8, 9], step: 0, multiplier: 1, amount: 36, sum: 36 });
    expect(b0?.fall).toEqual(Array(15).fill(0));
    expect(b0?.fresh).toEqual([]);
    // 消掉 1、3、8、9：第 1 輪的 Q 掉 1 列、K 不動；第 3 輪三格都掉 1 列；第 4 輪的 F、I 不動。
    expect(b1).toMatchObject({ hit: [2, 5, 6], step: 1, multiplier: 2, amount: 10, sum: 46 });
    expect(b1?.fall).toEqual([1, 1, 0, 1, 0, 0, 1, 1, 1, 1, 0, 0, 0, 0, 0]);
    expect(b1?.fresh).toEqual([0, 3, 6, 9]);
    expect(b2).toMatchObject({ hit: [], step: 2, multiplier: 3, amount: 0, sum: 46 });
    expect(b2?.fall).toEqual([1, 1, 1, 1, 1, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0]);
    expect(b2?.fresh).toEqual([0, 3, 6]);
  });

  test('規格 §10 nonce 387：第 4 次起倍數停在 ×8，累計等於總贏分', () => {
    const r = round(
      'K A X S J ／ F K F S I ／ A S A S F',
      [win('ACE', 3, 5)],
      [
        ['X X P S J ／ K K X S I ／ F S F S F', [win('AXE', 3, 24)]],
        ['Q F J S J ／ K K P S I ／ F S F S F', [win('FLAKE', 3, 30)]],
        ['J P K S J ／ Q K J S I ／ K S P S F', [win('KING', 3, 25)]],
        ['K W I S J ／ J P J S I ／ Q S P S F', [win('JACK', 3, 24)]],
        ['P J F S J ／ K P I S I ／ Q S P S F', [win('PENGUIN', 3, 144)]],
        ['I Q I S J ／ K J F S I ／ Q S I S F', []],
      ],
    );
    const p = cascadePlan(t, r, f);
    expect(p?.boards.map((b) => b.multiplier)).toEqual([1, 2, 3, 5, 8, 8, 8]);
    expect(p?.boards.map((b) => b.step)).toEqual([0, 1, 2, 3, 4, 4, 4]);
    expect(p?.boards.at(-1)?.sum).toBe(r.totalWin);
    expect(r.totalWin).toBe(252);
    expect(p?.boards[1]?.fall.slice(0, 9)).toEqual([1, 1, 1, 1, 0, 0, 1, 1, 1]);
    expect(p?.boards[1]?.hit).toEqual([0, 3, 7]);
  });

  test('線注 10：累計是積分', () => {
    const r = round(
      'K A X S J ／ F K F S I ／ A S A S F',
      [win('ACE', 3, 5, 10)],
      [['X X P S J ／ K K X S I ／ F S F S F', []]],
      10,
    );
    expect(cascadePlan(t, r, f)?.boards.map((b) => b.sum)).toEqual([50, 50]);
  });

  test('掉到上限那一盤有贏分：寫明到上限，不再標消除的格子', () => {
    const cap: Cascade = { kind: 'cascade', ladder: [1, 2], maxDrops: 1 };
    const hitAgain = round(
      'Q X J W K ／ X A P F F ／ K K X I A',
      [win('AXE', 4, 36)],
      [['J F K J K ／ Q A J F F ／ K K P I A', [win('KING', 3, 10)]]],
    );
    const p = cascadePlan(t, hitAgain, cap);
    expect(p?.capped).toBe(true);
    expect(p?.boards[1]?.hit).toEqual([]);
    const quiet = round(
      'Q X J W K ／ X A P F F ／ K K X I A',
      [win('AXE', 4, 36)],
      [['K P I J K ／ J F J F F ／ Q A P I A', []]],
    );
    expect(cascadePlan(t, quiet, cap)?.capped).toBe(false);
  });
});

test('hits：同一格被兩筆中獎標到只算一次，百搭算進每一筆', () => {
  const wild = new Set(['WILD']);
  const w = board('A W A S J ／ K K K S I ／ A S A S F');
  expect(hits(t, wild, w, [win('ACE', 3, 5), win('KING', 3, 5)])).toEqual([0, 1, 2, 3, 4, 6, 7, 8]);
});
