// 每一款的呈現資料：符號名、賠付表、判獎方式與輪帶。結果一律以伺服器送來的盤面為準，這裡只用來畫轉動中的輪帶與說明頁。
// 一款一個檔（titles/<id>.ts），內容要和 games/slots/titles/<id> 相同，title.test.ts 會比對。新增一款是加一個檔、在 TITLES 加一列。
import type { TitleView } from './domain';
import { NEON_GEODE } from './titles/neon-geode';
import { NEON_GLACIER } from './titles/neon-glacier';
import { NEON_HIVE } from './titles/neon-hive';
import { NEON_ORCHARD } from './titles/neon-orchard';
import { NEON_QUARRY } from './titles/neon-quarry';

export const TITLES: readonly TitleView[] = [
  NEON_ORCHARD,
  NEON_QUARRY,
  NEON_GEODE,
  NEON_GLACIER,
  NEON_HIVE,
];

/** 網址的 ?title=<id> 選款；沒有或不認得就是第一款。 */
export function pickTitle(search: string): TitleView {
  const id = new URLSearchParams(search).get('title');
  return TITLES.find((t) => t.id === id) ?? NEON_ORCHARD;
}

/** 每輪的符號 id。 */
export function stripIds(t: TitleView): string[][] {
  const byCode = new Map(t.symbols.map((s) => [s.code, s.id]));
  return t.strips.map((s) => s.split(' ').map((c) => byCode.get(c) ?? ''));
}

export function symbolName(t: TitleView, id: string): string {
  return t.symbols.find((s) => s.id === id)?.name ?? id;
}
