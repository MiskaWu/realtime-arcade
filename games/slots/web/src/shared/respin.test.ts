import { describe, expect, test } from 'vitest';
import type { Round, SubRound } from './domain';
import { holdOf, holdPlan, isFeatureWin } from './respin';
import { NEON_QUARRY } from './titles/neon-quarry';
import { NEON_GEODE } from './titles/neon-geode';

const f = holdOf(NEON_GEODE) ?? undefined;
if (f === undefined) throw new Error('第三款要有鎖定重轉');

/** 15 格；給定的格子放面額（線注倍數），其他是 0。 */
const board = (cells: Readonly<Record<number, number>>): number[] =>
  Array.from({ length: 15 }, (_, i) => cells[i] ?? 0);

const sub = (index: number, values: number[]): SubRound => ({
  index,
  stops: [],
  window: [],
  wins: [],
  values,
});

const round = (over: Partial<Round>): Round => ({
  roundId: 'r',
  titleId: 'neon-geode',
  versionId: 'rtp96',
  versionHash: '',
  rulesVersion: 1,
  lineBet: 2,
  totalBet: 50,
  commit: '',
  clientSeed: '',
  nonce: 0,
  stops: [0, 0, 0, 0, 0],
  window: Array.from({ length: 15 }, () => 'ACE'),
  wins: [],
  totalWin: 0,
  balanceBefore: 1000,
  balanceAfter: 950,
  timeMs: 0,
  values: [],
  subs: [],
  ...over,
});

describe('鎖定重轉的播放步驟（game-rules §9.2、§12.5）', () => {
  test('沒有觸發的局沒有播放', () => {
    expect(holdPlan(round({}), f)).toBeNull();
  });

  // 6 顆觸發；第 1 轉出 1 顆（補回 3）、第 2 轉沒出（剩 2）、第 3 轉沒出（剩 1）、第 4 轉出 1 顆（補回 3），之後三轉都沒出。
  const cells = { 0: 50, 2: 50, 4: 25, 6: 125, 9: 50, 13: 25 };
  const start = board(cells);
  const one = { ...cells, 7: 75 };
  const two = { ...one, 14: 200 };
  const s1 = board(one);
  const s4 = board(two);
  const r = round({
    values: start,
    subs: [sub(1, s1), sub(2, s1), sub(3, s1), sub(4, s4), sub(5, s4), sub(6, s4), sub(7, s4)],
    // 路數 3 線注 × 2，收集 (325 + 75 + 200) 線注 × 2。路數的贏分線號是 0（伺服器的路數不填線號），和收集一樣。
    wins: [
      { line: 0, symbol: 'JACK', count: 3, multiplier: 3, amount: 6 },
      { line: 0, symbol: 'CLUSTER', count: 8, multiplier: 600, amount: 1200 },
    ],
    totalWin: 1206,
  });
  const p = holdPlan(r, f);

  test('觸發時：每格的積分是面額 × 線注，全部晶簇都算新鎖住，剩 3 次', () => {
    expect(p?.start.credits).toEqual(start.map((v) => v * 2));
    expect(p?.start.fresh).toEqual([0, 2, 4, 6, 9, 13]);
    expect(p?.start).toMatchObject({ left: 3, locked: 6, sum: 650 });
  });

  test('出新的補回 3 次，沒出新的少 1 次；新鎖住的只有這一轉出的格子', () => {
    expect(p?.spins.map((s) => s.left)).toEqual([3, 2, 1, 3, 2, 1, 0]);
    expect(p?.spins.map((s) => s.fresh)).toEqual([[7], [], [], [14], [], [], []]);
    expect(p?.spins.map((s) => s.locked)).toEqual([7, 7, 7, 8, 8, 8, 8]);
    expect(p?.spins.at(-1)?.sum).toBe(1200);
  });

  test('收集、滿盤獎與路數的贏分從贏分明細來：觸發符號的第一筆是收集，第二筆是滿盤獎；線號 0 的路數贏分不算收集', () => {
    expect(p).toMatchObject({ cells: 15, base: 6, collected: 1200, bonus: 0 });
    const full = holdPlan(
      round({
        values: start,
        subs: [sub(1, board(Object.fromEntries(Array.from({ length: 15 }, (_, i) => [i, 25]))))],
        wins: [
          { line: 0, symbol: 'CLUSTER', count: 15, multiplier: 375, amount: 750 },
          { line: 0, symbol: 'CLUSTER', count: 15, multiplier: 3000, amount: 6000 },
        ],
        totalWin: 6750,
      }),
      f,
    );
    expect(full).toMatchObject({ base: 0, collected: 750, bonus: 6000 });
    expect(full?.spins[0]).toMatchObject({ locked: 15, left: 3 });
  });
});

describe('鎖定重轉自己付的贏分照符號分，不照線號分（engine.md §5.6 第 4 步）', () => {
  const w = (line: number, symbol: string) => ({
    line,
    symbol,
    count: 3,
    multiplier: 1,
    amount: 1,
  });
  test('第三款：觸發符號的是收集或滿盤獎；路數的贏分線號也是 0，不算', () => {
    expect(isFeatureWin(NEON_GEODE, w(0, 'CLUSTER'))).toBe(true);
    expect(isFeatureWin(NEON_GEODE, w(0, 'JACK'))).toBe(false);
    expect(isFeatureWin(NEON_GEODE, w(0, 'WILD'))).toBe(false);
  });
  test('沒有鎖定重轉的款式一筆都不算', () => {
    for (const s of NEON_QUARRY.symbols) expect(isFeatureWin(NEON_QUARRY, w(0, s.id))).toBe(false);
  });
});
