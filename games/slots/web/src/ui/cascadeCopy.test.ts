// 連消播放時贏分面板的文字（game-rules §12.6）：數字取自 neon-glacier 規格 §10 的 nonce 17（掉 2 次）。
import { describe, expect, test } from 'vitest';
import { cascadeOf, cascadePlan } from '../shared/cascade';
import type { Cascade, Round, Win } from '../shared/domain';
import { NEON_GLACIER } from '../shared/titles/neon-glacier';
import { cascadeEndText, cascadeLabel, cascadeStepText } from './cascadeCopy';

const t = NEON_GLACIER;
const f = cascadeOf(t);
if (f === null) throw new Error('第四款要有連消');

/** 規格的寫法：上／中／下三列，每列第 1 到第 5 輪。 */
function board(s: string): string[] {
  const rows = s.split('／').map((r) => r.trim().split(' '));
  const id = (c: string) => t.symbols.find((x) => x.code === c)?.id ?? c;
  return Array.from({ length: 15 }, (_, i) => id(rows[i % 3]?.[Math.floor(i / 3)] ?? ''));
}

const win = (symbol: string, count: number, multiplier: number): Win => ({
  line: 0,
  symbol,
  count,
  multiplier,
  amount: multiplier,
});

const sub = (index: number, b: string, wins: Win[]) => ({
  index,
  stops: [0, 0, 0, 0, 0],
  window: board(b),
  wins,
  values: [],
});

const round = (over: Partial<Round> = {}): Round => ({
  roundId: 'r',
  titleId: t.id,
  versionId: 'rtp96',
  versionHash: '',
  rulesVersion: 1,
  lineBet: 1,
  totalBet: 25,
  commit: '',
  clientSeed: '',
  nonce: 17,
  stops: [22, 3, 22, 10, 17],
  window: board('Q X J W K ／ X A P F F ／ K K X I A'),
  wins: [win('AXE', 4, 36)],
  totalWin: 46,
  balanceBefore: 1000,
  balanceAfter: 1021,
  timeMs: 0,
  values: [],
  subs: [
    sub(1, 'J F K J K ／ Q A J F F ／ K K P I A', [win('KING', 3, 10)]),
    sub(2, 'K P I J K ／ J F J F F ／ Q A P I A', []),
  ],
  ...over,
});

const plan = (r: Round, c: Cascade = f) => {
  const p = cascadePlan(t, r, c);
  if (p === null) throw new Error('沒有連消');
  return p;
};

describe('連消的文字', () => {
  test('每一盤兩行：第幾次掉落與倍數；中了什麼，掉落後寫成贏分 × 倍數 = 積分', () => {
    const p = plan(round());
    expect([0, 1, 2].map((k) => cascadeStepText(t, p, k))).toEqual([
      '基本局 · ×1\n冰斧 4 連 36',
      '第 1 次掉落 · ×2\nK 3 連 5 × 2 = 10',
      '第 2 次掉落 · ×3\n沒有再中獎',
    ]);
  });

  test('結束的一行：掉了幾次與總贏分', () => {
    const r = round();
    expect(cascadeEndText(r, plan(r))).toBe('掉落 2 次 · 贏分 46');
  });

  test('整局贏得比總押注少：結束那行寫「回收」，和標籤一致（§12.3：不把淨輸講成贏）', () => {
    const r = round({ lineBet: 2, totalBet: 50 });
    expect(cascadeLabel(r, true)).toBe('回收');
    expect(cascadeEndText(r, plan(r))).toBe('掉落 2 次 · 回收 46');
  });

  test('掉到上限那一盤還有贏分：寫明不再消除', () => {
    const cap: Cascade = { kind: 'cascade', ladder: [1, 2], maxDrops: 1 };
    const r = round({ subs: round().subs.slice(0, 1), totalWin: 46 });
    const p = plan(r, cap);
    expect(cascadeStepText(t, p, 1)).toBe('第 1 次掉落 · ×2\nK 3 連 5 × 2 = 10，到上限，不再消除');
    expect(cascadeEndText(r, p)).toBe('掉落 1 次 · 贏分 46\n到上限，不再消除');
  });

  test('面板標籤：播放中是累計；播完和總押注比較（§12.3，和沒有連消的局同一個規則）', () => {
    expect(cascadeLabel(round(), false)).toBe('累計贏分');
    expect(cascadeLabel(round(), true)).toBe('贏分');
    expect(cascadeLabel(round({ totalBet: 50 }), true)).toBe('回收');
    // 打平也是回收（§12.3；驗收 c-slots-fx F1）
    expect(cascadeLabel(round({ totalBet: 46 }), true)).toBe('回收');
    expect(cascadeLabel(round({ totalBet: 45 }), true)).toBe('贏分');
  });
});
