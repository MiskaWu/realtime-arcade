// 一局的狀態機（docs/spec/game-rules.md §2；第一版做哪些列見 §2.4）：事件進來，算出新狀態與要做的事。
// 純函式：局號、玩家種子由呼叫端帶進來；送訊息、計時，以及把換種子紀錄與上次暫停的局存進 localStorage 由呼叫端做。
import type {
  ActiveSeed,
  ClientMsg,
  LoginError,
  MeterParams,
  MeterState,
  PendingSeed,
  Round,
  SeedRecord,
  ServerMsg,
} from '../shared/domain';
import { meterDrops, meterNext } from '../shared/meter';
import type { KnownSeed } from './verify';

export type Phase =
  | 'loading' // 還沒收到 Welcome
  | 'seeding' // 等伺服器啟用種子
  | 'idle' // 待機
  | 'waiting' // 下注已送出，轉輪在轉，還沒有結果
  | 'landing' // 有結果，等轉輪停下
  | 'halted'; // 停下來，玩家重新整理才會繼續

/** seed 一定帶著 State.warning，說明是哪一種種子警示。 */
/** closed：款式沒有在這個部署環境開放（Hello 被以 TITLE_UNAVAILABLE 關線，engine.md §3.2）。 */
export type HaltReason = 'replaced' | 'outdated' | 'closed' | 'seed' | 'reset';

/**
 * 連線狀態（game-rules §12.1 條件 2）：正常、不穩、重連中、離線。Welcome 才回正常；斷線是重連中；
 * 不穩與離線由連線模組判定（net/connection.ts，第一版的門檻見 §2.4）。只有正常可以按旋轉。
 */
export type Link = 'ok' | 'unstable' | 'reconnecting' | 'offline';

/**
 * 一局的結果哪裡和送出的請求對不上。收集條的款式多兩種（§9.4 用戶端當場核對）：meter 是這一局之內的轉移
 * （花蜜數、局後、付出、總贏分）對不上，meterChain 是同一期連續序號的局前和上一局的局後對不上。
 */
export type Mismatch =
  'lineBet' | 'commit' | 'totalBet' | 'clientSeed' | 'nonce' | 'meter' | 'meterChain';

/** Welcome 的收集條和這個瀏覽器上次看到的不同（§9.4）：只寫一句、列出兩邊，不是違規。 */
export interface MeterNote {
  readonly seen: MeterState;
  readonly now: MeterState;
}

/** 已經結算、結果卻和送出的請求對不上的局。 */
export interface Settled {
  readonly reason: 'settled';
  readonly roundId: string;
  readonly why: Mismatch;
  /** 送出的線注與結果的線注。 */
  readonly sent: number;
  readonly got: number;
  /** 這一局實際扣的總押注與贏分（照伺服器的結果記帳的就是這兩個數）。 */
  readonly charged: number;
  readonly won: number;
}

/**
 * 種子警示的原因（game-rules §2.3 第 5 點）。畫面依類別決定能不能說「積分沒有變動」：
 * - 沒有結算，這次沒有扣注：clientSeed（啟用的種子期帶的玩家種子或版本組合和送出的不同）、
 *   replaced（版本沒變卻換了待啟用的種子）、missing（伺服器沒給可以啟用的種子）、rejected（下注或換種子因種子被拒）、
 *   pendingVersion（要換種子時，待啟用種子的版本組合和生效版本的不同，§2.3 第 2.1 點）。
 * - epoch：重連後種子期或序號和這一頁先前看到的不一致；積分以伺服器為準，可能已經變動。
 * - settled：這一局已經結算，結果卻和送出的對不上；餘額是那一局結算後的值。
 * clientSeed 與 epoch 帶著伺服器說的已啟用種子期（clientSeed 沒有時是 null），畫面要並列兩邊（§2.3 第 5 點）。
 * epoch 另帶這個瀏覽器送出、還沒有結果的玩家種子（第一次進場，C-05）；這一頁已經有種子期時是 null。
 * 畫面照警示本身說話，不從這一頁的狀態推斷是哪一種（#107 審查）。
 */
export type Warning =
  | { readonly reason: 'clientSeed'; readonly server: ActiveSeed | null }
  | { readonly reason: 'epoch'; readonly server: ActiveSeed; readonly sent: string | null }
  | { readonly reason: 'replaced' | 'missing' | 'rejected' | 'pendingVersion' }
  | Settled;

type Spin = ClientMsg & { type: 'spin' };
type Activate = ClientMsg & { type: 'activate' };
type Welcome = ServerMsg & { type: 'welcome' };

/**
 * 一局怎麼呈現（§2.1「呈現」「補看」、§12.4–§12.6；畫面照它分三條，不另外推）：
 * - live：這一頁送出、玩家還沒看過結果的局，照常演出：停輪、播追加流程、照 §12.3 演中獎。
 * - replay：補看（在別的分頁或裝置、斷線期間完成）：標示「斷線期間完成的局」、不演慶祝，追加流程直接畫最後的結果（#85 U3）。
 * - resumed：接回的局（重新整理前送出、Welcome 帶回）：演出被重新整理打斷，直接顯示最後的盤面與總贏分，不重演（L-1604）。
 */
export type Playback = 'live' | 'replay' | 'resumed';

export interface State {
  readonly phase: Phase;
  readonly link: Link;
  readonly loginError: LoginError;
  /** 伺服器最後告知的餘額；呈現途中的局不算在內。 */
  readonly balance: number;
  readonly lineBets: readonly number[];
  readonly lineBet: number;
  readonly betUnits: number;
  readonly rtp: string;
  /** 已啟用的種子期。 */
  readonly seed: ActiveSeed | null;
  /** 伺服器最後說的待啟用種子；玩家換種子時啟用它。 */
  readonly pending: PendingSeed | null;
  /** 生效版本的版本組合與版本 id（Welcome 帶來）。 */
  readonly version: string;
  readonly versionId: string;
  /** 這一頁最後一次換種子時揭露的舊種子期：它的承諾與伺服器種子。 */
  readonly revealed: {
    readonly commit: string;
    readonly serverSeed: string;
    /** 那一期這個瀏覽器送出的玩家種子（驗算第 6 步拿它比，§9）；那一期是別處啟用的就是空字串，玩家種子是伺服器說的。 */
    readonly clientSeed: string;
  } | null;
  /** waiting、seeding 送出、還沒有回應的請求；重送用同一份。 */
  readonly request: Spin | Activate | null;
  /** 同一個請求因為沒有回應已經重送幾次（確認中的重送）。 */
  readonly tries: number;
  /** 同一個請求因為伺服器忙碌或限流已經退避幾次（退避重送，和 tries 分開算，§16）。 */
  readonly backoffs: number;
  /** 下一次 timeout 是退避計時到：重送一次、改啟動重送計時，不算確認中的次數。 */
  readonly backoff: boolean;
  /** 呈現中或剛呈現完的局。 */
  readonly round: Round | null;
  /** round 怎麼呈現：照常演出、補看，還是接回的局（Playback）。 */
  readonly playback: Playback;
  /**
   * 重新整理後放回的請求的局號（resume）：Welcome 帶回這一局時，重新整理前可能正在演，所以是接回的局。
   * Welcome 說伺服器沒有它的結果（要重送）時清掉：之後拿到的結果玩家還沒看過，照常演出。沒有是空字串。
   */
  readonly restored: string;
  /** 補看期間保留的待決的局：演出結束後以同一局號重送（舊版 §2.1「補看｜演出結束」）。 */
  readonly held: Spin | null;
  /** 最後一個已呈現的局號（§2.1）；呼叫端存進 sessionStorage、放進 Hello。 */
  readonly presented: string;
  readonly notice: '' | 'unavailable' | 'failed' | 'conflict' | 'insufficient';
  readonly halt: HaltReason | null;
  /** 換種子紀錄（§2.1）；呼叫端在它改變時存進 localStorage，而且在送出這一步的訊息之前。 */
  readonly record: SeedRecord | null;
  /**
   * 這個瀏覽器送出過的玩家種子，最舊的在前，最多 SENT_LIMIT 個（§2.4「§2.3 第 1 點的強制範圍」）：每次送出新的 ActivateSeed
   * 都在同一步記進來，重送不記。呼叫端和 record 一樣在它改變時存進 localStorage（不分款式、換訪客也不清）。
   */
  readonly sent: readonly string[];
  /** 已啟用的種子期不是在這個瀏覽器啟用的（§2.3 第 3 點）：只標示，不擋。 */
  readonly foreign: boolean;
  /** halt 是 seed 時的原因。 */
  readonly warning: Warning | null;
  /** 上次暫停的那一局；呼叫端存進 localStorage，重新整理後提示，下一次旋轉就清掉。 */
  readonly flagged: Settled | null;
  /**
   * 畫面上的收集條：Welcome 帶的，或最後一局停輪那一步換成的局後，和餘額同一時間換；沒有收集條的款式是 null（game-rules §12.7）。
   * 有未確認的局時 Welcome 帶的就是它的局後，所以先照局後畫。
   */
  readonly meter: MeterState | null;
  /** 這一款的收集條參數（呼叫端照款式資料給）；沒有收集條的款式是 null，不做收集條的核對。 */
  readonly meterRule: MeterParams | null;
  /** 這個瀏覽器上次看到的收集條（呼叫端從 localStorage 讀進來，meter 改變時存回去）；沒看過是 null。 */
  readonly meterSeen: MeterState | null;
  /** Welcome 的收集條和上次看到的不同（§9.4）；下一次旋轉就清掉。 */
  readonly meterNote: MeterNote | null;
}

export type Event =
  | ServerMsg
  | { readonly type: 'down' }
  /** 連線模組判定的不穩、離線，以及不穩之後恢復。 */
  | { readonly type: 'link'; readonly status: Exclude<Link, 'reconnecting'> }
  | { readonly type: 'loginError'; readonly reason: LoginError }
  | { readonly type: 'spin' }
  | { readonly type: 'bet'; readonly lineBet: number }
  | { readonly type: 'landed' }
  /** 玩家要求換種子（待機時）；clientSeed 是玩家自己填的玩家種子，沒填就由 Fresh 產生。 */
  | { readonly type: 'reseed'; readonly clientSeed?: string }
  /** 請求送出後太久沒有回應。 */
  | { readonly type: 'timeout' }
  | { readonly type: 'halt'; readonly reason: Exclude<HaltReason, 'seed'> };

export type Effect =
  | { readonly type: 'send'; readonly msg: ClientMsg }
  /** 過多久還沒有回應就送 timeout 事件；請求有了結果就取消。 */
  | { readonly type: 'timeoutIn'; readonly ms: number }
  | { readonly type: 'reconnect' };

/** 呼叫端給的亂數。 */
export interface Fresh {
  roundId(): string;
  clientSeed(): string;
}

export const INITIAL: State = {
  phase: 'loading',
  link: 'reconnecting',
  loginError: '',
  balance: 0,
  lineBets: [],
  lineBet: 0,
  betUnits: 0,
  rtp: '',
  seed: null,
  pending: null,
  version: '',
  versionId: '',
  revealed: null,
  request: null,
  tries: 0,
  backoffs: 0,
  backoff: false,
  round: null,
  playback: 'live',
  restored: '',
  held: null,
  presented: '',
  notice: '',
  halt: null,
  record: null,
  sent: [],
  foreign: false,
  warning: null,
  flagged: null,
  meter: null,
  meterRule: null,
  meterSeen: null,
  meterNote: null,
};

/** 第 1 次重送在 3 秒後，之後每 5 秒；最多 3 次，再沒有回應就重建連線（game-rules §16）。 */
const FIRST_TIMEOUT_MS = 3000;
const NEXT_TIMEOUT_MS = 5000;
const MAX_TRIES = 3;
/** 伺服器忙碌（UNAVAILABLE）時第 1、2、3 次退避等多久；限流照附帶的時間。兩者共用次數，用完就重建連線（§16）。 */
const BACKOFF_MS = [1000, 2000, 4000] as const;
/** 限流附帶的等待夾在 1 到 60 秒（§16）：伺服器帶 0 時不連續重送三次；伺服器的限流來自換種子，最長 60 秒，再長就是錯的值。 */
const LIMITED_MS = { min: 1000, max: 60_000 } as const;
/**
 * 補看完還有待決的局要重送時，補看的局在畫面上停多久才轉下一局：玩家要看得到「斷線期間完成的局」（#85 U3、game-rules §2.4）。
 */
export const REPLAY_HOLD_MS = 1500;

export interface Next {
  readonly state: State;
  readonly effects: readonly Effect[];
}

const to = (state: State, ...effects: Effect[]): Next => ({ state, effects });
const halt = (s: State, reason: Exclude<HaltReason, 'seed'>): Next =>
  to({ ...s, phase: 'halted', request: null, halt: reason });

/**
 * 伺服器有過這個玩家的種子期，現在卻沒有：第一版是測試版重設了積分（C-02），不進種子警示（§2.4，D-2026-12-09-C-04）。
 * 每一條路（同一頁重連、換種子途中斷線而送出前已經有一期、重新整理後換種子紀錄看得出伺服器有過種子期（hadEpoch：
 * 送出前已經有一期，或紀錄是已啟用、伺服器另開了一期），以及憑證失效換了訪客；與 §2.4 的清單相同）都從這裡停下，
 * 並清掉換種子紀錄：玩家照畫面重新整理後照第一次進場啟用，不會再看到一次重設。上次暫停的局的提示一起清掉：
 * 它說「餘額已照這個結果記帳」，重設之後不成立；「不是在這個瀏覽器啟用的」標示也一起清掉，那一期已經沒了。
 * 餘額由呼叫端帶進來（Welcome 的那幾條是伺服器這次說的）。
 */
const reset = (s: State): Next =>
  halt({ ...s, seed: null, record: null, flagged: null, foreign: false }, 'reset');

/**
 * 換種子紀錄看得出伺服器有過這個玩家的種子期（§2.3 第 3 點第 4 項）：送出時已經有一期；或紀錄是已啟用、伺服器另開了一期，
 * 這兩種結束時伺服器有種子期（伺服器另開的那一期玩家在警示裡看過，重新整理後還能在那一期下注，#107 數學審查探針 3）。
 * 送出時沒有一期、紀錄是已結束的不算：那是第一次進場停下，停下的那一刻伺服器沒有種子期（#107 程式審查）。
 */
const hadEpoch = (r: SeedRecord): boolean =>
  r.state === 'activated' || r.state === 'diverted' || r.before !== null;

/** 種子警示：停用旋轉與換種子；已結算對不上的那一局記下來，重新整理後還要提示。 */
const warn = (s: State, w: Warning): Next =>
  to({
    ...s,
    phase: 'halted',
    request: null,
    halt: 'seed',
    warning: w,
    flagged: w.reason === 'settled' ? w : s.flagged,
  });

const clientSeed = (server: ActiveSeed | null): Warning => ({ reason: 'clientSeed', server });

function request(s: State, phase: 'waiting' | 'seeding', req: Spin | Activate): Next {
  return to(
    { ...s, phase, request: req, tries: 0, backoffs: 0, backoff: false },
    { type: 'send', msg: req },
    { type: 'timeoutIn', ms: FIRST_TIMEOUT_MS },
  );
}

/**
 * 伺服器回的局哪裡不是這個請求的結果；是就回傳 null。比的是線注、承諾、總押注是線注乘以單位數，
 * 以及玩家種子是這一期的、序號是這一期的下一個（§2.3 第 3 點、§4）。
 * 單局驗算只看得到局本身，被一致地改寫時照樣對得上，所以要和送出的請求與這一頁記住的種子期比。
 * s 是送出請求那時的狀態：重連的 Welcome 會更新種子期，比對要用更新之前的。
 */
function mismatch(s: State, req: Spin, r: Round): Mismatch | null {
  if (r.lineBet !== req.lineBet) return 'lineBet';
  if (r.commit !== req.commit) return 'commit';
  if (r.totalBet !== r.lineBet * s.betUnits) return 'totalBet';
  const seed = s.seed;
  if (seed?.clientSeed !== r.clientSeed) return 'clientSeed';
  if (r.nonce !== seed.nextNonce) return 'nonce';
  return s.meterRule === null ? null : meterMismatch(s, s.meterRule, r);
}

/**
 * 收集條的兩列當場核對（§9.4）：
 * 1. 這一局之內：花蜜數等於盤面上收集符號的格數，局後與付出照 engine.md §5.8 從局前、花蜜數與線注算，總贏分等於判獎贏分加付出。
 * 2. 同一期、連續序號、上一個序號的局也在這一頁呈現過：局前等於那一局的局後。同一期連續序號之間不會有別的局結算，所以沒有誤判；
 *    其他情況（換了種子期、重新整理後的第一局）不當場判，留給紀錄頁的鏈核對。
 */
function meterMismatch(s: State, p: MeterParams, r: Round): Mismatch | null {
  const m = r.meter;
  if (m === undefined) return 'meter';
  const drops = meterDrops(p, r.window);
  const next = meterNext(p, m.before, drops, r.lineBet);
  const wins = r.wins.reduce((a, w) => a + w.amount, 0);
  if (
    m.drops !== drops ||
    m.after.cells !== next.cells ||
    m.after.banked !== next.banked ||
    m.paid !== next.paid ||
    r.totalWin !== wins + m.paid
  )
    return 'meter';
  const prev = s.round?.meter;
  const chained = s.round?.commit === r.commit && s.round.nonce + 1 === r.nonce;
  if (chained && prev !== undefined) {
    if (m.before.cells !== prev.after.cells || m.before.banked !== prev.after.banked)
      return 'meterChain';
  }
  return null;
}

/** 已經結算、卻對不上：停在種子警示、不確認；餘額照那一局結算後的值，不跳回扣注前。 */
const settledMismatch = (s: State, req: Spin, r: Round, why: Mismatch): Next =>
  warn(
    { ...s, balance: r.balanceAfter },
    {
      reason: 'settled',
      roundId: r.roundId,
      why,
      sent: req.lineBet,
      got: r.lineBet,
      charged: r.totalBet,
      won: r.totalWin,
    },
  );

/** 這一局停輪之後要停多久才往下（毫秒）：只有補看完還有待決的局要重送時停 REPLAY_HOLD_MS，其他馬上往下。 */
export function holdAfterLanding(s: State): number {
  return s.playback === 'replay' && s.held !== null ? REPLAY_HOLD_MS : 0;
}

/** 呈現一局；同一期的局把下一個序號推到它之後。held 是補看完要重送的待決的局。 */
const present = (
  s: State,
  round: Round,
  playback: Playback = 'live',
  held: Spin | null = null,
): Next =>
  to({
    ...s,
    phase: 'landing',
    request: null,
    round,
    playback,
    held,
    notice: '',
    seed:
      s.seed !== null && s.seed.commit === round.commit
        ? { ...s.seed, nextNonce: Math.max(s.seed.nextNonce, round.nonce + 1) }
        : s.seed,
  });

/**
 * 重連或拒絕帶回的局：是手上請求的結果就先核對（mismatch，用 prev 的種子期），不符就停在種子警示；
 * 符合時，重新整理前送出的是接回的局（直接顯示最後的結果），同一頁的照常演出。
 * 不是（在別的分頁或裝置完成、或重新整理前沒送出的請求可比）就補看：標示出來、沒有請求可比，
 * 手上的待決的局保留，演出結束後重送（舊版 §2.2 第 2.3 步）。
 */
function presentReturned(next: State, prev: State, round: Round): Next {
  const req = prev.request?.type === 'spin' ? prev.request : null;
  if (req?.roundId !== round.roundId) return present(next, round, 'replay', req);
  const why = mismatch(prev, req, round);
  if (why !== null) return settledMismatch(next, req, round, why);
  return present(next, round, prev.restored === round.roundId ? 'resumed' : 'live');
}

const activate = (r: SeedRecord): Activate => ({
  type: 'activate',
  clientSeed: r.clientSeed,
  commit: r.commit,
});

/** 啟用的種子期帶著紀錄裡送出的玩家種子與版本組合（§2.3 第 3 點第 1 項）。 */
const matches = (a: ActiveSeed, r: SeedRecord): boolean =>
  a.clientSeed === r.clientSeed && a.version === r.version;

export function totalBet(s: State): number {
  return s.lineBet * s.betUnits;
}

/** 積分連最小的押注都不夠。 */
export function broke(s: State): boolean {
  return s.lineBets.length > 0 && s.balance < Math.min(...s.lineBets) * s.betUnits;
}

/** 能不能按旋轉（game-rules §12.1）：null 是可以，否則是第一個不成立的條件。 */
export function blocked(
  s: State,
): 'busy' | 'loading' | Exclude<Link, 'ok'> | 'insufficient' | null {
  if (s.phase === 'loading' || s.phase === 'seeding') return 'loading';
  if (s.phase !== 'idle') return 'busy';
  if (s.link !== 'ok') return s.link;
  if (s.balance < totalBet(s)) return 'insufficient';
  return null;
}

/**
 * 能不能要求換種子（§2.1「待機，沒有版本更新提示」那一列；§8 用戶端只在待機時讓玩家換）：
 * 待機、連線正常、已經有一期，也知道下一個待啟用的種子。第一版沒有版本更新提示（§2.4），所以不用另外判斷。
 */
export function canReseed(s: State): boolean {
  return s.phase === 'idle' && s.link === 'ok' && s.seed !== null && s.pending !== null;
}

/** 送出過的玩家種子最多記幾個（§2.4）：自訂種子最長 64 字，256 個約 17 KB。 */
export const SENT_LIMIT = 256;

const CLIENT_SEED = /^[0-9A-Za-z_-]{1,64}$/;

/** `client_seed` 的格式（§16）：1–64 個英數、底線、連字號。 */
export function isClientSeed(v: string): boolean {
  return CLIENT_SEED.test(v);
}

/** 自訂玩家種子少於幾個字算好猜（§2.4）。 */
export const GUESSABLE_MIN = 8;

/** 好猜的自訂玩家種子是哪一條（§2.4）；不好猜是空字串。 */
export type SeedGuess = '' | 'short' | 'digits' | 'repeat' | 'sequence';

/** 同一段 1–4 個字一直重複（最後一段可以不完整）。 */
function repeats(v: string): boolean {
  for (let p = 1; p <= 4 && p < v.length; p++) {
    let same = true;
    for (let i = p; i < v.length && same; i++) same = v[i] === v[i - p];
    if (same) return true;
  }
  return false;
}

/** 每個字元的字碼都比前一個多 1、或都少 1。 */
function consecutive(v: string): boolean {
  for (const d of [1, -1]) {
    let ok = true;
    for (let i = 1; i < v.length && ok; i++) ok = v.charCodeAt(i) - v.charCodeAt(i - 1) === d;
    if (ok) return true;
  }
  return false;
}

/**
 * 自訂玩家種子好不好猜（§2.4，擁有者 2026-12-17）：大小寫不分、依序判斷，符合任一條就是好猜。
 * 只用來在欄位下方提醒，不擋送出（不進 customSeedProblem）：伺服器猜得到就能事先針對它挑選 `server_seed`，定理 4 的前提（b）不成立。
 */
export function seedGuess(seed: string): SeedGuess {
  const v = seed.toLowerCase();
  if (v.length < GUESSABLE_MIN) return 'short';
  if (/^[0-9]+$/.test(v)) return 'digits';
  if (repeats(v)) return 'repeat';
  if (consecutive(v)) return 'sequence';
  return '';
}

/**
 * 玩家自己填的玩家種子能不能送出（§2.3 第 1 點；第一版的強制範圍見 §2.4）：format 是格式不對，
 * seen 是伺服器看過：這個瀏覽器送出過的、換種子紀錄裡的、這一頁的這一期與上一期的（別處啟用的一期也算，它的玩家種子是伺服器說的）。
 */
export function customSeedProblem(s: State, seed: string): '' | 'format' | 'seen' {
  if (!isClientSeed(seed)) return 'format';
  const seen = [...s.sent, s.record?.clientSeed, s.seed?.clientSeed, s.revealed?.clientSeed];
  return seen.includes(seed) ? 'seen' : '';
}

/** 寫一筆新的換種子紀錄，同一步把它的玩家種子記進送出過的清單（重送沿用紀錄，不經這裡）。 */
function withRecord(s: State, record: SeedRecord): State {
  const sent = s.sent.includes(record.clientSeed) ? s.sent : [...s.sent, record.clientSeed];
  return { ...s, record, sent: sent.slice(-SENT_LIMIT) };
}

/**
 * 玩家要求換種子：先做 §2.3 第 2.1 點的核對（待啟用種子的版本組合等於生效版本的），不通過就停在種子警示、不送出；
 * 通過才決定玩家種子、寫換種子紀錄（送出前的已啟用承諾記為目前這一期），送出 ActivateSeed。
 * 玩家沒填就每次重新產生，重送才用紀錄裡同一個（§2.3 第 1 點，D-2026-12-11-C-01 決定 1）；
 * 填了就用填的，格式不對或伺服器看過就不送出、狀態不變（畫面在欄位下方說原因，D-2026-12-11-C-01 決定 5）。
 */
function reseed(s: State, fresh: Fresh, custom?: string): Next {
  if (!canReseed(s) || s.seed === null || s.pending === null) return to(s);
  if (custom !== undefined && customSeedProblem(s, custom) !== '') return to(s);
  if (s.pending.version !== s.version) return warn(s, { reason: 'pendingVersion' });
  const record: SeedRecord = {
    commit: s.pending.commit,
    clientSeed: custom ?? fresh.clientSeed(),
    version: s.pending.version,
    before: s.seed.commit,
    state: 'sent',
  };
  return request({ ...withRecord(s, record), notice: '' }, 'seeding', activate(record));
}

/**
 * 這一頁知道的「哪一期送出了哪個玩家種子」：這一期、上一期（換種子時揭露的那一期）與換種子紀錄。
 * 第一版的核對過的種子期與上一個核對過的種子期（§2.1）就是這兩期，驗算第 6 步拿它們比（§9、§2.4）。
 */
export function knownSeeds(s: State): KnownSeed[] {
  const out: KnownSeed[] = [];
  // 別處啟用的一期，玩家種子是伺服器說的，拿它比等於沒比
  if (s.seed !== null && !s.foreign)
    out.push({ commit: s.seed.commit, clientSeed: s.seed.clientSeed });
  if (s.revealed !== null && s.revealed.clientSeed !== '')
    out.push({ commit: s.revealed.commit, clientSeed: s.revealed.clientSeed });
  if (s.record !== null) out.push({ commit: s.record.commit, clientSeed: s.record.clientSeed });
  return out;
}

/**
 * 畫面上的餘額：轉動中先扣總押注，停輪才加贏分。重新整理後還沒收到 Welcome 時不扣（餘額還不知道）。
 * unrevealed 是慶祝還在跑分、還沒揭曉的贏分（§12.3）：停輪後餘額已經含這一筆，畫面先扣掉，和贏分欄同一刻寫上去；
 * 轉動中與停輪前本來就還沒加贏分，不再扣。積分本身照樣在停輪時加上，這裡只管畫面。
 */
export function shownBalance(s: State, unrevealed = 0): number {
  if (s.phase === 'landing' && s.round !== null) return s.round.balanceBefore - s.round.totalBet;
  if (s.phase === 'waiting' && s.request?.type === 'spin') {
    return s.balance - s.request.lineBet * s.betUnits;
  }
  return s.balance - unrevealed;
}

/**
 * 畫面上的餘額還沒對上帳（§12.3）：轉動中、停輪前、慶祝還沒揭曉時，畫面上寫的和帳上的不同。主畫面據此在餘額與贏分欄標
 * aria-busy；部署後的檢查與 e2e 等它變回 false 才讀數字，不猜演出的時序（lessons L-1610）。
 */
export function balancePending(s: State, unrevealed: number): boolean {
  return shownBalance(s, unrevealed) !== s.balance;
}

/**
 * 待決的局（§2.1 的 sessionStorage，第一版的做法見 §2.4）：送出的請求，連同送出時的種子期與總押注倍數。
 * 重新整理後拿這兩個核對 Welcome 帶回的局（mismatch 用的就是它們），和同一頁重連時一樣。
 */
export interface Inflight {
  readonly request: Spin;
  readonly seed: ActiveSeed;
  readonly betUnits: number;
}

/**
 * 狀態從 before 變成 after 時，待決的局要怎麼改：送出新的請求就存，停輪、被拒、停下就清（null），其他不動（undefined）。
 * 同一個請求的重送不重存：送出時的種子期不被重連後的 Welcome 蓋掉。有結果、還在停輪時保留：
 * 重新整理後 Welcome 帶回的局還能核對。停下的路徑也清掉，重新整理後不會一再重送同一個被拒的請求（D-2026-12-09-C-03 決定 2）。
 * 呼叫端在送出這一步的訊息之前寫進 sessionStorage。
 */
export function inflightChange(before: State, after: State): Inflight | null | undefined {
  const req = after.request;
  if (req?.type === 'spin') {
    if (req === before.request || before.seed === null) return undefined;
    return { request: req, seed: before.seed, betUnits: before.betUnits };
  }
  const had = before.request?.type === 'spin' || before.phase === 'landing';
  return had && after.phase !== 'landing' ? null : undefined;
}

/**
 * 重新整理後接回待決的局（§2.2 第 2、3 步）：收到 Welcome 之前先放回請求與送出時的種子期，
 * Welcome 就照同一頁重連的路徑處理：伺服器帶回這一局就核對後呈現，沒有就以同一局號重送。
 * 種子期因此也接著這一頁之前的：伺服器的種子期變了或不見了，和同一頁重連一樣停下（§2.4）。
 */
export function resume(s: State, p: Inflight): State {
  return {
    ...s,
    request: p.request,
    restored: p.request.roundId,
    tries: 0,
    seed: p.seed,
    betUnits: p.betUnits,
    lineBet: p.request.lineBet,
  };
}

/** 連線模組報的狀態怎麼改目前的：不穩只從正常進入；恢復只從不穩回正常（重連中要等 Welcome）；離線一律接受。 */
function nextLink(now: Link, got: Exclude<Link, 'reconnecting'>): Link {
  if (got === 'offline') return 'offline';
  if (got === 'unstable') return now === 'ok' ? 'unstable' : now;
  return now === 'unstable' ? 'ok' : now;
}

export function step(s: State, e: Event, fresh: Fresh): Next {
  if (s.phase === 'halted') return to(s);
  switch (e.type) {
    case 'welcome':
      return welcome(s, e, fresh);
    case 'seedActivated':
      return seedActivated(s, e);
    case 'historyPage':
      return to(s); // 紀錄頁自己處理，不經過局的狀態機（§2.1 事件清單）
    case 'spinResult': {
      if (s.request?.type !== 'spin' || s.request.roundId !== e.round.roundId) return to(s);
      const why = mismatch(s, s.request, e.round);
      return why === null ? present(s, e.round) : settledMismatch(s, s.request, e.round, why);
    }
    case 'rejected':
      return rejected(s, e);
    case 'versionChanged':
      return halt(s, 'outdated');
    case 'pong':
      return to(s);
    case 'down':
      return to({
        ...s,
        link: 'reconnecting',
        phase: s.phase === 'seeding' ? 'loading' : s.phase,
      });
    case 'link':
      return to({ ...s, link: nextLink(s.link, e.status) });
    case 'loginError':
      return to({ ...s, loginError: e.reason });
    case 'spin':
      if (blocked(s) !== null || s.seed === null) return to(s);
      return request({ ...s, notice: '', flagged: null, meterNote: null }, 'waiting', {
        type: 'spin',
        roundId: fresh.roundId(),
        lineBet: s.lineBet,
        commit: s.seed.commit,
      });
    case 'bet':
      return s.phase === 'idle' && s.lineBets.includes(e.lineBet)
        ? to({ ...s, lineBet: e.lineBet, notice: '' })
        : to(s);
    case 'reseed':
      return reseed(s, fresh, e.clientSeed);
    case 'landed': {
      if (s.phase !== 'landing' || s.round === null) return to(s);
      const ack: Effect = { type: 'send', msg: { type: 'ack', roundId: s.round.roundId } };
      const shown: State = {
        ...s,
        phase: 'idle',
        balance: s.round.balanceAfter,
        meter: s.round.meter?.after ?? s.meter,
        presented: s.round.roundId,
        held: null,
      };
      if (s.held === null) return to(shown, ack);
      // 補看完還有待決的局：先確認補看的那一局，再以同一局號重送（舊版 §2.1「補看｜演出結束」）。
      const again = request(shown, 'waiting', s.held);
      return to(again.state, ack, ...again.effects);
    }
    case 'timeout':
      return timeout(s);
    case 'halt':
      // 憑證失效、換了訪客（main.ts）也是重設：一樣從 reset() 停下並清掉換種子紀錄，新訪客照第一次進場啟用。
      return e.reason === 'reset' ? reset(s) : halt(s, e.reason);
  }
}

function welcome(s: State, m: Welcome, fresh: Fresh): Next {
  const base: State = {
    ...s,
    link: 'ok',
    loginError: '',
    balance: m.balance,
    lineBets: m.lineBets,
    lineBet: m.lineBets.includes(s.lineBet) ? s.lineBet : (m.lineBets[0] ?? 0),
    betUnits: m.betUnits,
    rtp: m.rtp,
    pending: m.pending,
    version: m.version,
    versionId: m.versionId,
    meter: m.meter,
    meterNote: meterNote(s.meterSeen, m),
  };
  // 這一頁已經有種子期，伺服器卻說沒有：測試版重設了積分，餘額照伺服器這次說的。
  if (s.seed !== null && m.active === null) return reset(base);
  // 種子期的問題排在版本之前：玩家種子被換、種子期不見了要照實報，不被同時發生的版本切換蓋成「遊戲更新了」。
  const seeded = epoch(s, base, m, fresh);
  if ('stop' in seeded) return seeded.stop;
  // 要接著用的種子期（啟用或下注），版本組合必須是生效版本：第一版不做版本切換，一律停下（§2.4）。
  if ((m.active ?? m.pending)?.version !== m.version) return halt(s, 'outdated');
  if ('send' in seeded) return seeded.send;
  const next = seeded.go;
  if (s.phase === 'landing' && s.round !== null) return to(next);
  if (m.unacked !== null) {
    return presentReturned({ ...next, lineBet: m.unacked.lineBet }, s, m.unacked);
  }
  // 同一局號重送，不會重複扣分；伺服器還沒有它的結果，之後拿到的玩家沒看過，不算接回的局
  if (s.request?.type === 'spin') return request({ ...next, restored: '' }, 'waiting', s.request);
  return to({ ...next, phase: 'idle', request: null });
}

/**
 * Welcome 的收集條和這個瀏覽器上次看到的比（§9.4）：格數或存量不同就記下兩邊，不算違規（別的裝置的局、
 * 部署時的清空都會造成不同）。有未確認的局時 Welcome 帶的是它的局後，上次看到的是它的局前，所以比它的局前。
 */
function meterNote(seen: MeterState | null, m: Welcome): MeterNote | null {
  const now = m.unacked?.meter?.before ?? m.meter;
  if (seen === null || now === null) return null;
  return seen.cells === now.cells && seen.banked === now.banked
    ? null
    : { seen, now: m.meter ?? now };
}

/**
 * Welcome 程序第 1 步（§2.2）：決定種子期。stop 是種子期有問題、到此為止（警示或停下），排在版本檢查之前；
 * send 是要送出 ActivateSeed，go 是種子期確定了、接著處理未確認的局，這兩種都先過版本檢查。
 */
function epoch(
  s: State,
  next: State,
  m: Welcome,
  fresh: Fresh,
): { readonly stop: Next } | { readonly send: Next } | { readonly go: State } {
  const rec = s.record;
  const a = m.active;
  if (rec?.state === 'sent') {
    // 1.1 斷線或重新整理前正在換種子。下面除了「啟用已生效」與「伺服器另開了一期」都是沒有啟用就結束。
    const closed: State = { ...next, record: { ...rec, state: 'closed' } };
    if (a?.commit === rec.commit) {
      // 伺服器啟用了期望的承諾：記為已啟用；玩家種子對不上也是（伺服器有過這一期）。
      const took: State = { ...next, record: { ...rec, state: 'activated' } };
      return matches(a, rec)
        ? { go: { ...took, seed: a, foreign: false } }
        : { stop: warn(took, clientSeed(a)) };
    }
    // 還沒生效：重送同一個請求（冪等，不經 §2.3 第 2 點的關卡），玩家種子不換。
    if (m.pending?.commit === rec.commit) {
      return { send: request({ ...next, seed: a }, 'seeding', activate(rec)) };
    }
    if (a !== null && a.commit !== rec.before) {
      // 這個瀏覽器送出時親眼看到沒有種子期（第一次進場），請求還沒有結果卻帶回另一期：伺服器看過玩家種子之後
      // 可以改用自己挑的另開一期，不當成別處啟用，停在種子警示（§2.2 第 1.1 步，D-2026-12-09-C-05）。
      // 紀錄記為伺服器另開了一期：伺服器有過這個玩家的種子期，之後說沒有就是重設（hadEpoch）。
      if (rec.before === null) {
        const diverted: State = { ...next, record: { ...rec, state: 'diverted' } };
        return { stop: warn(diverted, { reason: 'epoch', server: a, sent: rec.clientSeed }) };
      }
      return { go: { ...closed, seed: a, foreign: true } };
    }
    // 送出前已經有一期，伺服器現在卻沒有：測試版重設了積分（§2.4）。
    if (a === null && hadEpoch(rec)) return { stop: reset(closed) };
    // 已啟用的仍是送出前那一期：待啟用的種子被換掉了（§2.3 第 4 點）。
    const p = m.pending;
    if (p === null) return { stop: warn(closed, { reason: 'missing' }) };
    if (p.version === rec.version) return { stop: warn(closed, { reason: 'replaced' }) };
    // 版本切換造成的：第一版不做版本切換（§2.4），紀錄記為沒有啟用就結束，重新整理後從頭啟用。
    return { stop: halt(closed, 'outdated') };
  }
  if (a === null) {
    // 紀錄看得出伺服器有過這個玩家的種子期，現在卻沒有：測試版重設了積分（§2.4）。
    if (rec !== null && hadEpoch(rec)) return { stop: reset(next) };
    // 1.2 沒有已啟用的種子期：第一次進場，或上一次第一次進場停下時伺服器沒有種子期（沒有待啟用、待啟用被換掉、
    // 版本變了），狀態一樣。看到承諾之後才產生玩家種子；送出前先寫紀錄（§2.3 第 2 點第 3 項）。
    if (m.pending === null) return { stop: warn(next, { reason: 'missing' }) };
    const record: SeedRecord = {
      commit: m.pending.commit,
      clientSeed: fresh.clientSeed(),
      version: m.pending.version,
      before: null,
      state: 'sent',
    };
    return {
      send: request({ ...withRecord(next, record), seed: null }, 'seeding', activate(record)),
    };
  }
  // 1.3 核對已啟用的種子期（§2.3 第 3 點）。
  if (rec !== null && a.commit === rec.commit && !matches(a, rec)) {
    return { stop: warn(next, clientSeed(a)) };
  }
  // 這一頁開始之後種子期變了，或同一期的序號倒退：第一版停下來，不自動換（§2.4）。
  if (s.seed !== null && (a.commit !== s.seed.commit || a.nextNonce < s.seed.nextNonce)) {
    return { stop: warn(next, { reason: 'epoch', server: a, sent: null }) };
  }
  const foreign = rec === null || (a.commit !== rec.commit && a.commit !== rec.before);
  return { go: { ...next, seed: a, foreign } };
}

/**
 * 換種子中收到 SeedActivated（§2.1）：核對通過就換成新的一期與下一個待啟用的種子，
 * 並記下揭露的舊伺服器種子（第一次進場沒有舊的一期，揭露是空字串）。
 */
function seedActivated(s: State, m: ServerMsg & { type: 'seedActivated' }): Next {
  if (s.request?.type !== 'activate') return to(s);
  const rec = s.record;
  const active = m.active;
  if (active === null || rec?.commit !== active.commit || !matches(active, rec)) {
    return warn(s, clientSeed(active));
  }
  const old = s.seed;
  return to({
    ...s,
    pending: m.pending,
    revealed:
      old !== null && m.revealed !== ''
        ? {
            commit: old.commit,
            serverSeed: m.revealed,
            clientSeed: s.foreign ? '' : old.clientSeed,
          }
        : s.revealed,
    phase: 'idle',
    request: null,
    seed: active,
    record: { ...rec, state: 'activated' },
    foreign: false,
  });
}

function rejected(s: State, m: ServerMsg & { type: 'rejected' }): Next {
  if (s.request === null) return to(s);
  if (m.code === 'busy' || m.code === 'limited') {
    const nth = BACKOFF_MS[s.backoffs];
    if (nth === undefined) {
      return to({ ...s, tries: 0, backoffs: 0, backoff: false }, { type: 'reconnect' });
    }
    const wait =
      m.code === 'limited'
        ? Math.min(Math.max(m.retryAfterMs, LIMITED_MS.min), LIMITED_MS.max)
        : nth;
    return to({ ...s, backoffs: s.backoffs + 1, backoff: true }, retryTimer(wait));
  }
  if (m.code === 'version') return halt(s, 'outdated');
  if (m.code === 'seed' || s.request.type === 'activate') return warn(s, { reason: 'rejected' });
  if (m.roundId !== s.request.roundId) return to(s);
  const idle: State = { ...s, phase: 'idle', request: null, balance: m.balance };
  switch (m.code) {
    case 'unseen': {
      const u = m.unseen;
      if (u === null) return to({ ...idle, notice: 'failed' });
      // 已經呈現過、只是確認沒送到：不重播，補送確認再重送同一個請求（舊版 §2.1）。
      if (u.roundId !== s.presented) return presentReturned(idle, s, u);
      const again = request({ ...s, balance: m.balance }, 'waiting', s.request);
      return to(
        again.state,
        { type: 'send', msg: { type: 'ack', roundId: u.roundId } },
        ...again.effects,
      );
    }
    case 'unavailable-title':
      return to({ ...idle, notice: 'unavailable' });
    case 'insufficient':
      return to({ ...idle, notice: 'insufficient' });
    case 'invalid':
      // 格式錯的拒絕不帶餘額。
      return to({ ...idle, balance: s.balance, notice: 'failed' });
    case 'conflict':
      return to({ ...idle, balance: s.balance, notice: 'conflict' });
  }
}

const retryTimer = (ms: number): Effect => ({ type: 'timeoutIn', ms });

function timeout(s: State): Next {
  if (s.request === null) return to(s);
  // 退避計時到：重送，啟動重送計時；確認中的次數不動（退避期間它的計時暫停，§16）。
  if (s.backoff) {
    return to(
      { ...s, backoff: false },
      { type: 'send', msg: s.request },
      retryTimer(NEXT_TIMEOUT_MS),
    );
  }
  if (s.tries >= MAX_TRIES) return to({ ...s, tries: 0 }, { type: 'reconnect' });
  return to(
    { ...s, tries: s.tries + 1 },
    { type: 'send', msg: s.request },
    retryTimer(NEXT_TIMEOUT_MS),
  );
}
