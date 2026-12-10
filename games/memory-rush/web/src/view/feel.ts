// 打擊回饋的時間曲線（art-direction §6、§8）：純函式，不碰 PixiJS，方便單元測試。
// tick 是遊戲時間（1 tick = 50 ms，game-rules）；ms 是本地表現時間。
import { TICK_MS } from '../shared/rules';

/** 命中閃白的整段長度（tick）：120 ms。 */
export const HIT_FLASH_TICKS = 2.4;
/** 閃白最亮的那一段（tick）：約一幀（§6「閃白 1 幀」）。 */
const FLASH_PEAK_TICKS = 0.35;
/**
 * 任何閃光（命中閃白、大獎全畫面閃光）兩次之間至少相隔的毫秒：350 ms。§8 要求閃爍 < 3 Hz（光敏風險），
 * 1000 / 350 ≈ 2.86 Hz，任何 1 秒內最多 3 次（WCAG 2.3.1）。連射 233 ms 一發、四個人同時打同一隻時，
 * 每一發都閃會到 4 Hz 以上。兩種閃光都從這裡判斷，不各自寫間隔。
 */
const FLASH_MIN_GAP_MS = 350;

/** 這次命中要不要閃白：距離這個目標上一次閃白夠久才閃（縮放與火花照常播）。 */
export function canFlash(ticksSinceLastFlash: number): boolean {
  return ticksSinceLastFlash * TICK_MS >= FLASH_MIN_GAP_MS;
}

/** 閃白疊圖的不透明度：一開始全白一幀，之後快速淡掉。 */
export function flashAlpha(ticksSinceFlash: number): number {
  if (ticksSinceFlash < 0 || ticksSinceFlash >= HIT_FLASH_TICKS) return 0;
  if (ticksSinceFlash < FLASH_PEAK_TICKS) return 1;
  const k = (ticksSinceFlash - FLASH_PEAK_TICKS) / (HIT_FLASH_TICKS - FLASH_PEAK_TICKS);
  return 0.8 * (1 - k) * (1 - k);
}

/** 命中的縮放：0.92 → 1（§6）。 */
export function hitScale(ticksSinceHit: number): number {
  if (ticksSinceHit < 0 || ticksSinceHit >= HIT_FLASH_TICKS) return 1;
  return 0.92 + (0.08 * ticksSinceHit) / HIT_FLASH_TICKS;
}

/** 派彩數字彈跳：從小彈到最大、過頭再回彈，最後停在 1。 */
const POP = { from: 0.4, peak: 1.35, riseMs: 90, settleMs: 260 } as const;

export function popScale(ms: number): number {
  if (ms <= 0) return POP.from;
  if (ms < POP.riseMs) {
    const k = 1 - ms / POP.riseMs;
    return POP.from + (POP.peak - POP.from) * (1 - k * k * k);
  }
  const t = (ms - POP.riseMs) / POP.settleMs;
  if (t >= 1) return 1;
  return 1 + (POP.peak - 1) * Math.cos(t * Math.PI * 2.5) * (1 - t) * (1 - t);
}

/** 派彩數字的高度位移（往上為負）：先跳起 26 px，之後慢慢上飄。 */
export function popRise(ms: number): number {
  const hop = Math.min(1, Math.max(0, ms) / 250);
  return -26 * (1 - (1 - hop) * (1 - hop)) - Math.max(0, ms - 250) * 0.05;
}

/** 浮動文字的不透明度：前 70% 不透明，之後淡出。 */
export function floatAlpha(k: number): number {
  return k < 0.7 ? 1 : Math.max(0, 1 - (k - 0.7) / 0.3);
}

/** 大獎（倍率 ≥ 30，§6）。 */
export const JACKPOT_MULTIPLIER = 30;
/** 大獎的全畫面閃光與震動長度（ms）、震幅（邏輯像素）。 */
export const JACKPOT_MS = 500;
export const SHAKE_PX = 6;

/**
 * 畫面震動的位移（邏輯像素），elapsed 從 0 到 JACKPOT_MS。兩個頻率不同的正弦，
 * 振幅隨時間線性衰減到 0：不用亂數，同一個時刻永遠同一個位置（截圖穩定）。
 */
export function shakeOffset(elapsedMs: number, axis: 0 | 1): number {
  if (elapsedMs < 0 || elapsedMs >= JACKPOT_MS) return 0;
  const decay = 1 - elapsedMs / JACKPOT_MS;
  const phase = axis === 0 ? elapsedMs * 0.11 : elapsedMs * 0.143 + 1.3;
  return SHAKE_PX * decay * Math.sin(phase);
}

/**
 * 全畫面閃光與震動的狀態（大獎，§6）。開始播放的唯一入口是 trigger()，它自己檢查和上一次的間隔：
 * 呼叫端不用記得先問，大獎再密集（四個人、誰打的都算）也閃不到 3 Hz。被擋下的那次不重播，正在播的照原本進度淡出。
 */
export class ScreenFlash {
  /** 開始後經過的毫秒；不在播放時為 −1。 */
  elapsedMs = -1;
  private sinceStartMs = Number.POSITIVE_INFINITY;

  /** 要開始一次閃光；回傳有沒有真的開始。 */
  trigger(): boolean {
    if (this.sinceStartMs < FLASH_MIN_GAP_MS) return false;
    this.elapsedMs = 0;
    this.sinceStartMs = 0;
    return true;
  }

  advance(dtMs: number): void {
    this.sinceStartMs += dtMs;
    if (this.elapsedMs < 0) return;
    this.elapsedMs += dtMs;
    if (this.elapsedMs >= JACKPOT_MS) this.elapsedMs = -1;
  }

  reset(): void {
    this.elapsedMs = -1;
    this.sinceStartMs = Number.POSITIVE_INFINITY;
  }
}

/** 全畫面金色閃光的不透明度：一開始最亮，平方衰減。 */
export function jackpotFlashAlpha(elapsedMs: number): number {
  if (elapsedMs < 0 || elapsedMs >= JACKPOT_MS) return 0;
  const k = 1 - elapsedMs / JACKPOT_MS;
  return 0.5 * k * k;
}

/** 翻新貨光暈：4 格、每格 150 ms，一圈 0.6 秒（§5；§8 < 3 Hz）。 */
export const HALO_FRAME_MS = 150;
export const HALO_FRAMES = 4;

export function haloFrame(nowMs: number): number {
  return Math.floor(nowMs / HALO_FRAME_MS) % HALO_FRAMES;
}

/** Boss 被打中幾次之後換成受損外觀（純表現，不影響規則）。 */
export const BOSS_DAMAGED_HITS = 8;
