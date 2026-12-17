// 醞釀（game-rules §12.2，驗收 c-slots-fx F5）：只看第 1 到第 4 輪的盤面與公開的輪帶，不看第 5 輪停在哪裡；
// 不是抽完結果再挑一種輸法給玩家看（GLI-11 v2.0 §4.3.1(b)）。性質測試用固定種子加一個隨機種子，失敗時印出種子。
import { describe, expect, test } from 'vitest';
import type { TitleView } from '../shared/domain';
import { NEON_GEODE } from '../shared/titles/neon-geode';
import { NEON_GLACIER } from '../shared/titles/neon-glacier';
import { NEON_HIVE } from '../shared/titles/neon-hive';
import { NEON_ORCHARD } from '../shared/titles/neon-orchard';
import { NEON_QUARRY } from '../shared/titles/neon-quarry';
import { teaseLast } from './tease';

const ROWS = 3;

/** 第 1 到第 4 輪放 c 顆晶簇（由左到右、由上到下填），其餘是 J；第 5 輪另給。 */
function geode(c: number, last: readonly string[]): string[] {
  const head = Array.from({ length: 4 * ROWS }, (_, i) => (i < c ? 'CLUSTER' : 'JACK'));
  return [...head, ...last];
}

const NONE = ['JACK', 'QUEEN', 'KING'];
const TWO = ['CLUSTER', 'KING', 'CLUSTER'];

describe('第三款：觸發 6 顆，第 5 輪的輪帶上一個窗口最多看得到 2 顆', () => {
  test.each([
    [0, false],
    [3, false],
    [4, true],
    [5, true],
    [6, false],
    [7, false],
  ])('前 4 輪有 %i 顆：醞釀 %s', (c, want) => {
    expect(teaseLast(NEON_GEODE, 'rtp96', geode(c, NONE))).toBe(want);
    expect(teaseLast(NEON_GEODE, 'rtp96', geode(c, TWO))).toBe(want);
  });

  test('認不得的版本照預設版本的輪帶判斷', () => {
    for (const c of [3, 4, 5]) {
      expect(teaseLast(NEON_GEODE, 'nope', geode(c, NONE))).toBe(
        teaseLast(NEON_GEODE, 'rtp96', geode(c, NONE)),
      );
    }
  });
});

/** 確定性的亂數（mulberry32），種子一樣盤面就一樣。 */
function rng(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let x = a;
    x = Math.imul(x ^ (x >>> 15), x | 1);
    x ^= x + Math.imul(x ^ (x >>> 7), x | 61);
    return ((x ^ (x >>> 14)) >>> 0) / 4294967296;
  };
}

function randomWindow(t: TitleView, next: () => number, bias: string | null): string[] {
  const ids = t.symbols.map((s) => s.id);
  return Array.from({ length: t.reels * t.rows }, () =>
    bias !== null && next() < 0.35 ? bias : (ids[Math.floor(next() * ids.length)] ?? ''),
  );
}

const SEEDS = [1, 2, 3, 0x5e5e, 20261217, Math.floor(Math.random() * 2 ** 31)];

describe('只看前 4 輪：第 5 輪換成什麼，判斷都一樣', () => {
  test.each(
    [NEON_ORCHARD, NEON_QUARRY, NEON_GEODE, NEON_GLACIER, NEON_HIVE].map(
      (t) => [t.name, t] as const,
    ),
  )('%s', (_, t) => {
    const scatter = t.symbols.find((s) => s.kind === 'scatter')?.id ?? null;
    for (const seed of SEEDS) {
      const next = rng(seed);
      for (let i = 0; i < 400; i++) {
        const w = randomWindow(t, next, scatter);
        const want = teaseLast(t, 'rtp96', w);
        for (let k = 0; k < 4; k++) {
          const other = [
            ...w.slice(0, (t.reels - 1) * t.rows),
            ...randomWindow(t, next, scatter).slice(0, t.rows),
          ];
          expect(teaseLast(t, 'rtp96', other), `種子 ${String(seed)} 第 ${String(i)} 盤`).toBe(
            want,
          );
        }
      }
    }
  });
});

describe('沒有「盤面上幾顆就觸發」的款式不醞釀', () => {
  test.each([NEON_ORCHARD, NEON_QUARRY, NEON_GLACIER, NEON_HIVE].map((t) => [t.name, t] as const))(
    '%s',
    (_, t) => {
      const scatter = t.symbols.find((s) => s.kind === 'scatter')?.id ?? null;
      for (const seed of SEEDS) {
        const next = rng(seed);
        for (let i = 0; i < 400; i++) {
          expect(
            teaseLast(t, 'rtp96', randomWindow(t, next, scatter)),
            `種子 ${String(seed)}`,
          ).toBe(false);
        }
      }
    },
  );
});
