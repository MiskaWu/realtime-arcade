// 中獎要標出哪些格子：純函式，不碰 DOM，轉輪（reels.ts）照結果畫。
import type { TitleView, Win } from '../shared/domain';

/** 一格的位置：第幾輪、第幾列，都從 0 起。 */
export type Cell = readonly [reel: number, row: number];

export interface Lit {
  /** 要標出的格子，照輪再照列排序，不重複。 */
  readonly cells: readonly Cell[];
  /** 固定線要畫的線：每條線在前 count 輪各取哪一列。路數沒有線。 */
  readonly lines: readonly (readonly number[])[];
}

/**
 * 固定線：線上的前 count 格。路數：前 count 輪裡是該符號或百搭的格子（engine.md §5.4）；
 * 其中 scatter 的贏分標出盤面上每一輪的該符號，百搭不算（scatter 不靠百搭）。window 是盤面，第 1 輪由上到下，再第 2 輪…
 */
export function lit(t: TitleView, wins: readonly Win[], window: readonly string[]): Lit {
  const on = new Set<number>();
  const lines: number[][] = [];
  const ev = t.evaluation;
  const kind = new Map(t.symbols.map((s) => [s.id, s.kind]));
  for (const w of wins) {
    if (ev.kind === 'lines') {
      const rows = (ev.lines[w.line - 1] ?? []).slice(0, w.count);
      rows.forEach((row, reel) => on.add(reel * t.rows + row));
      lines.push(rows);
      continue;
    }
    const scatter = kind.get(w.symbol) === 'scatter';
    for (let reel = 0; reel < (scatter ? t.reels : w.count); reel++) {
      for (let row = 0; row < t.rows; row++) {
        const id = window[reel * t.rows + row] ?? '';
        if (id === w.symbol || (!scatter && kind.get(id) === 'wild')) on.add(reel * t.rows + row);
      }
    }
  }
  const cells = [...on]
    .sort((a, b) => a - b)
    .map((i): Cell => [Math.floor(i / t.rows), i % t.rows]);
  return { cells, lines };
}
