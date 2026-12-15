// 跨局收集條的純函式（engine.md §5.8）：數字全部來自數學規格的測試向量（neon-hive §10、§10.1）。
import { describe, expect, it } from 'vitest';
import { NEON_GEODE } from './titles/neon-geode';
import { NEON_HIVE } from './titles/neon-hive';
import { NEON_ORCHARD } from './titles/neon-orchard';
import { meterDrops, meterNext, meterOf } from './meter';
import type { TitleView } from './domain';

const P = { kind: 'meter', symbol: 'NECTAR', cells: 19, value: 8 } as const;

/** 規格的盤面寫成上／中／下三列；局紀錄的盤面是第 1 輪由上到下、再第 2 輪。 */
function window(t: TitleView, rows: readonly string[]): string[] {
  const code = new Map(t.symbols.map((s) => [s.code, s.id]));
  const grid = rows.map((r) => r.split(' '));
  const out: string[] = [];
  for (let reel = 0; reel < t.reels; reel++)
    for (const row of grid) out.push(code.get(row[reel] ?? '') ?? '?');
  return out;
}

describe('哪一款有收集條', () => {
  it('第五款的參數來自款式資料的 feature', () => {
    expect(meterOf(NEON_HIVE)).toEqual(P);
    expect(NEON_HIVE.feature).toEqual(P);
  });

  it('沒有收集條的款式（含鎖定重轉）是 null', () => {
    expect(meterOf(NEON_ORCHARD)).toBeNull();
    expect(meterOf(NEON_GEODE)).toBeNull();
  });
});

describe('盤面上收集符號的格數（§10）', () => {
  it.each([
    [2, ['O N O A B', 'D W A Q F', 'D B K K O'], 1],
    [13, ['K F N K O', 'Q O W B A', 'N A B F B'], 2],
    [37, ['J K A W Q', 'K Q K J F', 'Q N B B J'], 1],
  ])('nonce %i', (_n, rows, d) => {
    expect(meterDrops(P, window(NEON_HIVE, rows))).toBe(d);
  });
});

describe('一局之內的轉移（§10.1 跨過一次滿格的連續局）', () => {
  // nonce、線注、局前 m、V、d、局後 m、V、付出
  const rows = [
    [2, 1, 0, 0, 1, 1, 8, 0],
    [4, 1, 1, 8, 1, 2, 16, 0],
    [8, 1, 2, 16, 1, 3, 24, 0],
    [12, 1, 3, 24, 1, 4, 32, 0],
    [13, 1, 4, 32, 2, 6, 48, 0],
    [15, 1, 6, 48, 1, 7, 56, 0],
    [20, 5, 7, 56, 1, 8, 96, 0],
    [21, 5, 8, 96, 2, 10, 176, 0],
    [24, 5, 10, 176, 1, 11, 216, 0],
    [27, 5, 11, 216, 1, 12, 256, 0],
    [29, 5, 12, 256, 2, 14, 336, 0],
    [30, 5, 14, 336, 3, 17, 456, 0],
    [31, 5, 17, 456, 1, 18, 496, 0],
    [37, 5, 18, 496, 1, 0, 0, 536],
    [39, 5, 0, 0, 2, 2, 80, 0],
  ] as const;

  it.each(rows)('nonce %i', (_n, lineBet, m, v, d, m2, v2, paid) => {
    expect(meterNext(P, { cells: m, banked: v }, d, lineBet)).toEqual({
      cells: m2,
      banked: v2,
      paid,
    });
  });

  it('沒有花蜜的局不動', () => {
    expect(meterNext(P, { cells: 7, banked: 56 }, 0, 5)).toEqual({ cells: 7, banked: 56, paid: 0 });
  });

  it('溢出的格數不留，它們的值一起付出', () => {
    // 18 格時落 3 顆：21 ≥ 19，付出含這 3 顆的值
    expect(meterNext(P, { cells: 18, banked: 144 }, 3, 2)).toEqual({
      cells: 0,
      banked: 0,
      paid: 192,
    });
  });
});
