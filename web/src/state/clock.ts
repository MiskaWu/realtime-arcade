// netcode §4 時鐘同步與 §5 渲染延遲 D。純計算：所有時間都由呼叫端傳入（單調毫秒），不碰時間來源。
// 送 Ping 的節奏在 net 與 app；這裡只負責「樣本 → 估計 → 平滑套用」。
import { TICK_MS } from '../shared/rules';

/** netcode §13 參數表的用戶端參數。 */
const CLOCK_SAMPLES = 9;
const SMOOTH_MS_PER_FRAME = 0.5;
const SNAP_MS = 100;

/** 中位數（會排序傳入的陣列片段）。 */
function median(buf: Float64Array, n: number): number {
  const v = buf.subarray(0, n).sort();
  const m = n >> 1;
  return n % 2 === 1 ? (v[m] ?? 0) : ((v[m - 1] ?? 0) + (v[m] ?? 0)) / 2;
}

export class ClockSync {
  /** 套用中的偏移：伺服器毫秒 − 本地毫秒。 */
  offsetMs = 0;
  /** 由樣本算出的估計值；套用值每畫面最多向它靠攏 0.5 ms。 */
  targetMs = 0;
  hasEstimate = false;
  rttMs = 0;
  snapCount = 0;
  /** Frame 防呆把偏移往上補的次數。 */
  frameBumps = 0;
  private readonly rtts = new Float64Array(CLOCK_SAMPLES);
  private readonly samples = new Float64Array(CLOCK_SAMPLES);
  private count = 0;
  private head = 0;
  private readonly scratch = new Float64Array(CLOCK_SAMPLES);
  private fromSamples = false;

  /** 重連或新的一局：丟掉所有樣本。 */
  reset(): void {
    this.count = 0;
    this.head = 0;
    this.hasEstimate = false;
    this.fromSamples = false;
    this.offsetMs = 0;
    this.targetMs = 0;
    this.rttMs = 0;
  }

  /**
   * Ping{t0} → Pong{S, e}，於本地 t1 收到。開局前（tick 固定 0）的樣本沒有意義，呼叫端不得餵進來。
   */
  addSample(t0: number, t1: number, serverTick: number, elapsedMs: number): void {
    const rtt = Math.max(0, t1 - t0);
    const server = serverTick * TICK_MS + elapsedMs;
    this.rtts[this.head] = rtt;
    this.samples[this.head] = server + rtt / 2 - t1;
    this.head = (this.head + 1) % CLOCK_SAMPLES;
    this.count = Math.min(this.count + 1, CLOCK_SAMPLES);
    this.recompute();
  }

  private recompute(): void {
    const n = this.count;
    this.scratch.set(this.rtts);
    const medRtt = median(this.scratch, n);
    const limit = medRtt * 1.5 + 10;
    let kept = 0;
    for (let i = 0; i < n; i++) {
      const r = this.rtts[i] ?? 0;
      if (r > limit) continue;
      this.scratch[kept++] = this.samples[i] ?? 0;
    }
    if (kept === 0) return;
    this.rttMs = medRtt;
    this.targetMs = median(this.scratch, kept);
    if (!this.fromSamples || Math.abs(this.targetMs - this.offsetMs) > SNAP_MS) {
      if (this.fromSamples) this.snapCount++;
      this.offsetMs = this.targetMs;
    }
    this.hasEstimate = true;
    this.fromSamples = true;
  }

  /** 每個畫面呼叫一次：套用值向估計值平滑靠攏。 */
  update(): void {
    const d = this.targetMs - this.offsetMs;
    if (d > SMOOTH_MS_PER_FRAME) this.offsetMs += SMOOTH_MS_PER_FRAME;
    else if (d < -SMOOTH_MS_PER_FRAME) this.offsetMs -= SMOOTH_MS_PER_FRAME;
    else this.offsetMs = this.targetMs;
  }

  /**
   * 收到 Frame{tick} 時的防呆：比估計的伺服器 tick 新 0.5 tick 以上 → 偏移估低了，立即補上差額。
   * 還沒有任何樣本時，以 Frame 到達時間當起點。
   */
  onFrame(tick: number, now: number): void {
    const serverMs = tick * TICK_MS;
    if (!this.hasEstimate) {
      this.offsetMs = serverMs - now;
      this.targetMs = this.offsetMs;
      this.hasEstimate = true;
      return;
    }
    const est = (now + this.offsetMs) / TICK_MS;
    if (tick - est >= 0.5) {
      this.offsetMs = serverMs - now;
      if (this.targetMs < this.offsetMs) this.targetMs = this.offsetMs;
      this.frameBumps++;
    }
  }

  /** estServerTick(now) = (now + offset) / 50 */
  serverTick(now: number): number {
    return (now + this.offsetMs) / TICK_MS;
  }
}

/** netcode §5：D = clamp(ceil((rtt/2 + jitterP95) / 50) + 1, 2, 6)，每 2 秒最多變動 1，變動時 500 ms 平滑過渡。 */
export const RENDER_DELAY_MIN = 2;
export const RENDER_DELAY_MAX = 6;
const DELAY_STEP_INTERVAL_MS = 2000;
const DELAY_BLEND_MS = 500;
const LAG_WINDOW = 40;

export class RenderDelay {
  /** 目前生效的整數 D（過渡完成後的值）。 */
  ticks = RENDER_DELAY_MIN;
  private from = RENDER_DELAY_MIN;
  private changedAt = Number.NEGATIVE_INFINITY;
  private readonly lags = new Float64Array(LAG_WINDOW);
  private readonly scratch = new Float64Array(LAG_WINDOW);
  private lagCount = 0;
  private lagHead = 0;
  jitterP95Ms = 0;

  reset(): void {
    this.ticks = RENDER_DELAY_MIN;
    this.from = RENDER_DELAY_MIN;
    this.changedAt = Number.NEGATIVE_INFINITY;
    this.lagCount = 0;
    this.lagHead = 0;
    this.jitterP95Ms = 0;
  }

  /** Frame 到達的延遲（估計伺服器毫秒 − tick × 50）；用來估抖動。 */
  onFrameLag(lagMs: number): void {
    this.lags[this.lagHead] = lagMs;
    this.lagHead = (this.lagHead + 1) % LAG_WINDOW;
    this.lagCount = Math.min(this.lagCount + 1, LAG_WINDOW);
  }

  /** 依 rtt 與抖動決定目標 D，必要時跨一步。 */
  update(now: number, rttMs: number): void {
    const n = this.lagCount;
    if (n >= 2) {
      this.scratch.set(this.lags);
      const v = this.scratch.subarray(0, n).sort();
      const med = v[n >> 1] ?? 0;
      const p95 = v[Math.min(n - 1, Math.ceil(n * 0.95) - 1)] ?? 0;
      this.jitterP95Ms = Math.max(0, p95 - med);
    }
    const want = Math.min(
      Math.max(Math.ceil((rttMs / 2 + this.jitterP95Ms) / TICK_MS) + 1, RENDER_DELAY_MIN),
      RENDER_DELAY_MAX,
    );
    if (want === this.ticks || now - this.changedAt < DELAY_STEP_INTERVAL_MS) return;
    this.from = this.value(now);
    this.ticks += want > this.ticks ? 1 : -1;
    this.changedAt = now;
  }

  /** 平滑後的 D（tick，可為小數）。 */
  value(now: number): number {
    const t = (now - this.changedAt) / DELAY_BLEND_MS;
    if (t >= 1) return this.ticks;
    return this.from + (this.ticks - this.from) * Math.max(0, t);
  }
}
