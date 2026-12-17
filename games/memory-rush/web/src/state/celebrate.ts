// 擊破演出的分級與金幣時刻（art-direction §6.1）。只看目標倍率，純表現：不影響命中、機率、派彩與結算。
// 名牌加分的時刻（mirror 的時間線）和金幣飛到名牌的時刻（view）都從這裡算，兩邊是同一組數字。
// 時間一律是渲染時間軸上的 tick（可為小數），不碰時鐘。
import { ROUND_TICKS } from '../shared/rules';

export interface KillTier {
  readonly level: number;
  /** 目標倍率 ≥ 這個值就到這一級。 */
  readonly minMultiplier: number;
  /** 自己那份的金幣枚數；派彩平分成這麼多份，一枚到一份。 */
  readonly coins: number;
  /** 爆炸圓環的圈數（1 座位色；2 加白色內圈；3 放大一圈）。 */
  readonly rings: number;
  /** 金色外圈。 */
  readonly gold: boolean;
  /** 倍率字「×M」。 */
  readonly multText: boolean;
  /** 金幣往上噴（否則在擊殺點附近散開）。 */
  readonly fountain: boolean;
  /** 自己打下時的滿版（壓暗、中央大字、震動）。 */
  readonly fullscreen: boolean;
  /** 別人打下時在他的座位區提示。 */
  readonly seatBadge: boolean;
  /** 擊殺後多久開始飛、飛多久、每枚之間隔多久（tick）。 */
  readonly waitTicks: number;
  readonly flyTicks: number;
  readonly gapTicks: number;
}

/** art-direction §6.1 的表格，由低到高。 */
export const KILL_TIERS: readonly KillTier[] = [
  {
    level: 1,
    minMultiplier: 2,
    coins: 3,
    rings: 1,
    gold: false,
    multText: false,
    fountain: false,
    fullscreen: false,
    seatBadge: false,
    waitTicks: 4,
    flyTicks: 8,
    gapTicks: 1,
  },
  {
    level: 2,
    minMultiplier: 5,
    coins: 5,
    rings: 2,
    gold: false,
    multText: false,
    fountain: false,
    fullscreen: false,
    seatBadge: false,
    waitTicks: 5,
    flyTicks: 9,
    gapTicks: 1,
  },
  {
    level: 3,
    minMultiplier: 10,
    coins: 8,
    rings: 3,
    gold: false,
    multText: true,
    fountain: false,
    fullscreen: false,
    seatBadge: false,
    waitTicks: 5,
    flyTicks: 9,
    gapTicks: 1,
  },
  {
    level: 4,
    minMultiplier: 30,
    coins: 12,
    rings: 3,
    gold: true,
    multText: true,
    fountain: false,
    fullscreen: false,
    seatBadge: true,
    waitTicks: 6,
    flyTicks: 9,
    gapTicks: 1,
  },
  {
    level: 5,
    minMultiplier: 100,
    coins: 28,
    rings: 3,
    gold: true,
    multText: true,
    fountain: true,
    fullscreen: true,
    seatBadge: true,
    waitTicks: 14,
    flyTicks: 10,
    gapTicks: 0.7,
  },
];

/** 倍率落在哪一級：門檻之間取低的那一級，低於最低門檻算第 1 級。 */
export function killTier(multiplier: number): KillTier {
  let best = KILL_TIERS[0];
  for (const t of KILL_TIERS) if (multiplier >= t.minMultiplier) best = t;
  if (best === undefined) throw new Error('分級表是空的');
  return best;
}

/** 整串金幣要壓進 tick 1800 時的縮放比例（1 = 不用縮）：局尾的擊殺在結算畫面出現前一定加完。 */
function squeeze(t0: number, tier: KillTier): number {
  const span = tier.waitTicks + tier.flyTicks + tier.gapTicks * (tier.coins - 1);
  const room = ROUND_TICKS - t0;
  if (span <= room) return 1;
  return Math.max(0, room) / span;
}

/** 擊殺在 t0 的第 i 枚金幣到達名牌的 tick。 */
export function coinArrive(t0: number, tier: KillTier, i: number): number {
  const k = squeeze(t0, tier);
  return t0 + k * (tier.waitTicks + tier.flyTicks + tier.gapTicks * i);
}

/** 第 i 枚開始飛向名牌的 tick（到達往前一段飛行）。 */
export function coinGo(t0: number, tier: KillTier, i: number): number {
  return coinArrive(t0, tier, i) - squeeze(t0, tier) * tier.flyTicks;
}

/** 第一枚與最後一枚到達的 tick。 */
export function coinWindow(t0: number, tier: KillTier): { first: number; last: number } {
  return { first: coinArrive(t0, tier, 0), last: coinArrive(t0, tier, tier.coins - 1) };
}

/** 畫面時刻 rt 已經到了幾枚（逐枚比對，和顯示層畫金幣用的是同一個式子）。 */
export function coinsArrived(t0: number, tier: KillTier, rt: number): number {
  let n = 0;
  for (let i = 0; i < tier.coins; i++) {
    if (coinArrive(t0, tier, i) > rt) break;
    n++;
  }
  return n;
}
