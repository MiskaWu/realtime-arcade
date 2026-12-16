// 連消的播放步驟（game-rules §9.3、§12.6）：從一局的盤面、贏分與子局，算出每一盤哪些格子中獎、掉落後每一格掉了幾列、
// 這一盤的倍數與到這一盤的累計。只做算術，不碰畫面；盤面一律用紀錄上的，不從輪帶重算（重算是驗算的事，state/verify.ts）。
import type { Cascade, Round, TitleView, Win } from './domain';

/** 一盤：基本局，或第 k 次掉落之後。 */
export interface CascadeBoard {
  readonly window: readonly string[];
  readonly wins: readonly Win[];
  /** 這一盤中獎、下一次掉落會消除的格子（盤面索引，由小到大）；沒有中獎或碰到上限是空的。 */
  readonly hit: readonly number[];
  /** 這一盤掉進來時每一格往下掉了幾列：留下的格子是它下面被消除的格數，新補入的是那一輪消除的格數；基本局全是 0。 */
  readonly fall: readonly number[];
  /** 新補入的格子（盤面索引）。 */
  readonly fresh: readonly number[];
  /** 倍數軌的第幾格（0 起）：基本局 0，第 k 次掉落 min(k, 長度 − 1)。 */
  readonly step: number;
  readonly multiplier: number;
  /** 這一盤的贏分（積分，已乘倍數）。 */
  readonly amount: number;
  /** 到這一盤為止的累計（積分）。 */
  readonly sum: number;
}

export interface CascadePlan {
  /** boards[0] 是基本局，boards[k] 是第 k 次掉落之後。 */
  readonly boards: readonly CascadeBoard[];
  /** 掉了幾次（子局數）。 */
  readonly drops: number;
  /** 掉到上限那一盤還有贏分：照樣付錢、不再消除（engine.md §5.7）。 */
  readonly capped: boolean;
}

/** 這一款的連消參數；不是連消的款式是 null（和 holdOf、meterOf 同一種寫法）。 */
export function cascadeOf(t: Pick<TitleView, 'feature'>): Cascade | null {
  const f = t.feature;
  return f?.kind === 'cascade' ? f : null;
}

/** 基本局沒有中獎的局沒有子局，是 null。 */
export function cascadePlan(t: TitleView, r: Round, f: Cascade): CascadePlan | null {
  if (r.subs.length === 0) return null;
  const wild = new Set(t.symbols.filter((s) => s.kind === 'wild').map((s) => s.id));
  const zeros = r.window.map(() => 0);
  const base = board(t, wild, r.window, r.wins, zeros, [], f, 0, 0);
  const boards = [base];
  let prev = base;
  for (const [i, s] of r.subs.entries()) {
    const k = i + 1;
    const [fall, fresh] = falls(t, prev.hit);
    const last = k === f.maxDrops;
    prev = board(t, wild, s.window, s.wins, fall, fresh, f, k, prev.sum, last);
    boards.push(prev);
  }
  const end = boards.at(-1);
  return {
    boards,
    drops: r.subs.length,
    capped: r.subs.length === f.maxDrops && end !== undefined && end.wins.length > 0,
  };
}

function board(
  t: TitleView,
  wild: ReadonlySet<string>,
  window: readonly string[],
  wins: readonly Win[],
  fall: readonly number[],
  fresh: readonly number[],
  f: Cascade,
  k: number,
  before: number,
  capped = false,
): CascadeBoard {
  const step = Math.min(k, f.ladder.length - 1);
  const amount = wins.reduce((a, w) => a + w.amount, 0);
  return {
    window,
    wins,
    hit: capped ? [] : hits(t, wild, window, wins),
    fall,
    fresh,
    step,
    multiplier: f.ladder[step] ?? 1,
    amount,
    sum: before + amount,
  };
}

/**
 * 中獎的格子（engine.md §5.4、§5.7）：每一筆路數贏分，n 連中獎的那 n 輪裡，是這個符號或百搭的格子。
 * 連消只接路數判獎（引擎的判獎機制只有路數標出中獎格子）。
 */
export function hits(
  t: Pick<TitleView, 'rows'>,
  wild: ReadonlySet<string>,
  window: readonly string[],
  wins: readonly Win[],
): number[] {
  const out = new Set<number>();
  for (const w of wins) {
    for (let i = 0; i < w.count * t.rows; i++) {
      const id = window[i];
      if (id === w.symbol || (id !== undefined && wild.has(id))) out.add(i);
    }
  }
  return [...out].sort((a, b) => a - b);
}

/** 上一盤消除 hit 之後，新盤面每一格掉了幾列、哪些是新補入的。 */
function falls(t: Pick<TitleView, 'reels' | 'rows'>, hit: readonly number[]): [number[], number[]] {
  const gone = new Set(hit);
  const fall: number[] = [];
  const fresh: number[] = [];
  for (let reel = 0; reel < t.reels; reel++) {
    const col = Array.from({ length: t.rows }, (_, row) => reel * t.rows + row);
    const g = col.filter((i) => gone.has(i)).length;
    // 新盤面的第 row 列：前 g 列是新補入的，都從上方掉 g 列；其餘依序是留下的格子，掉的列數是它原本下面被消除的格數。
    const kept = col.filter((i) => !gone.has(i));
    for (let row = 0; row < t.rows; row++) {
      if (row < g) {
        fall.push(g);
        fresh.push(reel * t.rows + row);
        continue;
      }
      const from = kept[row - g] ?? 0;
      fall.push(row - (from - reel * t.rows));
    }
  }
  return [fall, fresh];
}
