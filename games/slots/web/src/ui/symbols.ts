// 符號的占位圖：每款一個檔（art/<id>.ts）。頁面只放這一頁那一款的符號定義，所以不同款式可以用同一個符號 id。
import { NEON_ORCHARD_ART } from './art/neon-orchard';

const ART: Readonly<Record<string, Readonly<Record<string, string>>>> = {
  'neon-orchard': NEON_ORCHARD_ART,
};

const art = (titleId: string): Readonly<Record<string, string>> => ART[titleId] ?? {};

/** 放進頁面一次的符號定義。 */
export function symbolDefs(titleId: string): string {
  return `<svg width="0" height="0" style="position:absolute" aria-hidden="true"><defs>${Object.entries(
    art(titleId),
  )
    .map(
      ([id, a]) =>
        `<symbol id="s-${id}" viewBox="0 0 100 100" overflow="visible"><g style="--a:var(--${id}1);--b:var(--${id}2);--l:var(--${id}l)">${a}</g></symbol>`,
    )
    .join('')}</defs></svg>`;
}

/** 一個符號。id 只來自款式資料或 hasSymbol 檢查過的伺服器訊息。 */
export function symbolSvg(id: string): string {
  return `<svg viewBox="0 0 100 100" aria-hidden="true"><use href="#s-${id}"/></svg>`;
}

export function hasSymbol(titleId: string, id: string): boolean {
  return Object.hasOwn(art(titleId), id);
}
