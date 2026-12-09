// 一局的狀態機（docs/spec/game-rules.md §2；第一版做哪些列見 §2.4）：事件進來，算出新狀態與要做的事。
// 純函式：局號、玩家種子由呼叫端帶進來；送訊息、計時，以及把換種子紀錄與上次暫停的局存進 localStorage 由呼叫端做。
import type { ActiveSeed, ClientMsg, Round, SeedRecord, ServerMsg } from '../shared/domain';

export type Phase =
  | 'loading' // 還沒收到 Welcome
  | 'seeding' // 等伺服器啟用種子
  | 'idle' // 待機
  | 'waiting' // 下注已送出，轉輪在轉，還沒有結果
  | 'landing' // 有結果，等轉輪停下；有免費遊戲時一路播到最後一轉（stopped）
  | 'halted'; // 停下來，玩家重新整理才會繼續

/** seed 一定帶著 State.warning，說明是哪一種種子警示。 */
export type HaltReason = 'replaced' | 'outdated' | 'seed' | 'reset';

/** 一局的結果哪裡和送出的請求對不上。 */
export type Mismatch = 'lineBet' | 'commit' | 'totalBet' | 'clientSeed' | 'nonce';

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
 *   replaced（版本沒變卻換了待啟用的種子）、missing（伺服器沒給可以啟用的種子）、rejected（下注或換種子因種子被拒）。
 * - epoch：重連後種子期或序號和這一頁先前看到的不一致；積分以伺服器為準，可能已經變動。
 * - settled：這一局已經結算，結果卻和送出的對不上；餘額是那一局結算後的值。
 * clientSeed 與 epoch 帶著伺服器說的已啟用種子期（沒有時是 null），畫面要並列兩邊（§2.3 第 5 點）。
 */
export type Warning =
  | { readonly reason: 'clientSeed' | 'epoch'; readonly server: ActiveSeed | null }
  | { readonly reason: 'replaced' | 'missing' | 'rejected' }
  | Settled;

type Spin = ClientMsg & { type: 'spin' };
type Activate = ClientMsg & { type: 'activate' };
type Welcome = ServerMsg & { type: 'welcome' };

export interface State {
  readonly phase: Phase;
  readonly online: boolean;
  /** 伺服器最後告知的餘額；呈現途中的局不算在內。 */
  readonly balance: number;
  readonly lineBets: readonly number[];
  readonly lineBet: number;
  readonly betUnits: number;
  readonly rtp: string;
  /** 已啟用的種子期。 */
  readonly seed: ActiveSeed | null;
  /** waiting、seeding 送出、還沒有回應的請求；重送用同一份。 */
  readonly request: Spin | Activate | null;
  /** 同一個請求已經重送幾次。 */
  readonly tries: number;
  /** 呈現中或剛呈現完的局。 */
  readonly round: Round | null;
  /**
   * 這一局已經停好幾個盤面：0 是基本局還在轉，1 是基本局停好（接著播第 1 轉免費遊戲），
   * 1 + k 是第 k 轉停好；全部停好（1 + 轉數）才回待機（game-rules §12.4）。
   */
  readonly stopped: number;
  readonly notice: '' | 'unavailable' | 'failed' | 'conflict' | 'insufficient';
  readonly halt: HaltReason | null;
  /** 換種子紀錄（§2.1）；呼叫端在它改變時存進 localStorage，而且在送出這一步的訊息之前。 */
  readonly record: SeedRecord | null;
  /** 已啟用的種子期不是在這個瀏覽器啟用的（§2.3 第 3 點）：只標示，不擋。 */
  readonly foreign: boolean;
  /** halt 是 seed 時的原因。 */
  readonly warning: Warning | null;
  /** 上次暫停的那一局；呼叫端存進 localStorage，重新整理後提示，下一次旋轉就清掉。 */
  readonly flagged: Settled | null;
}

export type Event =
  | ServerMsg
  | { readonly type: 'down' }
  | { readonly type: 'spin' }
  | { readonly type: 'bet'; readonly lineBet: number }
  /** 畫面上的一個盤面停好了：基本局或免費遊戲的一轉。 */
  | { readonly type: 'landed' }
  /** 略過免費遊戲的播放，直接顯示最後的盤面與總贏分；不送訊息給伺服器。 */
  | { readonly type: 'skip' }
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
  online: false,
  balance: 0,
  lineBets: [],
  lineBet: 0,
  betUnits: 0,
  rtp: '',
  seed: null,
  request: null,
  tries: 0,
  round: null,
  stopped: 0,
  notice: '',
  halt: null,
  record: null,
  foreign: false,
  warning: null,
  flagged: null,
};

/** 第 1 次重送在 3 秒後，之後每 5 秒；最多 3 次，再沒有回應就重建連線（game-rules §16）。 */
const FIRST_TIMEOUT_MS = 3000;
const NEXT_TIMEOUT_MS = 5000;
const MAX_TRIES = 3;

export interface Next {
  readonly state: State;
  readonly effects: readonly Effect[];
}

const to = (state: State, ...effects: Effect[]): Next => ({ state, effects });
const halt = (s: State, reason: Exclude<HaltReason, 'seed'>): Next =>
  to({ ...s, phase: 'halted', request: null, halt: reason });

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
    { ...s, phase, request: req, tries: 0 },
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

/** 呈現一局；同一期的局把下一個序號推到它之後。 */
const present = (s: State, round: Round): Next =>
  to({
    ...s,
    phase: 'landing',
    request: null,
    round,
    stopped: 0,
    notice: '',
    seed:
      s.seed !== null && s.seed.commit === round.commit
        ? { ...s.seed, nextNonce: Math.max(s.seed.nextNonce, round.nonce + 1) }
        : s.seed,
  });

/** 這一局全部呈現完（或略過）：加上贏分並確認。 */
const finish = (s: State, round: Round): Next =>
  to(
    { ...s, phase: 'idle', balance: round.balanceAfter, stopped: 1 + round.freeSpins.length },
    { type: 'send', msg: { type: 'ack', roundId: round.roundId } },
  );

/** 能不能略過播放：基本局停好之後、免費遊戲還在播（game-rules §12.4）。 */
export function canSkip(s: State): boolean {
  return (
    s.phase === 'landing' && s.round !== null && s.round.freeSpins.length > 0 && s.stopped >= 1
  );
}

/** 畫面上停著第 board 個盤面（0 是基本局，k 是第 k 轉）時的進度：第幾轉、共幾轉、免費遊戲累計、整局累計。 */
export function progress(
  r: Round,
  board: number,
): { spin: number; of: number; free: number; total: number } {
  const sum = (b: { readonly wins: readonly { readonly amount: number }[] }): number =>
    b.wins.reduce((a, w) => a + w.amount, 0);
  const free = r.freeSpins.slice(0, board).reduce((a, f) => a + sum(f), 0);
  return { spin: board, of: r.freeSpins.length, free, total: sum(r) + free };
}

/**
 * 重連或拒絕帶回的局：是手上請求的結果就先核對（mismatch，用 prev 的種子期），不符就停在種子警示；
 * 不是（例如重新整理後拿回的局）就照常呈現，沒有請求可比。
 */
function presentReturned(next: State, prev: State, round: Round): Next {
  const req = prev.request;
  if (req?.type === 'spin' && req.roundId === round.roundId) {
    const why = mismatch(prev, req, round);
    if (why !== null) return settledMismatch(next, req, round, why);
  }
  return present(next, round);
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
export function blocked(s: State): 'busy' | 'loading' | 'offline' | 'insufficient' | null {
  if (s.phase === 'loading' || s.phase === 'seeding') return 'loading';
  if (s.phase !== 'idle') return 'busy';
  if (!s.online) return 'offline';
  if (s.balance < totalBet(s)) return 'insufficient';
  return null;
}

/** 畫面上的餘額：轉動中先扣總押注，停輪才加贏分。 */
export function shownBalance(s: State): number {
  if (s.phase === 'landing' && s.round !== null) return s.round.balanceBefore - s.round.totalBet;
  if (s.request?.type === 'spin') return s.balance - s.request.lineBet * s.betUnits;
  return s.balance;
}

export function step(s: State, e: Event, fresh: Fresh): Next {
  if (s.phase === 'halted') return to(s);
  switch (e.type) {
    case 'welcome':
      return welcome(s, e, fresh);
    case 'seedActivated':
      return seedActivated(s, e.active);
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
      return to({ ...s, online: false, phase: s.phase === 'seeding' ? 'loading' : s.phase });
    case 'spin':
      if (blocked(s) !== null || s.seed === null) return to(s);
      return request({ ...s, notice: '', flagged: null }, 'waiting', {
        type: 'spin',
        roundId: fresh.roundId(),
        lineBet: s.lineBet,
        commit: s.seed.commit,
      });
    case 'bet':
      return s.phase === 'idle' && s.lineBets.includes(e.lineBet)
        ? to({ ...s, lineBet: e.lineBet, notice: '' })
        : to(s);
    case 'landed':
      if (s.phase !== 'landing' || s.round === null) return to(s);
      if (s.stopped < s.round.freeSpins.length) return to({ ...s, stopped: s.stopped + 1 });
      return finish(s, s.round);
    case 'skip':
      return canSkip(s) && s.round !== null ? finish(s, s.round) : to(s);
    case 'timeout':
      return timeout(s);
    case 'halt':
      return halt(s, e.reason);
  }
}

function welcome(s: State, m: Welcome, fresh: Fresh): Next {
  // 這一頁已經有種子期，伺服器卻說沒有：測試版重設了積分。
  if (s.seed !== null && m.active === null) return halt(s, 'reset');
  if ((m.active ?? m.pending)?.version !== m.version) return halt(s, 'outdated');
  const base: State = {
    ...s,
    online: true,
    balance: m.balance,
    lineBets: m.lineBets,
    lineBet: m.lineBets.includes(s.lineBet) ? s.lineBet : (m.lineBets[0] ?? 0),
    betUnits: m.betUnits,
    rtp: m.rtp,
  };
  const seeded = epoch(s, base, m, fresh);
  if ('stop' in seeded) return seeded.stop;
  const next = seeded.go;
  if (s.phase === 'landing' && s.round !== null) return to(next);
  if (m.unacked !== null) {
    return presentReturned({ ...next, lineBet: m.unacked.lineBet }, s, m.unacked);
  }
  if (s.request?.type === 'spin') return request(next, 'waiting', s.request); // 同一局號重送，不會重複扣分
  return to({ ...next, phase: 'idle', request: null });
}

/**
 * Welcome 程序第 1 步（§2.2）：決定種子期。stop 是到此為止（警示、停下、或送出 ActivateSeed），
 * go 是種子期確定了、接著處理未確認的局。
 */
function epoch(
  s: State,
  next: State,
  m: Welcome,
  fresh: Fresh,
): { readonly stop: Next } | { readonly go: State } {
  const rec = s.record;
  const a = m.active;
  if (rec !== null && !rec.done) {
    // 1.1 斷線或重新整理前正在換種子。
    const closed: State = { ...next, record: { ...rec, done: true } };
    if (a?.commit === rec.commit) {
      return matches(a, rec)
        ? { go: { ...closed, seed: a, foreign: false } }
        : { stop: warn(closed, clientSeed(a)) };
    }
    // 還沒生效：重送同一個請求（冪等，不經 §2.3 第 2 點的關卡），玩家種子不換。
    if (m.pending?.commit === rec.commit) {
      return { stop: request({ ...next, seed: a }, 'seeding', activate(rec)) };
    }
    if (a !== null && a.commit !== rec.before) return { go: { ...closed, seed: a, foreign: true } };
    if (a === null && rec.before !== null)
      return { stop: halt({ ...closed, seed: null }, 'reset') };
    // 已啟用的仍是送出前那一期：待啟用的種子被換掉了（§2.3 第 4 點）。
    const p = m.pending;
    if (p === null) return { stop: warn(closed, { reason: 'missing' }) };
    if (p.version === rec.version) return { stop: warn(closed, { reason: 'replaced' }) };
    // 版本切換造成的：第一版不做版本切換（§2.4），紀錄已結束，重新整理後從頭啟用。
    return { stop: halt(closed, 'outdated') };
  }
  if (a === null) {
    // 1.2 沒有已啟用的種子期：看到承諾之後才產生玩家種子；送出前先寫紀錄（§2.3 第 2 點第 3 項）。
    // 紀錄已結束卻沒有種子期，只會是測試版重設了積分（玩家此前不是在這一頁）：照第一次進入處理。
    if (m.pending === null) return { stop: warn(next, { reason: 'missing' }) };
    const record: SeedRecord = {
      commit: m.pending.commit,
      clientSeed: fresh.clientSeed(),
      version: m.pending.version,
      before: null,
      done: false,
    };
    return { stop: request({ ...next, seed: null, record }, 'seeding', activate(record)) };
  }
  // 1.3 核對已啟用的種子期（§2.3 第 3 點）。
  if (rec !== null && a.commit === rec.commit && !matches(a, rec)) {
    return { stop: warn(next, clientSeed(a)) };
  }
  // 這一頁開始之後種子期變了，或同一期的序號倒退：第一版停下來，不自動換（§2.4）。
  if (s.seed !== null && (a.commit !== s.seed.commit || a.nextNonce < s.seed.nextNonce)) {
    return { stop: warn(next, { reason: 'epoch', server: a }) };
  }
  const foreign = rec === null || (a.commit !== rec.commit && a.commit !== rec.before);
  return { go: { ...next, seed: a, foreign } };
}

function seedActivated(s: State, active: ActiveSeed | null): Next {
  if (s.request?.type !== 'activate') return to(s);
  const rec = s.record;
  if (active === null || rec?.commit !== active.commit || !matches(active, rec)) {
    return warn(s, clientSeed(active));
  }
  return to({
    ...s,
    phase: 'idle',
    request: null,
    seed: active,
    record: { ...rec, done: true },
    foreign: false,
  });
}

function rejected(s: State, m: ServerMsg & { type: 'rejected' }): Next {
  if (s.request === null) return to(s);
  if (m.code === 'busy') {
    return to({ ...s, tries: s.tries + 1 }, retryTimer(Math.max(m.retryAfterMs, 1000)));
  }
  if (m.code === 'version') return halt(s, 'outdated');
  if (m.code === 'seed' || s.request.type === 'activate') return warn(s, { reason: 'rejected' });
  if (m.roundId !== s.request.roundId) return to(s);
  const idle: State = { ...s, phase: 'idle', request: null, balance: m.balance };
  switch (m.code) {
    case 'unseen':
      return m.unseen === null
        ? to({ ...idle, notice: 'failed' })
        : presentReturned(idle, s, m.unseen);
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
  if (s.tries >= MAX_TRIES) return to({ ...s, tries: 0 }, { type: 'reconnect' });
  return to(
    { ...s, tries: s.tries + 1 },
    { type: 'send', msg: s.request },
    retryTimer(NEXT_TIMEOUT_MS),
  );
}
