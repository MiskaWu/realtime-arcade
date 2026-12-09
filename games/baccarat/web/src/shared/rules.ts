// 規則數值（games/baccarat/docs/spec/game-rules.md §2、§4 與 table.md §3、§6）。規格是唯一來源，這裡只照抄。

export const PROTOCOL_VERSION = 1;

/** 押注區與勝方：閒、莊、和。 */
export type Area = 'P' | 'B' | 'T';
/** 發牌的兩方。 */
export type Side = 'P' | 'B';

export const AREAS: readonly Area[] = ['P', 'T', 'B'];
export const AREA_NAME: Readonly<Record<Area, string>> = { P: '閒', B: '莊', T: '和' };

/** 押注單位，也是單筆最小的注。 */
export const UNIT = 20;
/** 每位玩家、每局、每區的累計上限。 */
export const LIMITS: Readonly<Record<Area, number>> = { P: 10_000, B: 10_000, T: 2_000 };
export const CHIPS: readonly number[] = [20, 100, 500, 1000];

/** 開放下注的長度；只用來畫倒數環。 */
export const BET_WINDOW_MS = 12_000;
/** 截止前這段時間加強提示。 */
export const LAST_CALL_MS = 3_000;
/** 路單保留幾局。 */
export const HISTORY_MAX = 60;

/** 牌的編號 0…415 → 花色：0 黑桃、1 紅心、2 方塊、3 梅花。 */
export function suitOf(card: number): number {
  return Math.floor((card % 52) / 13);
}

/** 牌的編號 → 牌面：1 = A、2–10、11 = J、12 = Q、13 = K。 */
export function rankOf(card: number): number {
  return (card % 13) + 1;
}

/** 一張牌的點數：10、J、Q、K 是 0。 */
export function pointOf(card: number): number {
  const rank = rankOf(card);
  return rank <= 9 ? rank : 0;
}

/** 手牌點數。 */
export function handPoint(cards: readonly number[]): number {
  return cards.reduce((sum, card) => sum + pointOf(card), 0) % 10;
}
