// 前端各層共用的型別。積分一律是整數。

/** 一條中獎線。 */
export interface Win {
  /** 線號，1 起。 */
  readonly line: number;
  readonly symbol: string;
  readonly count: number;
  readonly amount: number;
}

/** 伺服器結算好的一局。 */
export interface Round {
  readonly roundId: string;
  readonly lineBet: number;
  readonly totalBet: number;
  /** 這一局所屬種子期的承諾。 */
  readonly commit: string;
  readonly stops: readonly number[];
  /** 盤面的符號 id：第 1 輪由上到下，再第 2 輪… */
  readonly window: readonly string[];
  readonly wins: readonly Win[];
  readonly totalWin: number;
  readonly balanceBefore: number;
  readonly balanceAfter: number;
}

/** 已啟用的種子期。version 是版本組合（雜湊加 rules_version）。 */
export interface ActiveSeed {
  readonly commit: string;
  readonly clientSeed: string;
  readonly version: string;
}

/** 待啟用的種子。 */
export interface PendingSeed {
  readonly commit: string;
  readonly version: string;
}

export type RejectCode =
  'invalid' | 'unavailable-title' | 'seed' | 'version' | 'unseen' | 'insufficient' | 'busy';

/** 伺服器送來的訊息。 */
export type ServerMsg =
  | {
      readonly type: 'welcome';
      readonly balance: number;
      readonly lineBets: readonly number[];
      readonly betUnits: number;
      /** 理論 RTP，既約分數，例如 "24/25"。 */
      readonly rtp: string;
      readonly version: string;
      readonly active: ActiveSeed | null;
      readonly pending: PendingSeed | null;
      readonly unacked: Round | null;
    }
  | { readonly type: 'seedActivated'; readonly active: ActiveSeed | null }
  | { readonly type: 'spinResult'; readonly round: Round }
  | {
      readonly type: 'rejected';
      /** 不是 Spin 造成的是空字串。 */
      readonly roundId: string;
      readonly code: RejectCode;
      readonly retryAfterMs: number;
      readonly balance: number;
      readonly unseen: Round | null;
    }
  | { readonly type: 'versionChanged' }
  | { readonly type: 'pong' };

/** 送給伺服器的訊息。 */
export type ClientMsg =
  | { readonly type: 'hello'; readonly token: string; readonly presented: string }
  | {
      readonly type: 'spin';
      readonly roundId: string;
      readonly lineBet: number;
      readonly commit: string;
    }
  | { readonly type: 'ack'; readonly roundId: string }
  | { readonly type: 'activate'; readonly clientSeed: string; readonly commit: string }
  | { readonly type: 'ping' };
