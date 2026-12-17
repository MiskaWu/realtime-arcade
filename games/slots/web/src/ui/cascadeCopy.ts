// 連消播放時贏分面板的文字（game-rules §12.6）。純函式：畫面層只把它放進 DOM。
// 每一次掉落的贏分寫成「贏分 × 倍數 = 積分」，不只靠倍數軌的亮度；大字是整局累計。
import type { Round, TitleView } from '../shared/domain';
import type { CascadeBoard, CascadePlan } from '../shared/cascade';
import { symbolName } from '../shared/title';
import { outcome } from '../shared/tiers';

const fmt = (n: number): string => n.toLocaleString('en-US');

/** 第 k 盤（0 是基本局）的兩行：第幾次掉落與倍數；這一盤中了什麼。 */
export function cascadeStepText(t: TitleView, plan: CascadePlan, k: number): string {
  const b = plan.boards[k];
  if (b === undefined) return '';
  const head =
    k === 0
      ? `基本局 · ×${String(b.multiplier)}`
      : `第 ${String(k)} 次掉落 · ×${String(b.multiplier)}`;
  const capped = plan.capped && k === plan.drops;
  return `${head}\n${detail(t, b, k)}${capped ? '，到上限，不再消除' : ''}`;
}

function detail(t: TitleView, b: CascadeBoard, k: number): string {
  if (b.wins.length === 0) return '沒有再中獎';
  const what =
    b.wins.length === 1 && b.wins[0] !== undefined
      ? `${symbolName(t, b.wins[0].symbol)} ${String(b.wins[0].count)} 連`
      : `${String(b.wins.length)} 組`;
  if (k === 0) return `${what} ${fmt(b.amount)}`;
  return `${what} ${fmt(b.amount / b.multiplier)} × ${String(b.multiplier)} = ${fmt(b.amount)}`;
}

/** 結束的一行：掉了幾次與總贏分，「贏分」或「回收」和標籤同一個規則（§12.6、§12.3）；碰到上限另起一行。 */
export function cascadeEndText(r: Round, plan: CascadePlan): string {
  const line = `掉落 ${String(plan.drops)} 次 · ${cascadeLabel(r, true)} ${fmt(r.totalWin)}`;
  return plan.capped ? `${line}\n到上限，不再消除` : line;
}

/** 贏分面板的標籤：播放中是累計；播完以整局的總贏分和總押注比較，和沒有連消的局同一個規則（§12.3、copy.ts 的 resultShow）。 */
export function cascadeLabel(r: Round, final: boolean): string {
  if (!final) return '累計贏分';
  return outcome(r.totalWin, r.totalBet) === 'return' ? '回收' : '贏分';
}
