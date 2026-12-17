// 規則數值（games/baccarat/docs/spec/game-rules.md §2、§4，table.md §3、§9，protocol.md §2）的前端鏡像。
// 規格是唯一來源，Go 端的程式版是 internal/sim/rules/rules.go 與 internal/table/core.go；
// rules.test.ts 會讀這兩個 Go 檔逐項比對，兩邊不一致就失敗。

/** protocol.md §2；core.go 的 ProtocolVersion。 */
export const PROTOCOL_VERSION = 1;

/** 押注區與勝方：閒、莊、和。 */
export type Area = 'P' | 'B' | 'T';
/** 發牌的兩方。 */
export type Side = 'P' | 'B';

export const AREAS: readonly Area[] = ['P', 'T', 'B'];
export const AREA_NAME: Readonly<Record<Area, string>> = { P: '閒', B: '莊', T: '和' };

// §2 牌
export const CARDS_PER_DECK = 52;
export const CARDS_PER_SUIT = 13;
/** 這個牌面以下點數就是牌面，以上（10、J、Q、K）是 0 點。 */
export const MAX_PIP_RANK = 9;
/** 手牌點數 = 總和 mod 這個數。 */
export const POINT_MODULO = 10;

// §4 押注與派彩
/** 押注單位，也是單筆最小的注。 */
export const UNIT = 20;
/** 每位玩家、每局、每區的累計上限。 */
export const LIMITS: Readonly<Record<Area, number>> = { P: 10_000, B: 10_000, T: 2_000 };
/** 派彩表：押這一區、開出那個勝方時，回報（含本金）是押注的 分子／分母 倍。 */
export const PAYOUTS: Readonly<Record<Area, Readonly<Record<Area, readonly [number, number]>>>> = {
  P: { P: [2, 1], B: [0, 1], T: [1, 1] },
  B: { P: [0, 1], B: [39, 20], T: [1, 1] },
  T: { P: [0, 1], B: [0, 1], T: [9, 1] },
};

/** 押注區上的賠率文字：這一區開出時，每押 1 淨贏多少，例如莊是「1 賠 0.95」。 */
export function oddsText(area: Area): string {
  const [num, den] = PAYOUTS[area][area];
  return `1 賠 ${String((num - den) / den)}`;
}

// table.md §3、§9
/** 開放下注的長度；只用來畫倒數環。 */
export const BET_WINDOW_MS = 12_000;
/** 前 4 張每張的翻牌間隔；演出由第一張的翻牌時刻推回發牌開始（art-direction §6.1）。 */
export const DEAL_FIRST_FOUR_MS = 700;
/** 路單保留幾局。 */
export const HISTORY_MAX = 60;

// 畫面數值：出自美術方向（docs/art-direction.md §2、§5），不是規則；rules.test.ts 只檢查它們和上面的規則相容。
/** 截止前這段時間加強提示。 */
export const LAST_CALL_MS = 3_000;
export const CHIPS: readonly number[] = [20, 100, 500, 1000];

/** 牌的編號 0…415 → 花色：0 黑桃、1 紅心、2 方塊、3 梅花。 */
export function suitOf(card: number): number {
  return Math.floor((card % CARDS_PER_DECK) / CARDS_PER_SUIT);
}

/** 牌的編號 → 牌面：1 = A、2–10、11 = J、12 = Q、13 = K。 */
export function rankOf(card: number): number {
  return (card % CARDS_PER_SUIT) + 1;
}

/** 一張牌的點數：10、J、Q、K 是 0。 */
export function pointOf(card: number): number {
  const rank = rankOf(card);
  return rank <= MAX_PIP_RANK ? rank : 0;
}

/** 手牌點數。 */
export function handPoint(cards: readonly number[]): number {
  return cards.reduce((sum, card) => sum + pointOf(card), 0) % POINT_MODULO;
}

/** 花色符號，依 suitOf 的編號。 */
const SUITS: readonly string[] = ['♠', '♥', '♦', '♣'];
/** 牌面文字，依 rankOf − 1。 */
const RANKS: readonly string[] = ['A', '2', '3', '4', '5', '6', '7', '8', '9', '10', 'J', 'Q', 'K'];
/** 接在花色後面，要求用文字樣式畫：少了它，手機會把花色畫成彩色表情符號。 */
const TEXT_STYLE = '︎';

/** 一張牌的文字，例如「♠A」「♥10」。 */
export function cardName(card: number): string {
  return `${SUITS[suitOf(card)] ?? ''}${TEXT_STYLE}${RANKS[rankOf(card) - 1] ?? ''}`;
}
