// 領域訊息：net 把 proto 轉成這些純物件後交給 state／app（docs/frontend.md §1、§3）。
// proto 型別不得離開 net；這裡的欄位一律是 number／string／Uint8Array，uint64 已檢查 ≤ 2^53。

export interface BulletFiredEvent {
  readonly type: 'bulletFired';
  readonly bulletId: number;
  readonly seat: number;
  readonly clientSeq: number;
  readonly angle: number;
  readonly bet: number;
  readonly fireTick: number;
}

export interface SpawnedEvent {
  readonly type: 'spawned';
  readonly targetId: number;
  readonly kind: number;
  readonly pathId: number;
  readonly spawnTick: number;
}

export interface HitEvent {
  readonly type: 'hit';
  readonly bulletId: number;
  readonly targetId: number;
  /** 命中點（1/256 px），僅供特效。 */
  readonly x: number;
  readonly y: number;
  readonly killed: boolean;
  readonly payout: number;
  readonly fake: boolean;
}

export interface BulletExpiredEvent {
  readonly type: 'bulletExpired';
  readonly bulletId: number;
}

export interface MarketNewsEvent {
  readonly type: 'marketNews';
  readonly news: number;
  readonly kind: number;
  readonly magnitudeBp: number;
  readonly rampTicks: number;
}

export interface PhaseChangedEvent {
  readonly type: 'phaseChanged';
  readonly phase: number;
}

/** 連線狀態變更；不屬於模擬狀態，不進雜湊。 */
export interface PlayerPresenceEvent {
  readonly type: 'playerPresence';
  readonly seat: number;
  readonly connected: boolean;
  readonly isBot: boolean;
}

export type GameEvent =
  | BulletFiredEvent
  | SpawnedEvent
  | HitEvent
  | BulletExpiredEvent
  | MarketNewsEvent
  | PhaseChangedEvent
  | PlayerPresenceEvent;

export interface FrameMsg {
  readonly tick: number;
  readonly events: readonly GameEvent[];
  readonly prices: readonly number[];
}

export interface PlayerSnap {
  readonly seat: number;
  readonly displayName: string;
  readonly isBot: boolean;
  readonly connected: boolean;
  readonly chips: number;
  readonly wagered: number;
  readonly paidOut: number;
  readonly inventory: readonly number[];
  readonly lastClientSeq: number;
  readonly nextFireTick: number;
}

export interface TargetSnap {
  readonly id: number;
  readonly kind: number;
  readonly pathId: number;
  readonly spawnTick: number;
}

export interface BulletSnap {
  readonly id: number;
  readonly seat: number;
  readonly bet: number;
  readonly angle: number;
  readonly fireTick: number;
  readonly clientSeq: number;
}

export interface SnapshotMsg {
  readonly tick: number;
  readonly phase: number;
  readonly players: readonly PlayerSnap[];
  readonly targets: readonly TargetSnap[];
  readonly bullets: readonly BulletSnap[];
  readonly prices: readonly number[];
  readonly nextTargetId: number;
  readonly nextBulletId: number;
  /** 16 位十六進位（小寫）。 */
  readonly stateHash: string;
}

export interface WelcomeMsg {
  readonly protocolVersion: number;
  readonly rulesVersion: number;
  readonly roomId: string;
  readonly matchId: string;
  readonly seat: number;
  readonly seedCommit: Uint8Array;
  readonly tickRateHz: number;
  readonly roundTicks: number;
  readonly bossTick: number;
  readonly serverBuild: string;
}

export interface PlayerResultMsg {
  readonly seat: number;
  readonly displayName: string;
  readonly isBot: boolean;
  readonly chips: number;
  readonly inventory: readonly number[];
  readonly inventoryValue: number;
  readonly score: number;
  readonly rank: number;
}

export interface RoundResultMsg {
  readonly matchId: string;
  readonly seed: Uint8Array;
  readonly results: readonly PlayerResultMsg[];
  readonly finalPrices: readonly number[];
  /** 16 位十六進位（小寫）。 */
  readonly finalStateHash: string;
  readonly totalWagered: number;
  readonly totalPaidOut: number;
}

export interface FireRejectedMsg {
  readonly clientSeq: number;
  readonly reason: number;
}

export interface PongMsg {
  readonly clientTimeMs: number;
  readonly serverTick: number;
  readonly tickElapsedMs: number;
}

export interface ErrorMsg {
  readonly code: number;
  readonly message: string;
}

export type ServerMsg =
  | { readonly type: 'welcome'; readonly welcome: WelcomeMsg }
  | { readonly type: 'frame'; readonly frame: FrameMsg }
  | { readonly type: 'snapshot'; readonly snapshot: SnapshotMsg }
  | { readonly type: 'fireRejected'; readonly rejected: FireRejectedMsg }
  | { readonly type: 'pong'; readonly pong: PongMsg }
  | { readonly type: 'roundResult'; readonly result: RoundResultMsg }
  | { readonly type: 'error'; readonly error: ErrorMsg };
