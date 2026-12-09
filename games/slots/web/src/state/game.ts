// 一局的狀態機（docs/spec/game-rules.md §2 的第一版範圍）：事件進來，算出新狀態與要做的事。
// 純函式：局號、玩家種子由呼叫端帶進來，送訊息與計時由呼叫端做。
import type { ActiveSeed, ClientMsg, Round, ServerMsg } from '../shared/domain';

export type Phase =
  | 'loading' // 還沒收到 Welcome
  | 'seeding' // 等伺服器啟用種子
  | 'idle' // 待機
  | 'waiting' // 下注已送出，轉輪在轉，還沒有結果
  | 'landing' // 有結果，等轉輪停下
  | 'halted'; // 停下來，玩家重新整理才會繼續

export type HaltReason = 'replaced' | 'outdated' | 'seed' | 'reset';

type Spin = ClientMsg & { type: 'spin' };
type Activate = ClientMsg & { type: 'activate' };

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
  readonly notice: '' | 'unavailable' | 'failed' | 'insufficient';
  readonly halt: HaltReason | null;
}

export type Event =
  | ServerMsg
  | { readonly type: 'down' }
  | { readonly type: 'spin' }
  | { readonly type: 'bet'; readonly lineBet: number }
  | { readonly type: 'landed' }
  /** 請求送出後太久沒有回應。 */
  | { readonly type: 'timeout' }
  | { readonly type: 'halt'; readonly reason: HaltReason };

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
  notice: '',
  halt: null,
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
const halt = (s: State, reason: HaltReason): Next =>
  to({ ...s, phase: 'halted', request: null, halt: reason });

function request(s: State, phase: 'waiting' | 'seeding', req: Spin | Activate): Next {
  return to(
    { ...s, phase, request: req, tries: 0 },
    { type: 'send', msg: req },
    { type: 'timeoutIn', ms: FIRST_TIMEOUT_MS },
  );
}

/**
 * 伺服器回的局是不是這個請求的結果：線注、承諾相同，總押注是線注乘以單位數。
 * 單局驗算只看得到局本身，被一致地改寫時照樣對得上，所以要和送出的請求比；不符就停在種子警示、不確認。
 */
function answers(s: State, req: Spin, r: Round): boolean {
  return (
    r.lineBet === req.lineBet && r.commit === req.commit && r.totalBet === r.lineBet * s.betUnits
  );
}

const present = (s: State, round: Round): Next =>
  to({ ...s, phase: 'landing', request: null, round, notice: '' });

/**
 * 重連或拒絕帶回的局：是手上請求的結果就先核對（answers），不符就停在種子警示；
 * 不是（例如重新整理後拿回的局）就照常呈現，沒有請求可比。
 */
function presentReturned(s: State, req: State['request'], round: Round): Next {
  if (req?.type === 'spin' && req.roundId === round.roundId && !answers(s, req, round)) {
    return halt(s, 'seed');
  }
  return present(s, round);
}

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
    case 'spinResult':
      if (s.request?.type !== 'spin' || s.request.roundId !== e.round.roundId) return to(s);
      return answers(s, s.request, e.round) ? present(s, e.round) : halt(s, 'seed');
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
      return request({ ...s, notice: '' }, 'waiting', {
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
      return to(
        { ...s, phase: 'idle', balance: s.round.balanceAfter },
        { type: 'send', msg: { type: 'ack', roundId: s.round.roundId } },
      );
    case 'timeout':
      return timeout(s);
    case 'halt':
      return halt(s, e.reason);
  }
}

function welcome(s: State, m: ServerMsg & { type: 'welcome' }, fresh: Fresh): Next {
  // 這一頁已經有種子期：伺服器給的一定要是同一個，不同就停下來（不自動換種子）。
  if (s.seed !== null && m.active === null) return halt(s, 'reset');
  if (s.seed !== null && m.active?.commit !== s.seed.commit) return halt(s, 'seed');
  if ((m.active ?? m.pending)?.version !== m.version) return halt(s, 'outdated');
  const next: State = {
    ...s,
    online: true,
    balance: m.balance,
    lineBets: m.lineBets,
    lineBet: m.lineBets.includes(s.lineBet) ? s.lineBet : (m.lineBets[0] ?? 0),
    betUnits: m.betUnits,
    rtp: m.rtp,
    seed: m.active,
  };
  if (m.active === null) {
    if (m.pending === null) return halt(s, 'seed');
    // 第一次進來：看到承諾之後才產生玩家種子。
    return request(next, 'seeding', {
      type: 'activate',
      clientSeed: fresh.clientSeed(),
      commit: m.pending.commit,
    });
  }
  if (s.phase === 'landing' && s.round !== null) return to(next);
  if (m.unacked !== null) {
    return presentReturned({ ...next, lineBet: m.unacked.lineBet }, s.request, m.unacked);
  }
  if (s.request?.type === 'spin') return request(next, 'waiting', s.request); // 同一局號重送，不會重複扣分
  return to({ ...next, phase: 'idle', request: null });
}

function seedActivated(s: State, active: ActiveSeed | null): Next {
  if (s.request?.type !== 'activate') return to(s);
  if (active?.commit !== s.request.commit || active.clientSeed !== s.request.clientSeed) {
    return halt(s, 'seed');
  }
  return to({ ...s, phase: 'idle', request: null, seed: active });
}

function rejected(s: State, m: ServerMsg & { type: 'rejected' }): Next {
  if (s.request === null) return to(s);
  if (m.code === 'busy') {
    return to({ ...s, tries: s.tries + 1 }, retryTimer(Math.max(m.retryAfterMs, 1000)));
  }
  if (m.code === 'version') return halt(s, 'outdated');
  if (m.code === 'seed' || s.request.type === 'activate') return halt(s, 'seed');
  if (m.roundId !== s.request.roundId) return to(s);
  const idle: State = { ...s, phase: 'idle', request: null, balance: m.balance };
  switch (m.code) {
    case 'unseen':
      return m.unseen === null
        ? to({ ...idle, notice: 'failed' })
        : presentReturned(idle, s.request, m.unseen);
    case 'unavailable-title':
      return to({ ...idle, notice: 'unavailable' });
    case 'insufficient':
      return to({ ...idle, notice: 'insufficient' });
    case 'invalid':
      // 格式錯的拒絕不帶餘額。
      return to({ ...idle, balance: s.balance, notice: 'failed' });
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
