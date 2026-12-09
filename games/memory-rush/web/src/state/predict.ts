// netcode §6：只預測自己的子彈。按下開火就出膛（時間扭曲收斂），ack 後綁定 bullet_id，被拒或逾時就回滾。
// 純邏輯：時間由呼叫端傳入；不預測命中、擊殺、派彩、庫存與行情。
import { BETS, RejectReason, TICK_MS, isPlayingPhase } from '../shared/rules';
import { angleValid } from './geom';

/** 預測收斂時間 Tc（netcode §13）。 */
export const CONVERGE_MS = 400;
/** ack 逾時（netcode §13）。 */
export const ACK_TIMEOUT_MS = 1000;
/**
 * 本地開火間隔下限。伺服器以 tick 計冷卻（4 tick = 200 ms）；本地多留 25 ms 吸收網路抖動，
 * 避免兩發在伺服器端落在相距不到 4 tick 的 tick 而被拒。
 */
export const FIRE_SPACING_MS = 225;
/** 綁定時視覺年齡與權威年齡的差距，至少花這麼久平滑接上。 */
const BIND_BLEND_MS = 150;
/** 連續幾次 ack 逾時就主動重連。 */
export const SUSPICIOUS_TIMEOUTS = 2;
const HISTORY = 32;

export type PredictionStatus = 'pending' | 'bound' | 'rejected' | 'timeout' | 'dropped';

export interface Prediction {
  readonly clientSeq: number;
  readonly seat: number;
  readonly angle: number;
  readonly bet: number;
  /** 按下的本地時間（毫秒）。 */
  readonly pressedAt: number;
  /** 按下當下的 renderTick。 */
  readonly pressRenderTick: number;
  /** 綁定前估計的 L（毫秒）。 */
  readonly lEstMs: number;
  bound: boolean;
  bulletId: number;
  fireTick: number;
  /** 綁定後以實際 fire_tick 算出的 L（毫秒）。 */
  lMs: number;
  /** 綁定當下的 τ。 */
  bindTau: number;
  /** 綁定當下「視覺年齡 − 權威年齡」（tick），之後線性收斂到 0。 */
  bindOffset: number;
  /** 收斂結束的 τ；之後這顆子彈就是普通子彈。 */
  convergeEnd: number;
}

/** 給測試鉤子與 UI 看的結果紀錄。 */
export interface PredictionOutcome {
  clientSeq: number;
  bet: number;
  status: PredictionStatus;
  bulletId: number;
  reason: number;
  /** 建立這一發時的本地時間（毫秒）；L4 用它檢查間隔不短於冷卻（lessons L-902）。 */
  pressedAt: number;
}

export interface PrecheckInput {
  readonly phase: number;
  readonly seat: number;
  readonly angle: number;
  readonly bet: number;
  readonly displayChips: number;
  readonly now: number;
}

export class Predictor {
  readonly active: Prediction[] = [];
  readonly history: PredictionOutcome[] = [];
  nextSeq = 1;
  lastLocalFireAt = Number.NEGATIVE_INFINITY;
  consecutiveTimeouts = 0;
  rejectCount = 0;
  timeoutCount = 0;

  reset(): void {
    this.active.length = 0;
    this.history.length = 0;
    this.nextSeq = 1;
    this.lastLocalFireAt = Number.NEGATIVE_INFINITY;
    this.consecutiveTimeouts = 0;
    this.rejectCount = 0;
    this.timeoutCount = 0;
  }

  /** Σ 未確認預測子彈的押注；displayChips = 權威籌碼 − 這個值。 */
  pendingBets(): number {
    let sum = 0;
    for (const p of this.active) if (!p.bound) sum += p.bet;
    return sum;
  }

  /** 本地冷卻到期的時間：在這之前預檢一定不會通過（扳機用它決定何時再試）。 */
  readyAt(): number {
    return this.lastLocalFireAt + FIRE_SPACING_MS;
  }

  /** 本地預檢（netcode §6 第 1 步）；通過回傳 0，否則回傳 RejectReason。 */
  precheck(i: PrecheckInput): number {
    if (!isPlayingPhase(i.phase)) return RejectReason.NotPlaying;
    if (!BETS.includes(i.bet)) return RejectReason.InvalidBet;
    if (!angleValid(i.seat, i.angle)) return RejectReason.InvalidAngle;
    if (i.now - this.lastLocalFireAt < FIRE_SPACING_MS) return RejectReason.RateLimited;
    if (i.displayChips < i.bet) return RejectReason.InsufficientChips;
    return 0;
  }

  /** 建立預測子彈並配發 client_seq。lEstMs ≈ rtt/2 + 25 + D × 50。 */
  create(
    now: number,
    seat: number,
    angle: number,
    bet: number,
    pressRenderTick: number,
    lEstMs: number,
  ): Prediction {
    const p: Prediction = {
      clientSeq: this.nextSeq++,
      seat,
      angle,
      bet,
      pressedAt: now,
      pressRenderTick,
      lEstMs,
      bound: false,
      bulletId: 0,
      fireTick: 0,
      lMs: lEstMs,
      bindTau: 0,
      bindOffset: 0,
      convergeEnd: CONVERGE_MS,
    };
    this.active.push(p);
    this.lastLocalFireAt = now;
    this.remember({
      clientSeq: p.clientSeq,
      bet,
      status: 'pending',
      bulletId: 0,
      reason: 0,
      pressedAt: now,
    });
    return p;
  }

  /** 收到 BulletFired{seat = 我, client_seq}：綁定 bullet_id 與真正的 fire_tick。 */
  bind(clientSeq: number, bulletId: number, fireTick: number, now: number): boolean {
    const p = this.find(clientSeq);
    if (p === undefined || p.bound) return false;
    const tau = now - p.pressedAt;
    const visual = this.visualAge(p, now);
    p.bound = true;
    p.bulletId = bulletId;
    p.fireTick = fireTick;
    p.lMs = (fireTick - p.pressRenderTick) * TICK_MS;
    p.bindTau = tau;
    p.bindOffset = visual - (tau - p.lMs) / TICK_MS;
    p.convergeEnd = Math.max(CONVERGE_MS, tau + BIND_BLEND_MS, p.lMs + TICK_MS);
    this.consecutiveTimeouts = 0;
    this.outcome(clientSeq, 'bound', bulletId, 0);
    return true;
  }

  /** 收到 FireRejected：移除預測子彈並回傳它（播熄火特效用）。 */
  reject(clientSeq: number, reason: number, now: number): Prediction | null {
    const i = this.active.findIndex((p) => p.clientSeq === clientSeq);
    const p = this.active[i];
    this.outcome(clientSeq, 'rejected', 0, reason);
    if (p === undefined) return null;
    this.active.splice(i, 1);
    this.rejectCount++;
    // 依原因修正本地認知：冷卻被拒 → 從現在重新計時。籌碼由權威狀態重算，不必特別處理。
    if (reason === RejectReason.RateLimited) this.lastLocalFireAt = now;
    return p;
  }

  /** 每畫面呼叫：逾時回滾、收斂完成的移出。回傳本次逾時的數量。 */
  update(now: number): number {
    let timedOut = 0;
    let w = 0;
    const list = this.active;
    for (const p of list) {
      const tau = now - p.pressedAt;
      if (!p.bound && tau >= ACK_TIMEOUT_MS) {
        timedOut++;
        this.outcome(p.clientSeq, 'timeout', 0, 0);
        continue;
      }
      if (p.bound && tau >= p.convergeEnd) continue;
      list[w++] = p;
    }
    list.length = w;
    if (timedOut > 0) {
      this.timeoutCount += timedOut;
      this.consecutiveTimeouts += timedOut;
    }
    return timedOut;
  }

  /** 視覺年齡（tick），netcode §6 的時間扭曲收斂。 */
  visualAge(p: Prediction, now: number): number {
    const tau = now - p.pressedAt;
    if (!p.bound) {
      const a =
        tau < CONVERGE_MS
          ? (tau * (CONVERGE_MS - p.lEstMs)) / CONVERGE_MS / TICK_MS
          : (tau - p.lEstMs) / TICK_MS;
      return Math.max(0, a);
    }
    const auth = (tau - p.lMs) / TICK_MS;
    const span = p.convergeEnd - p.bindTau;
    const k = span > 0 ? Math.max(0, 1 - (tau - p.bindTau) / span) : 0;
    return Math.max(0, auth + p.bindOffset * k);
  }

  /** 已綁定且仍在收斂中的子彈的視覺年齡；不在收斂期回傳 NaN（照權威時間軸畫）。 */
  ageForBullet(bulletId: number, now: number): number {
    for (const p of this.active) {
      if (p.bound && p.bulletId === bulletId) return this.visualAge(p, now);
    }
    return Number.NaN;
  }

  /**
   * 以快照取代狀態後對齊預測（netcode §6「重連後」）：已處理的看快照裡有沒有對應子彈；
   * reconnect 時未處理的全部回滾；client_seq 接續 max(本地下一號, last_client_seq + 1)，只往上調。
   * 非重連（去同步修復）時連線仍在，未處理的可能還在路上，保留不動。
   */
  onSnapshot(
    seat: number,
    lastClientSeq: number,
    bullets: readonly { id: number; seat: number; clientSeq: number; fireTick: number }[],
    now: number,
    reconnect: boolean,
  ): void {
    const keep: Prediction[] = [];
    for (const p of this.active) {
      if (p.clientSeq <= lastClientSeq) {
        const b = bullets.find((x) => x.seat === seat && x.clientSeq === p.clientSeq);
        if (b === undefined) {
          if (!p.bound) this.outcome(p.clientSeq, 'dropped', 0, 0);
          continue;
        }
        keep.push(p);
        if (!p.bound) this.bind(p.clientSeq, b.id, b.fireTick, now);
      } else if (reconnect) {
        this.outcome(p.clientSeq, 'dropped', 0, 0);
      } else {
        keep.push(p);
      }
    }
    this.active.length = 0;
    for (const p of keep) this.active.push(p);
    // 序號只往上調、不倒退（lessons L-003）：快照的 last_client_seq 可能還沒算到仍在路上的開火，
    // 倒回去重用序號會被伺服器判為過期。重新整理頁面後本地從 1 起算，這裡才會被拉上來。
    if (this.nextSeq <= lastClientSeq) this.nextSeq = lastClientSeq + 1;
    if (reconnect) this.consecutiveTimeouts = 0;
  }

  private find(clientSeq: number): Prediction | undefined {
    for (const p of this.active) if (p.clientSeq === clientSeq) return p;
    return undefined;
  }

  private remember(o: PredictionOutcome): void {
    this.history.push(o);
    if (this.history.length > HISTORY) this.history.shift();
  }

  /** 更新最近一筆同序號的紀錄（重連後序號可能重用，所以從新到舊找）。 */
  private outcome(
    clientSeq: number,
    status: PredictionStatus,
    bulletId: number,
    reason: number,
  ): void {
    for (let i = this.history.length - 1; i >= 0; i--) {
      const o = this.history[i];
      if (o?.clientSeq === clientSeq) {
        o.status = status;
        o.bulletId = bulletId;
        o.reason = reason;
        return;
      }
    }
  }
}
