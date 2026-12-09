// UI 檢查的門檻與視窗尺寸（docs/handoff/09 §5 的 U1–U4、U15；數值同 platform/web/ui-kit/design/tokens-proposal.md）。
// 符記寫回 art/styles/platform/tokens.json 之後，改讀那份資料檔，這裡只留引用。

export interface Limits {
  /** U3：觸控目標不小於 44×44（符記 size.hit）。 */
  readonly minTouchPx: number;
  /** 兩個互動元件之間的間距不小於 8（符記 space.2）。 */
  readonly minGapPx: number;
  /** U4：文字不小於 12 CSS px（符記 font.minOnPhone → xs）。 */
  readonly minFontPx: number;
  /** 交集的寬與高都超過這個值才算重疊（次像素的邊框接縫不算）。 */
  readonly overlapTolerancePx: number;
}

export const LIMITS: Limits = { minTouchPx: 44, minGapPx: 8, minFontPx: 12, overlapTolerancePx: 1 };

export interface Viewport {
  readonly name: string;
  readonly width: number;
  readonly height: number;
  /** 手機：模擬觸控與行動裝置。 */
  readonly phone: boolean;
}

/** U1 的固定視窗尺寸（遊戲用；後台另加手機直向 390×844）。 */
export const VIEWPORTS: readonly Viewport[] = [
  { name: 'phoneLandscapeS', width: 844, height: 390, phone: true },
  { name: 'phoneLandscapeL', width: 915, height: 412, phone: true },
  { name: 'tablet', width: 1024, height: 768, phone: true },
  { name: 'desktop', width: 1280, height: 720, phone: false },
  { name: 'desktopL', width: 1920, height: 1080, phone: false },
];

/** B13、U15 的聲明短句（ui-kit 的聲明元件：文字比對以這句為準，pill 外觀用 aria-label 帶這句）。 */
export const NOTICE_TEXT = '純積分，無儲值、無兌換';
/** 聲明元件的測試標記：ui-kit 規格是 disclaimer；百家樂現行是 points-only-notice。 */
export const NOTICE_SELECTOR = '[data-testid="disclaimer"], [data-testid="points-only-notice"]';
