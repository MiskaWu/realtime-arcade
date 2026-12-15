// 跨局收集條的純函式（engine.md §5.8、game-rules §9.4）：哪一款有收集條、盤面上的收集符號數、一局之內的轉移。
// 用戶端的當場核對（state/game.ts）、驗算面板（state/verify.ts）與播放（ui/hive.ts）都用這一份，和伺服器的
// internal/mech/meter 是同一條公式。
import type { MeterParams, TitleView } from './domain';

/** 這一款的收集條參數（款式資料的 feature）；沒有收集條是 null。 */
export function meterOf(t: Pick<TitleView, 'feature'>): MeterParams | null {
  const f = t.feature;
  return f?.kind === 'meter' ? f : null;
}

/** 盤面上收集符號的格數 d。 */
export function meterDrops(p: MeterParams, window: readonly string[]): number {
  return window.filter((s) => s === p.symbol).length;
}

/** 一局的局前或局後：格數與存量（積分）。 */
export interface MeterFill {
  readonly cells: number;
  readonly banked: number;
}

/**
 * Next(局前 (m, V), d, 線注) → 局後 (m', V') 與付出 P：每顆存 value × 線注；格數到門檻就付出全部存量、歸零，
 * 溢出的格數不留（它們的值已經在付出裡）。
 */
export function meterNext(
  p: MeterParams,
  before: MeterFill,
  drops: number,
  lineBet: number,
): MeterFill & { readonly paid: number } {
  const cells = before.cells + drops;
  const banked = before.banked + drops * p.value * lineBet;
  if (cells >= p.cells) return { cells: 0, banked: 0, paid: banked };
  return { cells, banked, paid: 0 };
}
