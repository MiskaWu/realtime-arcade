// 一個方向的排程：算每則訊息何時送達（README「模型」）。純函式與小狀態，時間與亂數都由呼叫端傳入。
import type { NetProfile } from './profiles';

/** Linux 的最小重傳逾時（TCP_RTO_MIN = HZ/5 = 200 ms）。RFC 6298 §2.4 建議 1 秒，實務上 Linux 用 200 ms。 */
export const MIN_RTO_MS = 200;
/**
 * 條件沒設 maxRetries 時，一則訊息最多連續重傳幾次；再多就當作送到（3% 掉包下連掉 8 次的機率約 6.6e-13）。
 * 掉包率高時這個上限真的會碰到：重傳逾時 200 ms 加倍 8 次，一則訊息要多等 51 秒（L-1002）。
 */
export const MAX_RETRIES = 8;

const retries = (p: NetProfile): number => p.maxRetries ?? MAX_RETRIES;

/** 可重現的 [0, 1) 均勻亂數（mulberry32）。 */
export function mulberry32(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/**
 * 重傳逾時：RFC 6298 §2 的 RTO = SRTT + 4·RTTVAR。往返在 延遲 ± 抖動 均勻分布時，平均絕對偏差 RTTVAR ≈ 抖動/2，
 * 所以 4·RTTVAR ≈ 2·抖動；再套 Linux 的 200 ms 下限。
 */
export function retransmitTimeout(p: NetProfile): number {
  return Math.max(MIN_RTO_MS, p.latencyMs + 2 * p.jitterMs);
}

/** 單程延遲：延遲/2 ± 抖動/2（u 是 [0, 1) 均勻亂數）。 */
export function oneWayDelay(p: NetProfile, u: number): number {
  return Math.max(0, p.latencyMs / 2 + (u - 0.5) * p.jitterMs);
}

/** 掉包造成的額外延遲：每掉一次多等一個重傳逾時，連續掉包時逾時加倍（RFC 6298 §5.5）。 */
export function retransmitPenalty(p: NetProfile, rand: () => number): number {
  if (p.loss <= 0) return 0;
  let extra = 0;
  let rto = retransmitTimeout(p);
  for (let i = 0; i < retries(p) && rand() < p.loss; i++) {
    extra += rto;
    rto *= 2;
  }
  return extra;
}

/**
 * 條件不變時，一則訊息單程最多等多久：延遲/2 + 抖動/2 + 重傳逾時 × (2^最多重傳次數 − 1)。
 * 被前一則擋住（保序）也不會超過：前一則最晚在它自己送出後這麼久送到，而它不會比前一則早送出。
 * 測試要先用它算出網路最多讓測試等多久，確定撐得進測試的時間上限；掉包率高時要配 maxRetries（L-1002）。
 */
export function maxOneWayMs(p: NetProfile): number {
  const penalty = p.loss > 0 ? retransmitTimeout(p) * (2 ** retries(p) - 1) : 0;
  return p.latencyMs / 2 + p.jitterMs / 2 + penalty;
}

/**
 * 一個方向（例如瀏覽器 → 伺服器）。送達時刻 = 送出時刻 + 單程延遲 + 重傳延遲，且不早於上一則的送達時刻：
 * WebSocket 跑在 TCP 上，後送的訊息會被前面掉包重傳的那則擋住（隊頭阻塞），不會插隊。
 * 條件每次都重讀，測試中途切換條件時下一則就生效。
 */
export class Lane {
  private last = Number.NEGATIVE_INFINITY;
  /** 上一則訊息因掉包多等的時間（統計與測試用）。 */
  lastPenaltyMs = 0;

  constructor(
    private readonly profile: () => NetProfile,
    private readonly rand: () => number,
  ) {}

  schedule(now: number): number {
    const p = this.profile();
    const delay = oneWayDelay(p, this.rand());
    this.lastPenaltyMs = retransmitPenalty(p, this.rand);
    const at = Math.max(now + delay + this.lastPenaltyMs, this.last);
    this.last = at;
    return at;
  }
}
