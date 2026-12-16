// 鎖定重轉播放時贏分面板的文字（game-rules §12.5）。純函式：畫面層只把它放進 DOM。
// 大字是整局累計：基本局的路數贏分加上格子上的面額。路數贏分不畫在格子上，所以有路數贏分時標籤與結束的那一行把它分開寫，
// 玩家才對得起來（介面審查：贏分 605、格子加總 575，差的 30 沒有任何一行寫）。
import type { TitleView } from '../shared/domain';
import { holdOf } from '../shared/respin';
import type { HoldPlan, HoldStep } from '../shared/respin';
import { symbolName } from '../shared/title';

const fmt = (n: number): string => n.toLocaleString('en-US');

/** 觸發那一刻的一行。 */
export function holdTriggerText(t: TitleView, s: HoldStep): string {
  const f = holdOf(t);
  if (f === null) return '';
  return `${String(s.locked)} 顆${symbolName(t, f.symbol)}，鎖定重轉 ${String(f.respins)} 次`;
}

/** 贏分面板的標籤：基本局有路數贏分時寫出那一筆，大字減掉它就是格子的加總。 */
export function holdLabel(plan: HoldPlan): string {
  return plan.base > 0 ? `贏分（含路數 ${fmt(plan.base)}）` : '贏分';
}

/** 每一轉之後的兩行：剩幾次與鎖住幾格；這一轉的結果（新鎖幾格、次數補回），留到下一轉。 */
export function holdCounterText(t: TitleView, s: HoldStep, plan: HoldPlan): string {
  const all = holdOf(t)?.respins ?? 0;
  const pips = '●'.repeat(s.left) + '○'.repeat(Math.max(0, all - s.left));
  const turn =
    s.fresh.length > 0
      ? `這一轉新鎖 ${String(s.fresh.length)} 格，次數補回 ${String(all)}`
      : '這一轉沒有新的';
  return `${pips} 剩 ${String(s.left)} 次 · 鎖住 ${String(s.locked)}／${String(plan.cells)}\n${turn}`;
}

/** 結束時的一行（全滿時滿盤獎另起一行）。有路數贏分時兩筆分開寫，相加等於贏分。 */
export function holdEndText(plan: HoldPlan): string {
  const last = plan.spins.at(-1) ?? plan.start;
  const got =
    plan.base > 0
      ? `路數 ${fmt(plan.base)}＋收下 ${String(last.locked)} 顆 ${fmt(plan.collected)}`
      : `收下 ${String(last.locked)} 顆 · ${fmt(plan.collected)}`;
  return plan.bonus > 0 ? `${got}\n滿盤獎 ${fmt(plan.bonus)}` : got;
}
