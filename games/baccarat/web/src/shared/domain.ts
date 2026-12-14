// 領域型別：net 把 proto 轉成這裡的純物件，其他層只認得這些（proto 型別不離開 net）。
import type { Area, Side } from './rules';

/** 牌桌狀態（table.md §2）。 */
export type Phase = 'open' | 'closing' | 'dealing' | 'settling' | 'result' | 'void' | 'paused';

export type PauseReason = 'draining' | 'maintenance' | 'internal' | 'no-players' | 'unknown';

export type RejectReason =
  | 'late'
  | 'round-void'
  | 'table-paused'
  | 'bad-area'
  | 'bad-amount'
  | 'over-limit'
  | 'insufficient'
  | 'conflict'
  | 'round-mismatch'
  | 'too-many'
  | 'busy'
  | 'unknown';

export interface BetSnap {
  readonly id: string;
  readonly area: Area;
  readonly amount: number;
  readonly state: 'pending' | 'accepted';
}

export interface DealtCard {
  readonly card: number;
  readonly side: Side;
  /** 翻牌時刻（伺服器 Unix 毫秒）。 */
  readonly revealAtMs: number;
}

export interface Dealt {
  readonly roundId: string;
  /** 依翻牌順序。 */
  readonly cards: readonly DealtCard[];
  readonly winner: Area;
  /** 伺服器公布的最終點數（驗算時對照）。 */
  readonly playerPoints: number;
  readonly bankerPoints: number;
}

export interface BetReturn {
  /** 注單編號（十六進位）。 */
  readonly betId: string;
  readonly area: Area;
  readonly amount: number;
  /** 拿回的積分（含本金）。 */
  readonly returned: number;
}

export interface MyResult {
  readonly roundId: string;
  readonly returns: readonly BetReturn[];
  readonly balance: number;
  readonly voided: boolean;
  /** 公開的種子（十六進位，32 位元組）。 */
  readonly seed: string;
}

export interface AreaTotal {
  readonly amount: number;
  readonly players: number;
}

export type Totals = Readonly<Record<Area, AreaTotal>>;

export interface SnapshotMsg {
  readonly type: 'snapshot';
  readonly serverTimeMs: number;
  readonly phase: Phase;
  readonly roundId: string;
  /** 本局的承諾 sha256(seed)（十六進位）；停桌時是空字串。 */
  readonly seedCommit: string;
  readonly closesAtMs: number;
  readonly resultUntilMs: number;
  readonly myBets: readonly BetSnap[];
  readonly dealt: Dealt | null;
  readonly lastResult: MyResult | null;
  readonly totals: Totals;
  readonly history: readonly Area[];
  readonly balance: number;
  readonly pauseReason: PauseReason;
}

export type ServerMsg =
  | SnapshotMsg
  | {
      readonly type: 'opened';
      readonly roundId: string;
      /** 收注之前的承諾 sha256(seed)（十六進位）。 */
      readonly seedCommit: string;
      readonly closesAtMs: number;
    }
  | {
      readonly type: 'accepted';
      readonly roundId: string;
      readonly bet: BetSnap;
      readonly balance: number;
    }
  | {
      readonly type: 'rejected';
      readonly roundId: string;
      readonly betId: string;
      readonly reason: RejectReason;
    }
  | { readonly type: 'totals'; readonly roundId: string; readonly totals: Totals }
  | { readonly type: 'closed'; readonly roundId: string }
  | { readonly type: 'dealt'; readonly dealt: Dealt }
  | {
      readonly type: 'result';
      readonly roundId: string;
      /** 公開的種子（十六進位）。 */
      readonly seed: string;
      readonly winner: Area;
      readonly resultUntilMs: number;
    }
  | { readonly type: 'my-result'; readonly result: MyResult }
  | { readonly type: 'voided'; readonly roundId: string; readonly seed: string }
  | { readonly type: 'paused'; readonly reason: PauseReason }
  | { readonly type: 'pong'; readonly clientTimeMs: number; readonly serverTimeMs: number }
  | { readonly type: 'error'; readonly code: number };

/** 用戶端送出的一注。 */
export interface OutgoingBet {
  readonly roundId: string;
  /** 32 個十六進位字元（128 位元亂數）。 */
  readonly id: string;
  readonly area: Area;
  readonly amount: number;
}
