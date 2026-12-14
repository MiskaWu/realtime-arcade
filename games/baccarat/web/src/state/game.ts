// 牌桌的畫面狀態：純函式 reducer，吃伺服器訊息、玩家操作與時間（本機單調毫秒），吐新狀態。
// 餘額、勝方、已接受的注只來自伺服器；本機只有「還沒確認的籌碼」與「送出中的注」。
import type {
  Dealt,
  MyResult,
  OutgoingBet,
  PauseReason,
  Phase,
  RejectReason,
  ServerMsg,
  SnapshotMsg,
  Totals,
} from '../shared/domain';
import { fmt } from '../shared/format';
import type { Area } from '../shared/rules';
import { AREA_NAME, AREAS, HISTORY_MAX, LIMITS } from '../shared/rules';
import type { Clock } from './clock';
import { addSample, initialClock, leadMs, serverNow, startClock } from './clock';
import { trackRound } from './rounds';
import type { RoundRecord } from './verify';

export type Conn = 'connecting' | 'open' | 'reconnecting' | 'replaced' | 'outdated';

/** 超過這麼久沒有 Pong 就是網路不穩：停用下注（table.md §9）。 */
const WEAK_AFTER_MS = 6_000;
const TOAST_MS = 2_600;
const TOAST_LONG_MS = 4_500;

export type Amounts = Readonly<Record<Area, number>>;
const NONE: Amounts = { P: 0, B: 0, T: 0 };
const NO_TOTALS: Totals = {
  P: { amount: 0, players: 0 },
  B: { amount: 0, players: 0 },
  T: { amount: 0, players: 0 },
};

/** 自己在本局的一注。送出中：伺服器還沒給確定結果。 */
export interface MyBet {
  readonly id: string;
  readonly area: Area;
  readonly amount: number;
  readonly state: 'sending' | 'accepted';
}

export interface GameState {
  readonly conn: Conn;
  /** 連線狀態的補充說明（顯示在遮罩上）。 */
  readonly connNote: string;
  /** 這條連線收到過快照；沒有之前不能下注。 */
  readonly synced: boolean;
  readonly clock: Clock;
  readonly lastPongAt: number;
  readonly phase: Phase;
  readonly pauseReason: PauseReason;
  readonly roundId: string;
  readonly closesAtMs: number;
  readonly resultUntilMs: number;
  readonly balance: number;
  readonly chip: number;
  /** 還沒確認的籌碼。 */
  readonly draft: Amounts;
  readonly bets: readonly MyBet[];
  /** 上一次有押注的那局，確認過的注（押上局用）。 */
  readonly lastBets: Amounts | null;
  readonly dealt: Dealt | null;
  /** 本局的勝方；結果階段才有，發牌中一律是 null。 */
  readonly winner: Area | null;
  /** 本局自己的結果。 */
  readonly mine: MyResult | null;
  readonly totals: Totals;
  readonly history: readonly Area[];
  /** 最近幾局驗算要用的紀錄（game-rules §5.4），舊的在前。 */
  readonly rounds: readonly RoundRecord[];
  readonly toast: { readonly text: string; readonly until: number } | null;
}

export const initialState: GameState = {
  conn: 'connecting',
  connNote: '',
  synced: false,
  clock: initialClock,
  lastPongAt: 0,
  phase: 'paused',
  pauseReason: 'unknown',
  roundId: '',
  closesAtMs: 0,
  resultUntilMs: 0,
  balance: 0,
  chip: 100,
  draft: NONE,
  bets: [],
  lastBets: null,
  dealt: null,
  winner: null,
  mine: null,
  totals: NO_TOTALS,
  history: [],
  rounds: [],
  toast: null,
};

/** 玩家操作、連線狀態、伺服器訊息與時間；now 一律是本機單調毫秒。 */
export type GameEvent =
  | { readonly type: 'msg'; readonly msg: ServerMsg; readonly now: number }
  | { readonly type: 'conn'; readonly conn: Conn; readonly note: string; readonly now: number }
  | { readonly type: 'tick'; readonly now: number }
  | { readonly type: 'chip'; readonly value: number }
  | { readonly type: 'place'; readonly area: Area; readonly now: number }
  | { readonly type: 'clear' }
  | { readonly type: 'again'; readonly now: number }
  | { readonly type: 'confirm'; readonly ids: Readonly<Record<Area, string>>; readonly now: number }
  | { readonly type: 'unsent'; readonly betId: string; readonly now: number };

const sum = (a: Amounts): number => a.P + a.B + a.T;

export function draftTotal(s: GameState): number {
  return sum(s.draft);
}

/** 各區的合計；可只算某一種狀態的注。 */
export function betAmounts(s: GameState, state?: MyBet['state']): Amounts {
  const out = { P: 0, B: 0, T: 0 };
  for (const b of s.bets) {
    if (state === undefined || b.state === state) out[b.area] += b.amount;
  }
  return out;
}

export function sendingTotal(s: GameState): number {
  return sum(betAmounts(s, 'sending'));
}

export function acceptedTotal(s: GameState): number {
  return sum(betAmounts(s, 'accepted'));
}

/** 還能放上桌的積分：送出中的注可能已經扣了也可能還沒，先當成花掉。 */
export function spendable(s: GameState): number {
  return s.balance - sendingTotal(s) - draftTotal(s);
}

/** 距離介面截止的毫秒數（table.md §6）；負的就是已截止。 */
export function msToCutoff(s: GameState, now: number): number {
  return s.closesAtMs - leadMs(s.clock) - serverNow(s.clock, now);
}

export function isWeak(s: GameState, now: number): boolean {
  return s.conn === 'open' && s.synced && now - s.lastPongAt > WEAK_AFTER_MS;
}

export function canBet(s: GameState, now: number): boolean {
  return (
    s.conn === 'open' && s.synced && s.phase === 'open' && !isWeak(s, now) && msToCutoff(s, now) > 0
  );
}

/** 按下確認時要送出的注：每一區一則。 */
export function outgoingBets(
  s: GameState,
  ids: Readonly<Record<Area, string>>,
  now: number,
): OutgoingBet[] {
  if (!canBet(s, now)) return [];
  return AREAS.filter((a) => s.draft[a] > 0).map((area) => ({
    roundId: s.roundId,
    id: ids[area],
    area,
    amount: s.draft[area],
  }));
}

function say(s: GameState, text: string, now: number, ms = TOAST_MS): GameState {
  return { ...s, toast: { text, until: now + ms } };
}

/** 收回還沒確認的籌碼；本來就沒有的話不提示。 */
function takeBack(s: GameState, now: number): GameState {
  if (draftTotal(s) === 0) return s;
  return say({ ...s, draft: NONE }, '未確認的籌碼已收回', now);
}

/** 換到新的一局：清掉上一局的東西，記下上一局押了什麼。 */
function newRound(s: GameState, roundId: string): GameState {
  const placed = betAmounts(s, 'accepted');
  return {
    ...s,
    roundId,
    draft: NONE,
    bets: [],
    lastBets: sum(placed) > 0 ? placed : s.lastBets,
    dealt: null,
    winner: null,
    mine: null,
    totals: NO_TOTALS,
  };
}

/** 一句話的結果：你贏／你輸／退回本金。 */
export function resultText(r: MyResult): string {
  const staked = r.returns.reduce((n, b) => n + b.amount, 0);
  const net = r.returns.reduce((n, b) => n + b.returned, 0) - staked;
  if (net > 0) return `你贏 ${fmt(net)}`;
  if (net < 0) return `你輸 ${fmt(-net)}`;
  return `退回本金 ${fmt(staked)}`;
}

function rejectText(bet: MyBet, reason: RejectReason): string {
  const what = `${AREA_NAME[bet.area]} ${fmt(bet.amount)}`;
  switch (reason) {
    case 'late':
      return `${what} 晚到，已退回，沒有扣積分`;
    case 'round-void':
      return `這局已作廢，${what} 沒有扣積分`;
    case 'table-paused':
      return `牌桌暫停中，${what} 沒有扣積分`;
    case 'over-limit':
      return `${AREA_NAME[bet.area]}一局最多押 ${fmt(LIMITS[bet.area])}，這注沒有扣積分`;
    case 'insufficient':
      return `積分不夠，${what} 沒有押成`;
    case 'too-many':
      return '這局押太多次了，請等下一局';
    case 'busy':
      return '牌桌忙線中，請再押一次';
    case 'round-mismatch':
      // 只說明這則訊息沒有被處理；不說有沒有扣積分（table.md §9）。
      return `${what} 沒趕上這一局`;
    case 'bad-area':
    case 'bad-amount':
    case 'conflict':
    case 'unknown':
      return `${what} 沒有押成，請再押一次`;
  }
}

/** 重連後：本機送出中的注跟快照比對，不補送（table.md §9）。 */
function reconcile(before: GameState, after: GameState, m: SnapshotMsg, now: number): GameState {
  const unsure = before.bets.filter(
    (b) => b.state === 'sending' && !m.myBets.some((x) => x.id === b.id),
  );
  if (unsure.length === 0) return after;
  if (before.roundId === m.roundId) {
    const what = unsure.map((b) => `${AREA_NAME[b.area]} ${fmt(b.amount)}`).join('、');
    return say(after, `${what} 沒有送到，沒有扣積分`, now, TOAST_LONG_MS);
  }
  // 斷線期間換了局：那注有沒有被接受要看那一局的結果，快照有附就已經說了。
  if (m.lastResult?.roundId === before.roundId) return after;
  return say(after, '斷線前的注以目前的積分為準', now, TOAST_LONG_MS);
}

function onSnapshot(s: GameState, m: SnapshotMsg, now: number): GameState {
  const moved = m.roundId === s.roundId ? s : newRound(s, m.roundId);
  const inResult = m.phase === 'result';
  const sameRound = m.lastResult?.roundId === m.roundId;
  let next: GameState = {
    ...moved,
    synced: true,
    clock: startClock(m.serverTimeMs, now),
    lastPongAt: now,
    phase: m.phase,
    pauseReason: m.pauseReason,
    closesAtMs: m.closesAtMs,
    resultUntilMs: m.resultUntilMs,
    balance: m.balance,
    draft: NONE,
    bets: m.myBets.map((b) => ({
      id: b.id,
      area: b.area,
      amount: b.amount,
      state: b.state === 'accepted' ? 'accepted' : 'sending',
    })),
    dealt: m.dealt,
    winner: inResult ? (m.dealt?.winner ?? null) : null,
    mine: sameRound ? m.lastResult : null,
    totals: m.totals,
    history: m.history.slice(-HISTORY_MAX),
  };
  const last = m.lastResult;
  if (last !== null && !(inResult && sameRound)) {
    const text = last.voided ? '上一局作廢，積分已退回' : `上一局${resultText(last)}`;
    next = say(next, text, now, TOAST_LONG_MS);
  }
  return reconcile(s, next, m, now);
}

function onMsg(s: GameState, m: ServerMsg, now: number): GameState {
  switch (m.type) {
    case 'snapshot':
      return onSnapshot(s, m, now);
    case 'opened':
      return { ...newRound(s, m.roundId), phase: 'open', closesAtMs: m.closesAtMs };
    case 'accepted': {
      const updated = { ...s, balance: m.balance };
      if (m.roundId !== s.roundId) return updated;
      const bet: MyBet = {
        id: m.bet.id,
        area: m.bet.area,
        amount: m.bet.amount,
        state: 'accepted',
      };
      const known = s.bets.some((b) => b.id === bet.id);
      const bets = known ? s.bets.map((b) => (b.id === bet.id ? bet : b)) : [...s.bets, bet];
      const next = { ...updated, bets };
      // 不蓋掉正在顯示的提示：那可能是同時送出的另一注被拒。
      if (s.toast !== null && now < s.toast.until) return next;
      const verb = betAmounts(s, 'accepted')[bet.area] > 0 ? '加押' : '押';
      return say(next, `${AREA_NAME[bet.area]}${verb} ${fmt(bet.amount)}`, now);
    }
    case 'rejected': {
      const bet = s.bets.find((b) => b.id === m.betId);
      if (bet === undefined) return s;
      const bets = s.bets.filter((b) => b.id !== m.betId);
      return say({ ...s, bets }, rejectText(bet, m.reason), now, TOAST_LONG_MS);
    }
    case 'totals':
      return m.roundId === s.roundId ? { ...s, totals: m.totals } : s;
    case 'closed':
      return m.roundId === s.roundId ? takeBack({ ...s, phase: 'closing' }, now) : s;
    case 'dealt':
      return m.dealt.roundId === s.roundId
        ? takeBack({ ...s, phase: 'dealing', dealt: m.dealt }, now)
        : s;
    case 'result':
      if (m.roundId !== s.roundId) return s;
      return {
        ...s,
        phase: 'result',
        winner: m.winner,
        resultUntilMs: m.resultUntilMs,
        history: [...s.history, m.winner].slice(-HISTORY_MAX),
      };
    case 'my-result': {
      const updated = { ...s, balance: m.result.balance };
      return m.result.roundId === s.roundId ? { ...updated, mine: m.result } : updated;
    }
    case 'voided':
      if (m.roundId !== s.roundId) return s;
      return say(
        { ...s, phase: 'void', draft: NONE, bets: [] },
        '本局作廢，積分已退回',
        now,
        TOAST_LONG_MS,
      );
    case 'paused':
      return { ...takeBack(s, now), phase: 'paused', pauseReason: m.reason };
    case 'pong':
      return {
        ...s,
        clock: addSample(s.clock, m.clientTimeMs, now, m.serverTimeMs),
        lastPongAt: now,
      };
    case 'error':
      return s; // 關線前的最後一則；連線層看關線碼處理
  }
}

/** 現在為什麼不能下注。 */
function whyNot(s: GameState, now: number): string {
  if (s.conn !== 'open' || !s.synced) return '重新連線中，暫停下注';
  if (s.phase === 'paused') return '牌桌暫停中';
  if (s.phase === 'open' && msToCutoff(s, now) > 0) return '網路不穩，暫停下注';
  return '已經截止，等下一局';
}

function onPlace(s: GameState, area: Area, now: number): GameState {
  if (!canBet(s, now)) return say(s, whyNot(s, now), now);
  const already = betAmounts(s)[area] + s.draft[area];
  if (already + s.chip > LIMITS[area]) {
    return say(s, `${AREA_NAME[area]}一局最多押 ${fmt(LIMITS[area])}`, now);
  }
  if (s.chip > spendable(s)) return say(s, '積分不夠', now);
  return { ...s, draft: { ...s.draft, [area]: s.draft[area] + s.chip } };
}

function onAgain(s: GameState, now: number): GameState {
  const last = s.lastBets;
  if (last === null || !canBet(s, now)) return s;
  const base: GameState = { ...s, draft: NONE };
  const placed = betAmounts(base);
  const over = AREAS.find((a) => placed[a] + last[a] > LIMITS[a]);
  if (over !== undefined) return say(s, `${AREA_NAME[over]}一局最多押 ${fmt(LIMITS[over])}`, now);
  if (sum(last) > spendable(base)) return say(s, '積分不夠', now);
  return { ...base, draft: last };
}

function onConfirm(s: GameState, ids: Readonly<Record<Area, string>>, now: number): GameState {
  const sent: MyBet[] = outgoingBets(s, ids, now).map((b) => ({
    id: b.id,
    area: b.area,
    amount: b.amount,
    state: 'sending',
  }));
  return sent.length === 0 ? s : { ...s, draft: NONE, bets: [...s.bets, ...sent] };
}

export function reduce(s: GameState, ev: GameEvent): GameState {
  switch (ev.type) {
    case 'msg': {
      // 驗算紀錄另外記，不受畫面狀態的分支影響：每一則訊息都經過 trackRound。
      const next = onMsg(s, ev.msg, ev.now);
      return { ...next, rounds: trackRound(s.rounds, ev.msg) };
    }
    case 'conn': {
      const base: GameState = { ...s, conn: ev.conn, connNote: ev.note, synced: false };
      return ev.conn === 'open' ? base : takeBack(base, ev.now);
    }
    case 'tick': {
      const closed = s.phase === 'open' && s.synced && msToCutoff(s, ev.now) <= 0;
      const next = closed ? takeBack(s, ev.now) : s;
      return next.toast !== null && ev.now >= next.toast.until ? { ...next, toast: null } : next;
    }
    case 'chip':
      return { ...s, chip: ev.value };
    case 'place':
      return onPlace(s, ev.area, ev.now);
    case 'clear':
      return { ...s, draft: NONE };
    case 'again':
      return onAgain(s, ev.now);
    case 'confirm':
      return onConfirm(s, ev.ids, ev.now);
    case 'unsent': {
      const bets = s.bets.filter((b) => b.id !== ev.betId);
      return say({ ...s, bets }, '連線中斷，這注沒有送出', ev.now);
    }
  }
}
