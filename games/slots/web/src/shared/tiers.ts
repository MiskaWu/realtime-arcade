// 一局對玩家是什麼、慶祝演到哪一級（game-rules §12.3）。「中獎」和「回收」的分界只寫在這裡：
// 結果文案、補看的局、連消的標籤與慶祝都從這裡判斷，不各自比一次總押注。
import type { FxTiers } from './domain';

/** 沒有贏分、回收（0 < 贏分 ≤ 總押注，打平也是）、中獎（贏分 > 總押注）。 */
export type Outcome = 'none' | 'return' | 'win';

export function outcome(totalWin: number, totalBet: number): Outcome {
  if (totalWin <= 0) return 'none';
  return totalWin > totalBet ? 'win' : 'return';
}

/** 中獎的四級：未到大獎、大獎、巨獎、頂級。 */
export type Tier = 'win' | 'big' | 'mega' | 'top';

const ORDER: readonly Tier[] = ['win', 'big', 'mega', 'top'];

/** a 是不是 b 或更高的一級。 */
export function atLeast(a: Tier, b: Tier): boolean {
  return ORDER.indexOf(a) >= ORDER.indexOf(b);
}

/** 這個贏分演到哪一級；不是中獎（0、回收、打平）是 null。 */
export function tierOf(fx: FxTiers, totalWin: number, totalBet: number): Tier | null {
  if (outcome(totalWin, totalBet) !== 'win') return null;
  if (totalWin >= fx.top * totalBet) return 'top';
  if (totalWin >= fx.mega * totalBet) return 'mega';
  if (totalWin >= fx.big * totalBet) return 'big';
  return 'win';
}
