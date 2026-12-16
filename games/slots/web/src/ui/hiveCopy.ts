// 收集條的文字（game-rules §12.7）：付出照常進標準的贏分欄，不另開欄位；這一局也有判獎贏分時標籤寫出付出那一筆，
// 大字減掉它就是判獎贏分（和第三款「贏分（含路數 n）」同一條對帳規則，§12.5）。
import type { Round, TitleView } from '../shared/domain';
import { meterOf } from '../shared/meter';

const fmt = (n: number): string => n.toLocaleString('en-US');

/** 贏分面板的標籤；沒滿格是 null（用一般的局的標籤）。 */
export function hiveLabel(r: Round): string | null {
  const paid = r.meter?.paid ?? 0;
  if (paid === 0) return null;
  return r.totalWin > paid ? `贏分（含蜂巢 ${fmt(paid)}）` : `蜂巢 ${fmt(paid)}`;
}

/** 接在一般的局的提示後面的一行；沒滿格是空字串。 */
export function hiveEndText(r: Round): string {
  const paid = r.meter?.paid ?? 0;
  return paid === 0 ? '' : `蜂巢滿 · 付出 ${fmt(paid)}`;
}

/**
 * 紀錄頁展開一局時，判獎贏分之後的收集條（§9.4、驗收 H10）：花蜜與存入的值、滿格時的付出、局前與局後。
 * 存入的值照這一局的線注算（engine.md §5.8）；沒有收集條的款式或局是空的。
 */
export function hiveFacts(
  t: Pick<TitleView, 'feature'>,
  r: Round,
): readonly (readonly [label: string, text: string])[] {
  const p = meterOf(t);
  const m = r.meter;
  if (p === null || m === undefined) return [];
  const state = (cells: number, banked: number): string => `${fmt(cells)} 格・存了 ${fmt(banked)}`;
  return [
    ['花蜜', `花蜜 ${fmt(m.drops)} 顆，存入 ${fmt(m.drops * p.value * r.lineBet)}`],
    ...(m.paid > 0 ? [['蜂巢滿', hiveEndText(r)] as const] : []),
    [
      '蜂巢',
      `局前 ${state(m.before.cells, m.before.banked)}，局後 ${state(m.after.cells, m.after.banked)}`,
    ],
  ];
}
