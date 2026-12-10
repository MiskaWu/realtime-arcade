import { describe, expect, test } from 'vitest';
import type { TitleView, Win } from '../shared/domain';
import { NEON_ORCHARD } from '../shared/titles/neon-orchard';
import { NEON_QUARRY } from '../shared/titles/neon-quarry';
import { lit } from './lit';

/** 盤面寫成上／中／下三列（代碼），轉成第 1 輪由上到下、再第 2 輪…的符號 id。 */
function board(t: TitleView, rows: string): string[] {
  const byCode = new Map(t.symbols.map((s) => [s.code, s.id]));
  const grid = rows.split('/').map((r) => r.trim().split(' '));
  const out: string[] = [];
  for (let reel = 0; reel < t.reels; reel++) {
    for (const row of grid) out.push(byCode.get(row[reel] ?? '') ?? '');
  }
  return out;
}

const win = (symbol: string, count: number, line = 0): Win => ({
  line,
  symbol,
  count,
  multiplier: 1,
  amount: 1,
});

describe('路數', () => {
  test('neon-quarry §10 nonce 62：一排 WILD 同時替三種符號成立，各自標前 count 輪', () => {
    const w = board(NEON_QUARRY, 'Q J J A A / K W W Q D / E Q R K D');
    expect(lit(NEON_QUARRY, [win('EMERALD', 3)], w).cells).toEqual([
      [0, 2],
      [1, 1],
      [2, 1],
    ]);
    expect(lit(NEON_QUARRY, [win('EMERALD', 3), win('KING', 4), win('QUEEN', 4)], w)).toEqual({
      cells: [
        [0, 0],
        [0, 1],
        [0, 2],
        [1, 1],
        [1, 2],
        [2, 1],
        [3, 1],
        [3, 2],
      ],
      lines: [],
    });
  });

  test('neon-quarry §10 nonce 927：鑽石 5 連 16 路，每一輪的鑽石都標出', () => {
    const w = board(NEON_QUARRY, 'D K K D D / D D D J Q / A D D W J');
    expect(lit(NEON_QUARRY, [win('DIAMOND', 5)], w).cells).toEqual([
      [0, 0],
      [0, 1],
      [1, 1],
      [1, 2],
      [2, 1],
      [2, 2],
      [3, 0],
      [3, 2],
      [4, 0],
    ]);
  });

  test('count 之後的輪即使有同一個符號也不標', () => {
    const w = board(NEON_QUARRY, 'K J K A K / Q W J Q K / E Q R B K');
    expect(lit(NEON_QUARRY, [win('KING', 3)], w).cells).toEqual([
      [0, 0],
      [1, 1],
      [2, 0],
    ]);
  });
});

describe('scatter（合成的款式：第二款加一個 scatter）', () => {
  const t: TitleView = {
    ...NEON_QUARRY,
    symbols: [
      ...NEON_QUARRY.symbols,
      { id: 'CART', code: 'S', name: '礦車', kind: 'scatter', pays: [125, 500, 2500] },
    ],
  };

  test('標出每一輪的 scatter，不看 count，也不標百搭', () => {
    const w = board(t, 'S W A K S / A K S W Q / J Q W A J');
    expect(lit(t, [win('CART', 3)], w).cells).toEqual([
      [0, 0],
      [2, 1],
      [4, 0],
    ]);
  });

  test('同一局的路數與 scatter 各自標', () => {
    const w = board(t, 'S W A K S / A K S W Q / J Q W A J');
    expect(lit(t, [win('ACE', 4), win('CART', 3)], w).cells).toEqual([
      [0, 0],
      [0, 1],
      [1, 0],
      [2, 0],
      [2, 1],
      [2, 2],
      [3, 1],
      [3, 2],
      [4, 0],
    ]);
  });
});

describe('固定線', () => {
  test('線上的前 count 格，另外畫線', () => {
    const w = board(NEON_ORCHARD, 'C M M M G / G C C C C / P P G L P');
    // 第 4 條線是 V 字：0 1 2 1 0
    expect(lit(NEON_ORCHARD, [win('CHERRY', 3, 4)], w)).toEqual({
      cells: [
        [0, 0],
        [1, 1],
        [2, 2],
      ],
      lines: [[0, 1, 2]],
    });
  });

  test('沒有中獎就沒有格子', () => {
    expect(lit(NEON_ORCHARD, [], [])).toEqual({ cells: [], lines: [] });
  });
});
