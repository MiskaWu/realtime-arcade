// 一局的演出時間軸（art-direction §6.1）：純函式，時間一律是伺服器毫秒，由呼叫端傳入。
import type { Dealt, Phase } from '../shared/domain';
import type { Side } from '../shared/rules';
import { DEAL_FIRST_FOUR_MS, handPoint } from '../shared/rules';

/** 演出參數（art-direction §6.1 的參數表照抄；show.test.ts 讀那張表比對）。演出用，不影響牌、勝負與派彩。 */
export const SHOW = {
  DEAL_GAP: 150,
  SLIDE: 300,
  PAIR_GAP: 400,
  BANKER_GAP: 300,
  CALL_DELAY: 300,
  CALL_SHOW: 900,
  THIRD_BACK: 1_000,
  SQUEEZE_LIMIT: 2_500,
  SQUEEZE_HOLD: 1_500,
  SQUEEZE_SETTLE: 500,
  STEP_COLLECT: 500,
  STEP_PAYOUT: 1_100,
  STEP_HOME: 1_700,
  STEP_LAND: 2_200,
  STEP_DONE: 2_600,
  END_MARGIN: 300,
  MIN_SCALE: 0.35,
  STOP_BANNER: 900,
} as const;

/** 本機記下的演出輸入（伺服器毫秒）。 */
export interface ShowState {
  readonly roundId: string;
  /** 這局的發牌是這條連線即時收到的；快照帶來的局不演（重連不補播）。 */
  readonly live: boolean;
  /** 決定勝負的那張補牌，牌背發出後、翻牌時刻前按住了牌。 */
  readonly armedAt: number | null;
  /** 瞇牌掀開（掀到底或按「直接開」）。 */
  readonly openAt: number | null;
  /** 結果演出中按了「略過」。 */
  readonly skipAt: number | null;
  /** 結果訊息到達。 */
  readonly resultAt: number | null;
}

export const noShow: ShowState = {
  roundId: '',
  live: false,
  armedAt: null,
  openAt: null,
  skipAt: null,
  resultAt: null,
};

export interface ShownCard {
  readonly card: number;
  /** false 是牌背。 */
  readonly face: boolean;
  /** 現在這個樣子（牌背或牌面）出現多久了；動畫從這裡接著播，重畫不會重播。 */
  readonly since: number;
}

/** 結果演出的步驟，照順序。 */
export const STEPS = ['none', 'win', 'collect', 'payout', 'home', 'land', 'done'] as const;
export type Step = (typeof STEPS)[number];

export interface Squeeze {
  readonly side: Side;
  readonly card: number;
  /** offer：牌背放大在中欄，按住就是要瞇；peek：瞇牌中。 */
  readonly state: 'offer' | 'peek';
  /** 離自動開還有多久。 */
  readonly left: number;
}

export interface Show {
  readonly cards: Readonly<Record<Side, readonly ShownCard[]>>;
  /** 兩邊翻開的牌算出的點數；一張都還沒翻開是空字串。 */
  readonly points: Readonly<Record<Side, string>>;
  /**
   * 籌碼到了沒有（發牌中、結算中、結果演到 land 之前都還沒）。這局的勝負、積分、路單最新一顆、
   * 「紀錄」裡的整局都以它為準，不各自判斷（§6.1 原則 4）。
   */
  readonly landed: boolean;
  /** 報點：「閒 9 點」，沒有就是空字串。 */
  readonly calls: Readonly<Record<Side, string>>;
  /** 「天生 9」，沒有就是空字串。 */
  readonly naturals: Readonly<Record<Side, string>>;
  /** 說明誰補牌。 */
  readonly draw: string;
  readonly squeeze: Squeeze | null;
  readonly step: Step;
  /** 現在這一步開始多久了。 */
  readonly stepSince: number;
  /** 結果演出的時間倍數（壓縮時小於 1）。 */
  readonly scale: number;
}

/** 算演出要的牌桌狀態。 */
export interface ShowInput {
  readonly phase: Phase;
  readonly dealt: Dealt | null;
  readonly show: ShowState;
  /** 自己在本局有被接受的注（瞇牌只給有注的人）。 */
  readonly hasBet: boolean;
  readonly resultUntilMs: number;
}

export function atLeast(step: Step, target: Step): boolean {
  return STEPS.indexOf(step) >= STEPS.indexOf(target);
}

/** 一張牌的時刻表：牌背出現、翻成牌面（瞇牌另算）。 */
interface Planned {
  readonly card: number;
  readonly side: Side;
  readonly reveal: number;
  readonly back: number;
  readonly face: number;
}

/** 前四張的發牌順序（game-rules §3）：閒、莊、閒、莊。 */
const FIRST_FOUR: readonly Side[] = ['P', 'B', 'P', 'B'];

/**
 * 發牌的時刻表（§6.1）：四張牌背從發牌開始每張隔 DEAL_GAP 發出；即時收到的局先翻閒家兩張、再翻莊家，
 * 每張都不早於自己的翻牌時刻；補牌的牌背在翻牌時刻前 THIRD_BACK、而且前一張翻開並報完點（CALL_DELAY）之後才發出。
 */
function plan(d: Dealt, live: boolean): Planned[] {
  const cs = d.cards;
  const start = (cs[0]?.revealAtMs ?? 0) - DEAL_FIRST_FOUR_MS;
  const face = cs.map((c) => c.revealAtMs);
  const reorder = live && cs.length >= 4 && FIRST_FOUR.every((side, i) => cs[i]?.side === side);
  if (reorder) {
    const r = (i: number): number => cs[i]?.revealAtMs ?? 0;
    face[2] = r(2);
    face[0] = Math.max(r(0), r(2) - SHOW.PAIR_GAP);
    face[1] = Math.max(r(1), face[2] + SHOW.PAIR_GAP);
    face[3] = Math.max(r(3), face[1] + SHOW.BANKER_GAP);
  }
  const out: Planned[] = [];
  let prev = -Infinity;
  cs.forEach((c, i) => {
    const initial = i < FIRST_FOUR.length;
    const f = initial ? (face[i] ?? c.revealAtMs) : Math.max(c.revealAtMs, prev);
    const back = initial
      ? Math.min(start + i * SHOW.DEAL_GAP, c.revealAtMs)
      : Math.min(Math.max(c.revealAtMs - SHOW.THIRD_BACK, prev + SHOW.CALL_DELAY), f);
    out.push({ card: c.card, side: c.side, reveal: c.revealAtMs, back, face: f });
    prev = Math.max(prev, f);
  });
  return out;
}

/** 瞇牌的判斷：決定勝負的那張（本局最後一張，而且有補牌）、能不能瞇、有沒有要瞇、什麼時候開。 */
interface Decider {
  readonly p: Planned;
  readonly armed: boolean;
  /** 開的時刻：要瞇的是掀開、直接開或自動開，不早於翻牌時刻；不瞇的是翻牌時刻。 */
  readonly open: number;
}

function deciderOf(s: ShowInput, cards: readonly Planned[]): Decider | null {
  const p = cards.length > FIRST_FOUR.length ? cards[cards.length - 1] : undefined;
  if (p === undefined || !s.show.live || !s.hasBet) return null;
  const at = s.show.armedAt;
  const armed = at !== null && at >= p.back && at < p.reveal;
  const limit = p.reveal + SHOW.SQUEEZE_LIMIT;
  const open = armed ? Math.max(p.reveal, Math.min(s.show.openAt ?? limit, limit)) : p.reveal;
  return { p, armed, open };
}

const NAMES: Readonly<Record<Side, string>> = { P: '閒', B: '莊' };
const points = (cards: readonly Planned[]): number => handPoint(cards.map((c) => c.card));

/** 報點：一方的頭兩張翻完、之後每張補牌翻開，各報一次。 */
interface Call {
  readonly side: Side;
  readonly at: number;
  /** 報的時候這一方有幾張牌面。 */
  readonly count: number;
  readonly text: string;
}

function callsOf(cards: readonly Planned[], faceOf: (p: Planned) => number): Call[] {
  const out: Call[] = [];
  for (const side of ['P', 'B'] as const) {
    const mine = cards.filter((c) => c.side === side);
    for (let n = 2; n <= mine.length; n++) {
      const shown = mine.slice(0, n);
      out.push({
        side,
        at: Math.max(...shown.map(faceOf)) + SHOW.CALL_DELAY,
        count: n,
        text: `${NAMES[side]} ${String(points(shown))} 點`,
      });
    }
  }
  return out;
}

/** 說明誰補：補牌的牌背發出時，只說已經翻開的點數。 */
function drawText(cards: readonly Planned[], i: number): string {
  const two = (side: Side): number => points(cards.slice(0, 4).filter((c) => c.side === side));
  if (i === 4 && cards[4]?.side === 'P') return `閒 ${String(two('P'))} 點，補牌`;
  if (i === 4) return `閒 ${String(two('P'))} 點停牌，莊 ${String(two('B'))} 點補牌`;
  return `莊 ${String(two('B'))} 點，補牌`;
}

/** 結果演出：開始的時刻、時間倍數（壓縮時小於 1，跳到最後是 0）。 */
function resultTiming(s: ShowInput, dec: Decider | null): { start: number; span: number } {
  const start = Math.max(
    s.show.resultAt ?? -Infinity,
    dec?.armed === true ? dec.open + SHOW.SQUEEZE_SETTLE : -Infinity,
  );
  const room = s.resultUntilMs - SHOW.END_MARGIN - start;
  const span =
    room >= SHOW.STEP_DONE ? SHOW.STEP_DONE : room >= SHOW.STEP_DONE * SHOW.MIN_SCALE ? room : 0;
  return { start, span };
}

/** 各步驟從結果開始算起的時刻（STEP_DONE 為 1 的比例）。 */
const STEP_AT: Readonly<Record<Exclude<Step, 'none'>, number>> = {
  win: 0,
  collect: SHOW.STEP_COLLECT,
  payout: SHOW.STEP_PAYOUT,
  home: SHOW.STEP_HOME,
  land: SHOW.STEP_LAND,
  done: SHOW.STEP_DONE,
};

function stepOf(
  s: ShowInput,
  dec: Decider | null,
  at: number,
): { step: Step; since: number; scale: number } {
  const none = { step: 'none' as const, since: 0, scale: 1 };
  if (s.phase !== 'result') return none;
  const done = { step: 'done' as const, since: 0, scale: 1 };
  if (!s.show.live) return done;
  const { start, span } = resultTiming(s, dec);
  if (start === -Infinity) return done;
  // 略過只跳過結果演出：結果還沒開始（瞇牌還沒開）時不算，瞇牌的那張不會被跳過。
  if (at < start) return none;
  if (s.show.skipAt !== null && at >= s.show.skipAt) return done;
  let step: Step = 'win';
  let since = at - start;
  for (const [name, off] of Object.entries(STEP_AT) as [Exclude<Step, 'none'>, number][]) {
    const t = start + (off * span) / SHOW.STEP_DONE;
    if (at >= t) {
      step = name;
      since = at - t;
    }
  }
  return { step, since, scale: span / SHOW.STEP_DONE };
}

function landedOf(phase: Phase, step: Step): boolean {
  if (phase === 'dealing' || phase === 'settling') return false;
  return phase !== 'result' || atLeast(step, 'land');
}

function pointText(cards: readonly ShownCard[]): string {
  const open = cards.filter((c) => c.face);
  return open.length === 0 ? '' : String(handPoint(open.map((c) => c.card)));
}

export function showOf(s: ShowInput, at: number): Show {
  const cards = s.dealt === null ? [] : plan(s.dealt, s.show.live);
  const dec = deciderOf(s, cards);
  const ended = s.phase === 'settling' || s.phase === 'result';
  const faceOf = (p: Planned): number => (dec !== null && p === dec.p ? dec.open : p.face);
  const offer = dec !== null && s.phase === 'dealing' && at >= dec.p.back && at < dec.p.reveal;
  const peek = dec?.armed === true && at >= dec.p.reveal && at < dec.open;
  const shown: Record<Side, ShownCard[]> = { P: [], B: [] };
  for (const p of cards) {
    if (dec !== null && p === dec.p && (offer || peek)) continue;
    const f = faceOf(p);
    const squeezing = dec !== null && p === dec.p && dec.armed;
    const face = at >= f || (ended && !squeezing);
    if (!face && at < p.back && !ended) continue;
    shown[p.side].push({ card: p.card, face, since: Math.max(0, at - (face ? f : p.back)) });
  }
  const calls = { P: '', B: '' };
  for (const c of callsOf(cards, faceOf)) {
    const count = shown[c.side].filter((x) => x.face).length;
    if (at >= c.at && at < c.at + SHOW.CALL_SHOW && count === c.count) calls[c.side] = c.text;
  }
  const naturals = { P: '', B: '' };
  if (cards.length === FIRST_FOUR.length) {
    for (const c of callsOf(cards, faceOf)) {
      const pts = points(cards.filter((x) => x.side === c.side));
      if (pts >= 8 && at >= c.at) naturals[c.side] = `天生 ${String(pts)}`;
    }
  }
  const { step, since, scale } = stepOf(s, dec, at);
  let draw = '';
  if (step === 'none') {
    cards.forEach((p, i) => {
      if (i >= FIRST_FOUR.length && at >= p.back) draw = drawText(cards, i);
    });
  }
  const squeeze: Squeeze | null =
    dec !== null && (offer || peek)
      ? {
          side: dec.p.side,
          card: dec.p.card,
          state: offer ? 'offer' : 'peek',
          left: dec.p.reveal + SHOW.SQUEEZE_LIMIT - at,
        }
      : null;
  return {
    cards: shown,
    points: { P: pointText(shown.P), B: pointText(shown.B) },
    landed: landedOf(s.phase, step),
    calls,
    naturals,
    draw,
    squeeze,
    step,
    stepSince: since,
    scale,
  };
}

/** 收到即時的發牌訊息。 */
export function dealtLive(roundId: string): ShowState {
  return { ...noShow, roundId, live: true };
}

/** 收到結果訊息：只記本局、即時的那一次。 */
export function resultArrived(show: ShowState, roundId: string, at: number): ShowState {
  if (show.roundId !== roundId || !show.live || show.resultAt !== null) return show;
  return { ...show, resultAt: at };
}

/** 按住決定勝負的那張補牌：牌背發出後、翻牌時刻前按住才算要瞇。 */
export function squeezeHold(s: ShowInput, at: number): ShowState {
  if (s.dealt === null || s.show.armedAt !== null) return s.show;
  const dec = deciderOf(s, plan(s.dealt, s.show.live));
  if (dec === null || at < dec.p.back || at >= dec.p.reveal) return s.show;
  return { ...s.show, armedAt: at };
}

/** 瞇牌掀到底或按「直接開」。 */
export function squeezeOpen(s: ShowInput, at: number): ShowState {
  if (s.show.armedAt === null || s.show.openAt !== null) return s.show;
  return { ...s.show, openAt: at };
}

/** 結果演出中按「略過」：還沒開始或已經演完時不算。 */
export function skipShow(s: ShowInput, at: number): ShowState {
  const step = showOf(s, at).step;
  if (s.show.skipAt !== null || step === 'none' || step === 'done') return s.show;
  return { ...s.show, skipAt: at };
}
