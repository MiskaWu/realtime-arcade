// 牌桌的版面怎麼選（art-direction「版面與動效」）：純函式，畫面類別的 fit() 照它縮放與旋轉。

/** 短邊至少這麼寬（px）才用桌機的邏輯尺寸。 */
const DESK_MIN_PX = 560;

/**
 * 用哪一種邏輯尺寸、要不要轉 90 度。
 * 只有觸控為主的裝置直拿時才轉：手機轉過來就是橫拿的雙拇指版面。用滑鼠的視窗比寬還高
 * （桌機半螢幕）轉了也沒辦法把螢幕轉過來看，所以不轉，整塊縮小放進寬度（L-815）。
 */
export function layoutOf(
  w: number,
  h: number,
  touch: boolean,
): { readonly desk: boolean; readonly upright: boolean } {
  return { desk: Math.min(w, h) >= DESK_MIN_PX, upright: touch && h > w };
}
