// 前端各層共用的型別。積分一律是整數。

/** 一條中獎線。 */
export interface Win {
  /** 線號，1 起；路數的贏分是 0。 */
  readonly line: number;
  readonly symbol: string;
  readonly count: number;
  /** 線注倍數（路數已乘上路數）；贏分 = 倍數 × 線注。 */
  readonly multiplier: number;
  readonly amount: number;
}

/** 追加流程的一轉（game-rules §9）。鎖定重轉只有面額，停點、盤面與贏分是空的（§9.2）。 */
export interface SubRound {
  /** 轉次，1 起。 */
  readonly index: number;
  readonly stops: readonly number[];
  readonly window: readonly string[];
  readonly wins: readonly Win[];
  /** 這一轉結束時每格的面額（線注倍數），與盤面對齊、空格 0。 */
  readonly values: readonly number[];
}

/** 伺服器結算好的一局（game-rules §9 的局紀錄）；驗算要的欄位都在這裡。 */
export interface Round {
  readonly roundId: string;
  readonly titleId: string;
  /** 這一局種子期的版本：id（例如 rtp96）、版本雜湊（64 個十六進位字元）與 rules_version。 */
  readonly versionId: string;
  readonly versionHash: string;
  readonly rulesVersion: number;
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
  readonly wins: readonly Win[];
  readonly totalWin: number;
  readonly balanceBefore: number;
  readonly balanceAfter: number;
  /** 伺服器時間（Unix 毫秒）。 */
  readonly timeMs: number;
  /** 鎖定重轉觸發時每格的面額（線注倍數），與盤面對齊、空格 0；沒有觸發是空的（§9.2）。 */
  readonly values: readonly number[];
  /** 追加流程的每一轉，照轉次；沒有是空的。 */
  readonly subs: readonly SubRound[];
  /** 跨局收集條；沒有收集條的款式沒有這個欄位（§9.4）。 */
  readonly meter?: RoundMeter;
}

/** 收集條的一個狀態（game-rules §9.4）：格數、存量（積分）與最後一局的局號（還沒玩過是空字串）。 */
export interface MeterState {
  readonly cells: number;
  readonly banked: number;
  readonly lastRoundId: string;
}

/** 一局的收集條：局前、局後、盤面上收集符號的格數，與滿格時付出的積分（含在 totalWin；沒滿是 0）。 */
export interface RoundMeter {
  readonly before: MeterState;
  readonly after: MeterState;
  readonly drops: number;
  readonly paid: number;
}

/** 收集條的參數（title.yaml 的 meter，engine.md §5.8）：收集符號、滿幾格付出、每顆存幾倍線注。 */
export interface MeterParams {
  readonly kind: 'meter';
  readonly symbol: string;
  readonly cells: number;
  readonly value: number;
}

/** 紀錄頁的一列（HistoryPage）。 */
export interface HistoryEntry {
  readonly round: Round;
  readonly acked: boolean;
  /** 所屬種子期已結束時揭露的 server_seed（64 個十六進位字元）；還在用是空字串。 */
  readonly serverSeed: string;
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
  /** 伺服器暫時忙碌（UNAVAILABLE）。 */
  | 'busy'
  /** 限流（RATE_LIMITED）：照附帶的時間再試。 */
  | 'limited';

/**
 * 換種子紀錄的狀態（game-rules §2.1），也就是這次送出怎麼結束：進行中；已啟用（伺服器啟用了期望的承諾，
 * 玩家種子對不對另外核對）；伺服器另開了一期（第一次進場的請求還沒有結果就帶回另一期，§2.2 第 1.1 步）；
 * 已結束（其他沒有啟用就結束的情況：沒有待啟用、待啟用被換掉、版本變了，或送出前已經有一期、伺服器帶回
 * 別處啟用的另一期，§2.2 第 1.1 步第三項）。已啟用與伺服器另開了一期結束時伺服器有這個玩家的種子期；
 * 「結束時伺服器沒有種子期」只對送出前沒有種子期的已結束紀錄成立。
 */
export type SeedRecordState = 'sent' | 'activated' | 'diverted' | 'closed';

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
  readonly state: SeedRecordState;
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
      /** 生效版本的版本組合與 id。 */
      readonly version: string;
      readonly versionId: string;
      readonly active: ActiveSeed | null;
      readonly pending: PendingSeed | null;
      readonly unacked: Round | null;
      /** 目前的收集條；沒有收集條的款式是 null（game-rules §12.7：重新整理、重連後從這裡恢復）。 */
      readonly meter: MeterState | null;
    }
  | {
      readonly type: 'seedActivated';
      readonly active: ActiveSeed | null;
      readonly pending: PendingSeed | null;
      /** 上一期揭露的 server_seed；沒有上一期是空字串。 */
      readonly revealed: string;
    }
  | { readonly type: 'spinResult'; readonly round: Round }
  | { readonly type: 'historyPage'; readonly entries: readonly HistoryEntry[] }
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
  /** 讀最近幾局（1–50，game-rules §16）。 */
  | { readonly type: 'history'; readonly limit: number }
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

/**
 * 判獎方式（engine.md §5.3、§5.4）：固定線（每條線在各輪取哪一列，0 = 上）或路數。
 * minCount 與 units 是機制參數，進版本雜湊的標準文字（engine.md §3.6）。
 */
export type Evaluation =
  | {
      readonly kind: 'lines';
      readonly minCount: number;
      readonly lines: readonly (readonly number[])[];
    }
  | { readonly kind: 'ways'; readonly minCount: number; readonly units: number };

/** 一個 RTP 版本：id、理論 RTP（既約分數）與輪帶（符號代碼，以空白分隔）。驗算時依版本雜湊找回它。 */
export interface VersionData {
  readonly id: string;
  readonly rtp: string;
  readonly strips: readonly string[];
}

/** 鎖定重轉的參數（title.yaml 的 hold-respin，engine.md §5.6）；面額與滿盤獎是總押注的倍數。 */
export interface HoldRespin {
  readonly kind: 'hold-respin';
  readonly symbol: string;
  readonly trigger: number;
  readonly respins: number;
  /** 每個空格每一轉出新晶簇的機率，例如 "1/12"。 */
  readonly odds: string;
  readonly values: readonly number[];
  readonly full: number;
}

/** 連消的參數（title.yaml 的 cascade，engine.md §5.7）：第 k 次掉落乘 ladder[min(k, 長度 − 1)]，最多掉 maxDrops 次。 */
export interface Cascade {
  readonly kind: 'cascade';
  readonly ladder: readonly number[];
  readonly maxDrops: number;
}

/** 追加流程：每一種一個 kind，聯集多一個成員就是多一種；畫面依 kind 從註冊表取播放（ui/feature.ts）。 */
export type Feature = HoldRespin | Cascade | MeterParams;

/**
 * 慶祝的分級（game-rules §12.3）：大獎、巨獎、頂級的門檻是總押注的倍數，各款依自己的贏分分布定；演出用，不影響機率與結算。
 * cutin 是主題角色從哪一級起出現；沒有角色的款式不寫。
 */
export interface FxTiers {
  readonly big: number;
  readonly mega: number;
  readonly top: number;
  readonly cutin?: 'mega' | 'top';
}

/** 一款的呈現資料（shared/titles/<id>.ts）。 */
export interface TitleView {
  readonly id: string;
  readonly name: string;
  readonly reels: number;
  readonly rows: number;
  readonly symbols: readonly SymbolInfo[];
  readonly evaluation: Evaluation;
  /** 轉動中畫的輪帶：預設版本（rtp96）的輪帶。 */
  readonly strips: readonly string[];
  /** 全部版本，照 title.yaml 的順序；驗算面板依局紀錄的版本雜湊取用（game-rules §9 第 3 步）。 */
  readonly versions: readonly VersionData[];
  /** 說明頁的玩法段落。 */
  readonly rules: string;
  /** 追加流程；沒有的款式不寫。 */
  readonly feature?: Feature;
  /** 慶祝的門檻與主題角色（§12.3）。 */
  readonly fx: FxTiers;
}

/** 訪客登入失敗的原因：沒有網路、太頻繁、伺服器的問題；空字串是沒有失敗。登入會自己重試（#85 U2）。 */
export type LoginError = '' | 'network' | 'limited' | 'server';
