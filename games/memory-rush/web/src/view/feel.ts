// 打擊回饋的時間曲線（art-direction §6、§8）：純函式，不碰 PixiJS，方便單元測試。
// tick 是遊戲時間（1 tick = 50 ms，game-rules）；ms 是本地表現時間。
// 跟著遊戲事件走的（命中縮放、金幣、名牌亮起、Boss 警告）用 tick；對人眼的上限（閃爍頻率、震動長度、壓暗）一律用 ms：
// 網路卡住時遊戲時間會停住再跳，眼睛看到的只有畫面時間（lessons L-903）。
import { BOSS_TICKS, Kind, TICK_MS } from '../shared/rules';

/** 命中閃白的整段長度：120 ms（閃白以畫面時間播，縮放以遊戲時間播，兩者等長）。 */
export const HIT_FLASH_MS = 120;
export const HIT_FLASH_TICKS = HIT_FLASH_MS / TICK_MS;
/** 閃白最亮的那一段：約一幀（§6「閃白 1 幀」）。 */
const FLASH_PEAK_MS = 17.5;

/**
 * 同一目標兩次閃白之間至少相隔的毫秒，以及最亮時疊多少白（§6、§8）。
 * 一般目標 350 ms：1000 / 350 ≈ 2.86 Hz，任何 1 秒內最多 3 次（WCAG 2.3.1）；連射 233 ms 一發、四個人同時打同一隻時，
 * 每一發都閃會到 4 Hz 以上。Boss 面積大（半徑 70），500 ms、只疊 35%：四人集火時 1 秒最多 2 次、亮度變化也小。
 *
 * 間隔一律用畫面時間（本地 ms）算，不用遊戲 tick：網路卡住時遊戲時間停住，封包補到後一口氣往前，
 * 晚畫出來的命中和下一發準時的命中在遊戲時間相隔 350 ms，眼睛看到的可能只差 100 ms。光敏看的是眼睛看到的。
 */
export interface FlashRule {
  readonly gapMs: number;
  readonly peak: number;
}
export const FLASH_NORMAL: FlashRule = { gapMs: 350, peak: 1 };
export const FLASH_BOSS: FlashRule = { gapMs: 500, peak: 0.35 };

/** 這種目標用哪一條閃白規則。 */
export function flashRule(kind: number): FlashRule {
  return kind === Kind.GPUBoss ? FLASH_BOSS : FLASH_NORMAL;
}

/** 閃白疊圖的不透明度（最亮 = 1）：一開始全白一幀，之後快速淡掉。 */
export function flashAlpha(msSinceFlash: number): number {
  if (msSinceFlash < 0 || msSinceFlash >= HIT_FLASH_MS) return 0;
  if (msSinceFlash < FLASH_PEAK_MS) return 1;
  const k = (msSinceFlash - FLASH_PEAK_MS) / (HIT_FLASH_MS - FLASH_PEAK_MS);
  return 0.8 * (1 - k) * (1 - k);
}

/**
 * 一個目標的命中閃白（§6、§8）。開始播放的唯一入口是 hit()，它自己檢查和上一次的間隔：
 * 呼叫端在每一次新命中第一次畫出來的那一幀叫它，不用記得先問；被擋下的那次不閃（縮放與火花照常播）。
 * 目標物件會被物件池重用，換種類時用 useRule 換規則。
 */
export class HitFlash {
  private startMs = Number.NEGATIVE_INFINITY;
  private rule: FlashRule = FLASH_NORMAL;

  useRule(rule: FlashRule): void {
    this.rule = rule;
  }

  /** 一次新的命中在畫面時間 nowMs 畫出來；回傳有沒有真的開始閃白。 */
  hit(nowMs: number): boolean {
    if (nowMs - this.startMs < this.rule.gapMs) return false;
    this.startMs = nowMs;
    return true;
  }

  /** 距離這次閃白開始的毫秒；沒閃過是 +∞。 */
  sinceMs(nowMs: number): number {
    return nowMs - this.startMs;
  }

  alpha(nowMs: number): number {
    return this.rule.peak * flashAlpha(this.sinceMs(nowMs));
  }

  reset(): void {
    this.startMs = Number.NEGATIVE_INFINITY;
  }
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

function clamp01(v: number): number {
  return v <= 0 ? 0 : v >= 1 ? 1 : v;
}

/** 震動（只在自己打下 Boss，§6；減少動態時呼叫端不叫它）：長度與震幅。 */
export const SHAKE_MS = 500;
export const SHAKE_PX = 6;

/**
 * 畫面震動的位移（邏輯像素），elapsed 從 0 到 SHAKE_MS。兩個頻率不同的正弦，
 * 振幅隨時間線性衰減到 0：不用亂數，同一個時刻永遠同一個位置（截圖穩定）。
 */
export function shakeOffset(elapsedMs: number, axis: 0 | 1): number {
  if (elapsedMs < 0 || elapsedMs >= SHAKE_MS) return 0;
  const decay = 1 - elapsedMs / SHAKE_MS;
  const phase = axis === 0 ? elapsedMs * 0.11 : elapsedMs * 0.143 + 1.3;
  return SHAKE_PX * decay * Math.sin(phase);
}

/** Boss 警告的區間：每個進場 tick 前 40 tick 到後 10 tick（§6，2.5 秒）。 */
export const BOSS_WARN_LEAD = 40;
export const BOSS_WARN_TAIL = 10;
const BOSS_WARN_SPAN = BOSS_WARN_LEAD + BOSS_WARN_TAIL;

/**
 * 畫面時刻 rt 的 Boss 警告進度 0..1；不在警告區間時 −1。只看規則寫死的進場時刻（game-rules §5），
 * 不等 Boss 進場的事件，也不看任何還沒公開的結果。
 */
export function bossWarning(rt: number): number {
  for (const b of BOSS_TICKS) {
    const k = (rt - (b - BOSS_WARN_LEAD)) / BOSS_WARN_SPAN;
    if (k >= 0 && k < 1) return k;
  }
  return -1;
}

/** 警告條滑入／淡入的包絡：頭尾各 0.3 秒（區間的 12%）由 0 到 1，中間停在 1；不在區間（k < 0）是 0。 */
const WARN_EDGE = 0.12;
export function warnEnvelope(k: number): number {
  if (k < 0 || k >= 1) return 0;
  return Math.min(1, k / WARN_EDGE, (1 - k) / WARN_EDGE);
}

/** 警告期間背景壓暗的上限。 */
export const WARN_DIM = 0.3;

/** 自己打下 Boss 的滿版（§6）：整段長度、幾毫秒後才能略過、壓暗上限、暗下與淡回的時刻、略過後收掉要多久。 */
export const BOSS_SHOW_MS = 2500;
export const BOSS_SKIP_FROM_MS = 1000;
const BOSS_DIM = 0.45;
const BOSS_DIM_IN_MS = 200;
const BOSS_DIM_OUT_AT = 1900;
const BOSS_TEXT_IN_MS = 100;
const BOSS_TEXT_OUT_AT = 2000;
const BOSS_TEXT_OUT_MS = 400;
const SKIP_FADE_MS = 150;

/**
 * 滿版的進度。壓暗只暗一次：暗到底之後只會一路變亮（一次變暗、一次變亮算一次閃光）。
 * 開頭 1 秒不能略過：打 Boss 的玩家都在連點，一按就收等於看不到。1 秒後的下一次按開火才略過，
 * 從那一刻起 150 ms 內收掉，之後不再出現；金幣、加分與開火本身不歸它管，照常進行。
 */
export class BossShow {
  private startMs = Number.NaN;
  private skipMs = Number.NaN;

  start(nowMs: number): void {
    this.startMs = nowMs;
    this.skipMs = Number.NaN;
  }

  /** 按了開火；沒在演、開頭 1 秒內、或已經略過時不影響（也不會先記著，等到 1 秒再收）。 */
  skip(nowMs: number): void {
    if (this.elapsed(nowMs) < BOSS_SKIP_FROM_MS || !Number.isNaN(this.skipMs)) return;
    this.skipMs = nowMs;
  }

  reset(): void {
    this.startMs = Number.NaN;
    this.skipMs = Number.NaN;
  }

  /** 開始後經過的毫秒；沒在演是 −1。 */
  elapsed(nowMs: number): number {
    if (Number.isNaN(this.startMs)) return -1;
    const e = nowMs - this.startMs;
    return e >= 0 && e < BOSS_SHOW_MS ? e : -1;
  }

  active(nowMs: number): boolean {
    return this.elapsed(nowMs) >= 0 && this.skipFactor(nowMs) > 0;
  }

  dim(nowMs: number): number {
    const e = this.elapsed(nowMs);
    if (e < 0) return 0;
    const inK = clamp01(e / BOSS_DIM_IN_MS);
    const outK = 1 - clamp01((e - BOSS_DIM_OUT_AT) / (BOSS_SHOW_MS - BOSS_DIM_OUT_AT));
    return BOSS_DIM * inK * outK * this.skipFactor(nowMs);
  }

  textAlpha(nowMs: number): number {
    const e = this.elapsed(nowMs);
    if (e < 0) return 0;
    const inK = clamp01(e / BOSS_TEXT_IN_MS);
    const outK = 1 - clamp01((e - BOSS_TEXT_OUT_AT) / BOSS_TEXT_OUT_MS);
    return inK * outK * this.skipFactor(nowMs);
  }

  private skipFactor(nowMs: number): number {
    if (Number.isNaN(this.skipMs)) return 1;
    return 1 - clamp01((nowMs - this.skipMs) / SKIP_FADE_MS);
  }
}

/** 名牌亮起：第一枚金幣到時亮，最後一枚到之後 PLATE_GLOW_TAIL tick 內淡掉（跟金幣同一條時間線）。 */
export const PLATE_GLOW_TAIL = 6;
export function plateGlow(rt: number, first: number, last: number): number {
  if (rt < first) return 0;
  if (rt <= last) return 1;
  return 1 - clamp01((rt - last) / PLATE_GLOW_TAIL);
}

/**
 * 一個名牌的亮起：每次擊破各記一段，畫的時候取最亮的那一段。
 * 連續擊破時各段的金幣到達時刻不同（Boss 的比記憶卡晚很多），只記一段的話，後一次會蓋掉還沒演的前一次。
 */
export class PlateGlow {
  private readonly windows: { first: number; last: number }[] = [];

  add(first: number, last: number): void {
    this.windows.push({ first, last });
  }

  /** 畫面時刻 rt 的亮度 0..1；rt 只會往前走，淡完的那幾段順手丟掉。 */
  alpha(rt: number): number {
    let a = 0;
    let w = 0;
    const ws = this.windows;
    for (const g of ws) {
      if (rt >= g.last + PLATE_GLOW_TAIL) continue;
      a = Math.max(a, plateGlow(rt, g.first, g.last));
      ws[w++] = g;
    }
    ws.length = w;
    return a;
  }

  reset(): void {
    this.windows.length = 0;
  }
}

/** 別人大獎的座位區提示：淡入 150 ms、停住、1.6 秒內淡掉（只淡入淡出，不彈跳）。 */
export const BADGE_MS = 1600;
const BADGE_FADE_MS = 150;
const BADGE_OUT_MS = 300;
export function badgeAlpha(ms: number): number {
  if (ms <= 0 || ms >= BADGE_MS) return 0;
  return Math.min(1, ms / BADGE_FADE_MS, (BADGE_MS - ms) / BADGE_OUT_MS);
}

/** 翻新貨光暈：4 格、每格 150 ms，一圈 0.6 秒（§5；§8 < 3 Hz）。 */
export const HALO_FRAME_MS = 150;
export const HALO_FRAMES = 4;

export function haloFrame(nowMs: number): number {
  return Math.floor(nowMs / HALO_FRAME_MS) % HALO_FRAMES;
}

/** Boss 被打中幾次之後換成受損外觀（純表現，不影響規則）。 */
export const BOSS_DAMAGED_HITS = 8;
