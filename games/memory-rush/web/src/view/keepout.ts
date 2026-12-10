// 畫布上的字讓開疊在畫面上的 DOM 元件（左上角的回大廳膠囊）。單位一律是螢幕 CSS px。

export interface ScreenRect {
  readonly x: number;
  readonly y: number;
  readonly w: number;
  readonly h: number;
}

/** 讓開之後和保留區至少隔這麼遠（平台符記 space.2）。 */
export const KEEPOUT_GAP_PX = 8;

/**
 * 把 r 往右推到不碰保留區（含間距）所需的位移，≥ 0。
 * 只往右推：保留區在左上角，往右就是往場內，不會推出畫面。
 */
export function shiftRightToClear(
  r: ScreenRect,
  reserve: ScreenRect | null,
  gap = KEEPOUT_GAP_PX,
): number {
  if (reserve === null) return 0;
  const vertical = r.y < reserve.y + reserve.h + gap && r.y + r.h > reserve.y - gap;
  const minX = reserve.x + reserve.w + gap;
  const horizontal = r.x < minX && r.x + r.w > reserve.x - gap;
  return vertical && horizontal ? minX - r.x : 0;
}
