// 前端各層共用的型別。積分一律是整數。

/** 一筆贏分。 */
export interface Win {
  /** 線號，1 起；路數與 scatter 的贏分是 0。 */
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
  /** 這一局用的玩家種子；必須是那個種子期的（game-rules §2.3）。 */
  readonly clientSeed: string;
  /** 種子期內的序號，從 0 起連續。 */
  readonly nonce: number;
  readonly stops: readonly number[];
  /** 盤面的符號 id：第 1 輪由上到下，再第 2 輪… */
  readonly window: readonly string[];
  /** 基本局的贏分；有 scatter 時另含它那一筆。 */
  readonly wins: readonly Win[];
  /** 基本局加全部免費遊戲。 */
  readonly totalWin: number;
  readonly balanceBefore: number;
  readonly balanceAfter: number;
  /** 免費遊戲的每一轉，照轉次；沒有免費遊戲時是空的（game-rules §9.1）。 */
  readonly freeSpins: readonly FreeSpin[];
}

/** 一個停好的盤面：基本局或免費遊戲的一轉。 */
export interface Board {
  readonly stops: readonly number[];
  /** 盤面的符號 id：第 1 輪由上到下，再第 2 輪… */
  readonly window: readonly string[];
  readonly wins: readonly Win[];
}

/** 免費遊戲的一轉。 */
export interface FreeSpin extends Board {
  /** 轉次，1 起。 */
  readonly index: number;
}

/** 已啟用的種子期。version 是版本組合（雜湊加 rules_version）。 */
export interface ActiveSeed {
  readonly commit: string;
  readonly clientSeed: string;
  readonly version: string;
  /** 這一期下一局的序號，也就是已經結算的局數。 */
  readonly nextNonce: number;
}

/** 待啟用的種子。 */
export interface PendingSeed {
  readonly commit: string;
  readonly version: string;
}

export type RejectCode =
  | 'invalid'
  /** 局號已經用過（例如舊分頁重送已經修剪的局號）：這次沒有扣注，不代表那一局沒有成立。 */
  | 'conflict'
  | 'unavailable-title'
  | 'seed'
  | 'version'
  | 'unseen'
  | 'insufficient'
  | 'busy';

/**
 * 換種子紀錄（game-rules §2.1）：最後一次送出的 ActivateSeed。存在 localStorage，重新整理後仍在；
 * §2.2 第 1.1 步與 §2.3 第 3 點的核對都以它為準。
 */
export interface SeedRecord {
  /** 期望啟用的待啟用承諾。 */
  readonly commit: string;
  readonly clientSeed: string;
  /** 那個待啟用種子的版本組合。 */
  readonly version: string;
  /** 送出前的已啟用承諾；第一次進入是 null。 */
  readonly before: string | null;
  readonly done: boolean;
}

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

/** 一款的一個符號。 */
export interface SymbolInfo {
  readonly id: string;
  readonly code: string;
  readonly name: string;
  readonly kind: 'normal' | 'wild' | 'scatter';
  /** 3、4、5 連（scatter 是 3、4、5 個）的線注倍數；沒有賠付是 0。 */
  readonly pays: readonly [number, number, number];
}

/** 判獎方式：固定線（每條線在各輪取哪一列，0 = 上）或路數。 */
export type Evaluation =
  | { readonly kind: 'lines'; readonly lines: readonly (readonly number[])[] }
  | { readonly kind: 'ways' };

/** 一款的呈現資料（shared/titles/<id>.ts）。 */
export interface TitleView {
  readonly id: string;
  readonly name: string;
  readonly reels: number;
  readonly rows: number;
  readonly symbols: readonly SymbolInfo[];
  readonly evaluation: Evaluation;
  /** rtp96 的輪帶（符號代碼，以空白分隔）。 */
  readonly strips: readonly string[];
  /** 說明頁的玩法段落。 */
  readonly rules: string;
  /** 免費遊戲：3、4、5 個 scatter 各送幾轉、贏分乘幾倍、轉動時用的輪帶；沒有免費遊戲是 null。 */
  readonly freeGames: {
    readonly awards: readonly number[];
    readonly multiplier: number;
    readonly strips: readonly string[];
  } | null;
}
