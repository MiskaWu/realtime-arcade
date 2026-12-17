// 擊破要演什麼（art-direction §6、§6.1、§8）：誰打的、哪一級、真假、減少動態，一次決定成一份計畫，
// effects 與 scene 照計畫畫，不各自寫 if。另有金幣路徑：位置只看渲染時間軸上的 tick，和名牌加分同一條時間線。
// 純函式，不碰 PixiJS。
import { coinArrive, coinGo } from '../state/celebrate';
import type { KillTier } from '../state/celebrate';

/** 別人的演出相對於自己的透明度與文字大小（§6）。 */
export const OTHER_ALPHA = 0.6;
export const OTHER_SCALE = 0.7;

export interface KillShow {
  /** 碎屑、火花、圓環、金幣這類粒子要不要出現（減少動態時全部不出現）。 */
  readonly particles: boolean;
  readonly coins: number;
  readonly rings: number;
  readonly gold: boolean;
  readonly multText: boolean;
  /** 文字從小彈到大（減少動態時只淡入淡出）。 */
  readonly pop: boolean;
  /** 自己打下 Boss：壓暗、中央大字。 */
  readonly fullscreen: boolean;
  readonly shake: boolean;
  readonly seatBadge: boolean;
  /** 金幣到時名牌亮起。 */
  readonly plateGlow: boolean;
  readonly alpha: number;
  readonly textScale: number;
}

export interface KillWho {
  readonly mine: boolean;
  /** 翻新貨假貨：擊殺成立但派彩 0，不慶祝。 */
  readonly fake: boolean;
  readonly reducedMotion: boolean;
}

export function killShow(tier: KillTier, who: KillWho): KillShow {
  const celebrate = !who.fake;
  const motion = !who.reducedMotion;
  return {
    particles: motion,
    coins: celebrate && motion ? tier.coins : 0,
    rings: motion ? tier.rings : 0,
    gold: celebrate && tier.gold,
    // 別人的大獎倍率寫在他的座位提示裡，擊殺點不再寫一次
    multText: celebrate && tier.multText && (who.mine || !tier.seatBadge),
    pop: motion,
    fullscreen: celebrate && who.mine && tier.fullscreen,
    shake: celebrate && who.mine && tier.fullscreen && motion,
    seatBadge: celebrate && !who.mine && tier.seatBadge,
    plateGlow: celebrate,
    alpha: who.mine ? 1 : OTHER_ALPHA,
    textScale: who.mine ? 1 : OTHER_SCALE,
  };
}

/** 散開階段：多久散到定點（tick）、散開的半徑範圍（px）。 */
const SPREAD_TICKS = 4;
const SPREAD_MIN_PX = 24;
const SPREAD_MAX_PX = 40;
/** 噴泉：初速（px／tick）與重力（px／tick²）。 */
const FOUNTAIN_VX = 17;
const FOUNTAIN_VY_MIN = 27;
const FOUNTAIN_VY_MAX = 45;
const FOUNTAIN_G = 4;

/** 0..1 的固定雜湊：同一枚金幣每次都同一個樣子（截圖穩定、不用 Math.random）。 */
function hash01(i: number, salt: number): number {
  const x = Math.sin(i * 12.9898 + salt * 78.233) * 43758.5453;
  return x - Math.floor(x);
}

function easeOut(k: number): number {
  return 1 - (1 - k) * (1 - k);
}

function easeInOut(k: number): number {
  return k < 0.5 ? 2 * k * k : 1 - 2 * (1 - k) * (1 - k);
}

/** 一枚金幣的路徑（世界座標，px）：t0 出現在擊殺點，散開或往上噴，go 起飛向名牌，arrive 到達並消失。 */
export class CoinPath {
  t0 = 0;
  go = 0;
  arrive = 0;
  x0 = 0;
  y0 = 0;
  tx = 0;
  ty = 0;
  /** 散開的定點；噴泉時是初速。 */
  ax = 0;
  ay = 0;
  fountain = false;

  reset(
    t0: number,
    tier: KillTier,
    i: number,
    n: number,
    x0: number,
    y0: number,
    tx: number,
    ty: number,
  ): void {
    this.t0 = t0;
    this.go = coinGo(t0, tier, i);
    this.arrive = coinArrive(t0, tier, i);
    this.x0 = x0;
    this.y0 = y0;
    this.tx = tx;
    this.ty = ty;
    this.fountain = tier.fountain;
    if (tier.fountain) {
      this.ax = (hash01(i, 1) - 0.5) * 2 * FOUNTAIN_VX;
      this.ay = -(FOUNTAIN_VY_MIN + hash01(i, 2) * (FOUNTAIN_VY_MAX - FOUNTAIN_VY_MIN));
      return;
    }
    // 往上方半圈散開（不擋擊殺點正上方的數字太久：之後就飛走了）
    const a = -Math.PI / 2 + (n > 1 ? i / (n - 1) - 0.5 : 0) * Math.PI * 1.3;
    const r = SPREAD_MIN_PX + hash01(i, 3) * (SPREAD_MAX_PX - SPREAD_MIN_PX);
    this.ax = x0 + Math.cos(a) * r;
    this.ay = y0 + Math.sin(a) * r;
  }

  /** 起飛前（t0 ≤ rt ≤ go）的位置；rt 超過 go 時停在起飛點。 */
  launchPos(rt: number, out: { x: number; y: number }): void {
    const dt = Math.max(0, Math.min(rt, this.go) - this.t0);
    if (this.fountain) {
      out.x = this.x0 + this.ax * dt;
      out.y = this.y0 + this.ay * dt + 0.5 * FOUNTAIN_G * dt * dt;
      return;
    }
    const k = easeOut(Math.min(1, dt / SPREAD_TICKS));
    out.x = this.x0 + (this.ax - this.x0) * k;
    out.y = this.y0 + (this.ay - this.y0) * k;
  }
}

export function newCoinPath(): CoinPath {
  return new CoinPath();
}

/** 畫面時刻 rt 的金幣位置寫進 out；看不到（還沒出現或已經到達）時回傳 false。 */
export function coinPos(c: CoinPath, rt: number, out: { x: number; y: number }): boolean {
  if (rt < c.t0 || rt >= c.arrive) return false;
  c.launchPos(rt, out);
  if (rt <= c.go) return true;
  const sx = out.x;
  const sy = out.y;
  const k = easeInOut((rt - c.go) / (c.arrive - c.go));
  out.x = sx + (c.tx - sx) * k;
  out.y = sy + (c.ty - sy) * k;
  return true;
}
