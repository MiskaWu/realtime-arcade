// 霓虹果園的呈現資料：符號名、賠付表、線與輪帶。結果一律以伺服器送來的盤面為準，這裡只用來畫轉動中的輪帶與說明頁。
// 內容要和 games/slots/titles/neon-orchard 相同，title.test.ts 會比對。

export const TITLE_ID = 'neon-orchard';
export const REELS = 5;
export const ROWS = 3;

interface SymbolInfo {
  readonly id: string;
  readonly code: string;
  readonly name: string;
  /** 3、4、5 連的線注倍數。 */
  readonly pays: readonly [number, number, number];
}

export const SYMBOLS: readonly SymbolInfo[] = [
  { id: 'WILD', code: 'W', name: '百搭星', pays: [50, 250, 1000] },
  { id: 'SEVEN', code: '7', name: '七', pays: [50, 200, 1000] },
  { id: 'BELL', code: 'B', name: '鈴鐺', pays: [30, 120, 500] },
  { id: 'MELON', code: 'M', name: '西瓜', pays: [25, 80, 300] },
  { id: 'GRAPE', code: 'G', name: '葡萄', pays: [15, 50, 150] },
  { id: 'PLUM', code: 'P', name: '李子', pays: [12, 40, 120] },
  { id: 'LEMON', code: 'L', name: '檸檬', pays: [10, 25, 100] },
  { id: 'CHERRY', code: 'C', name: '櫻桃', pays: [8, 20, 60] },
];

/** 每條線在各輪取哪一列（0 = 上）。 */
export const LINES: readonly (readonly number[])[] = [
  [1, 1, 1, 1, 1],
  [0, 0, 0, 0, 0],
  [2, 2, 2, 2, 2],
  [0, 1, 2, 1, 0],
  [2, 1, 0, 1, 2],
  [1, 0, 0, 0, 1],
  [1, 2, 2, 2, 1],
  [0, 0, 1, 2, 2],
  [2, 2, 1, 0, 0],
  [0, 1, 1, 1, 0],
];

const MIDDLE = 'W 7 B L P G M C L C P G B L M C P 7 L G C P B L M C G P L C';

/** rtp96 的輪帶（符號代碼）。 */
export const STRIPS: readonly string[] = [
  'B W 7 M L G P C L B M C G P L C B 7 M L G P C L B M G P L C',
  MIDDLE,
  MIDDLE,
  MIDDLE,
  'W B P L M C G 7 P L B C P L M G W C B P L P C L M B G P L C',
];

const byCode = new Map(SYMBOLS.map((s) => [s.code, s.id]));
const byId = new Map(SYMBOLS.map((s) => [s.id, s.name]));

/** 每輪的符號 id。 */
export const STRIP_IDS: readonly (readonly string[])[] = STRIPS.map((s) =>
  s.split(' ').map((c) => byCode.get(c) ?? ''),
);

export function symbolName(id: string): string {
  return byId.get(id) ?? id;
}
