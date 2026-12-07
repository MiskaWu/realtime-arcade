// 本局收到的事件紀錄，供「我要驗牌」一級（game-rules §12）逐項對照。
// 斷線期間沒收到的 tick 不在紀錄中；驗牌時明列涵蓋範圍，不假裝驗過。
import { NUM_KINDS, ROUND_TICKS } from '../shared/rules';

export interface HitRecord {
  readonly tick: number;
  readonly bulletId: number;
  readonly targetId: number;
  /** 目標種類；紀錄裡找不到該目標時為 0。 */
  readonly kind: number;
  /** 開火者；找不到該子彈時為 −1。 */
  readonly seat: number;
  readonly bet: number;
  readonly killed: boolean;
  readonly fake: boolean;
  readonly payout: number;
}

export interface SpawnRecord {
  readonly targetId: number;
  readonly tick: number;
  readonly kind: number;
  readonly pathId: number;
}

export interface NewsRecord {
  readonly tick: number;
  readonly news: number;
  readonly kind: number;
  readonly magnitude: number;
}

export class RoundLog {
  /** prices[t × 5 + k]；havePrice[t] = 1 表示收到過 tick t 的行情。 */
  readonly prices = new Uint32Array((ROUND_TICKS + 1) * NUM_KINDS);
  readonly havePrice = new Uint8Array(ROUND_TICKS + 1);
  /** 收到過 Frame 的 tick（事件完整）；快照只補行情與目標種類，不算事件完整。 */
  readonly haveEvents = new Uint8Array(ROUND_TICKS + 1);
  readonly spawns: SpawnRecord[] = [];
  readonly hits: HitRecord[] = [];
  readonly news: NewsRecord[] = [];
  /** target_id → kind（來自 Spawned 與快照）。 */
  readonly targetKinds = new Map<number, number>();
  /** bullet_id → [seat, bet]（來自 BulletFired 與快照）。 */
  readonly bulletInfo = new Map<number, readonly [number, number]>();

  recordPrices(tick: number, prices: readonly number[]): void {
    if (tick < 0 || tick > ROUND_TICKS) return;
    for (let k = 0; k < NUM_KINDS; k++) this.prices[tick * NUM_KINDS + k] = prices[k] ?? 0;
    this.havePrice[tick] = 1;
  }

  countReceived(arr: Uint8Array): number {
    let n = 0;
    for (const v of arr) n += v;
    return n;
  }

  clear(): void {
    this.prices.fill(0);
    this.havePrice.fill(0);
    this.haveEvents.fill(0);
    this.spawns.length = 0;
    this.hits.length = 0;
    this.news.length = 0;
    this.targetKinds.clear();
    this.bulletInfo.clear();
  }
}
