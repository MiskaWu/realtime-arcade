// 由牌桌狀態算出畫面要顯示的東西（純函式）。ui 只照這個畫，不自己判斷規則。
import type { PauseReason, Phase } from '../shared/domain';
import { fmt } from '../shared/format';
import type { Area, Side } from '../shared/rules';
import { AREA_NAME, BET_WINDOW_MS, CHIPS, handPoint, LAST_CALL_MS, UNIT } from '../shared/rules';
import type { GameState } from './game';
import type { Show, ShownCard, Squeeze, Step } from './show';
import { atLeast, showOf } from './show';
import {
  acceptedTotal,
  betAmounts,
  canBet,
  draftTotal,
  isWeak,
  msToCutoff,
  netOf,
  resultText,
  showInput,
  toastText,
  sendingTotal,
  spendable,
} from './game';
import { serverNow } from './clock';
import type { PanelView } from './panel';
import { panelOf } from './panel';

/** 押注區上的一個籌碼標籤。 */
export interface ChipTag {
  /** back：和局退回本金（不算贏，不用金色）。 */
  readonly kind: 'placed' | 'draft' | 'sending' | 'won' | 'back' | 'lost';
  readonly text: string;
}

export interface AreaView {
  readonly chips: readonly ChipTag[];
  /** 全桌押在這一區的合計。 */
  readonly total: string;
  /** 亮、暗或正常。 */
  readonly look: 'on' | 'win' | 'dim';
  /** 全桌押在這一區的金額（結果演出算要不要飛籌碼）。 */
  readonly stake: number;
  /** 自己在這一區拿回的積分（含本金）；沒有就是 0。 */
  readonly back: number;
}

export type { ShownCard } from './show';

export interface Overlay {
  readonly title: string;
  readonly text: string;
  readonly action: { readonly kind: 'resume' | 'reload'; readonly text: string } | null;
}

export interface View {
  readonly phase: Phase;
  readonly net: 'ok' | 'weak' | 'recon';
  /** 截止前最後幾秒。 */
  readonly last: boolean;
  /** 中間顯示倒數。 */
  readonly counting: boolean;
  /** 倒數環剩下的比例 0–1。 */
  readonly ring: number;
  readonly winner: Area | null;
  readonly balance: string;
  /** 中間的大字：倒數秒數、階段或勝方。 */
  readonly center: string;
  readonly sub: string;
  readonly amount: string;
  /** 這局贏了（金色）。 */
  readonly up: boolean;
  readonly toast: string;
  readonly overlay: Overlay | null;
  readonly areas: Readonly<Record<Area, AreaView>>;
  readonly cards: Readonly<Record<Side, readonly ShownCard[]>>;
  readonly points: Readonly<Record<Side, string>>;
  /** 報點、天生（art-direction §6.1）。 */
  readonly calls: Show['calls'];
  readonly naturals: Show['naturals'];
  readonly squeeze: Squeeze | null;
  /** 結果演出到哪一步、這一步開始多久、時間倍數。 */
  readonly step: Step;
  readonly stepSince: number;
  readonly scale: number;
  readonly history: readonly Area[];
  /** 驗算面板與路單的入口（state/panel.ts）。 */
  readonly panel: PanelView;
  readonly canBet: boolean;
  readonly chip: number;
  readonly chipOn: readonly boolean[];
  readonly canClear: boolean;
  readonly canAgain: boolean;
  readonly main: { readonly text: string; readonly action: 'confirm' | 'refill' | 'skip' | null };
}

const PAUSE_TEXT: Readonly<Record<PauseReason, string>> = {
  draining: '正在更新版本，稍等一下會自動回來。測試版更新時積分會重設',
  maintenance: '維護中，暫時不開新局',
  internal: '出了點狀況，正在恢復，積分不受影響',
  'no-players': '馬上開始',
  unknown: '暫時不開新局',
};

function overlayOf(s: GameState): Overlay | null {
  switch (s.conn) {
    case 'connecting':
      return { title: '連線中', text: s.connNote, action: null };
    case 'reconnecting': {
      const placed = acceptedTotal(s);
      const keep = placed > 0 ? `已押的 ${fmt(placed)} 仍然有效，連上就會看到結果` : '';
      return {
        title: '重新連線中',
        text: s.connNote !== '' ? s.connNote : keep,
        action: null,
      };
    }
    case 'replaced':
      return {
        title: '在別的分頁開著',
        text: '同一個玩家一次只能在一個地方玩',
        action: { kind: 'resume', text: '在這裡繼續' },
      };
    case 'outdated':
      return {
        title: '有新版本',
        text: '重新整理就能繼續玩',
        action: { kind: 'reload', text: '重新整理' },
      };
    case 'open':
      if (!s.synced) return { title: '連線中', text: '', action: null };
      if (s.phase !== 'paused') return null;
      return { title: '牌桌暫停', text: PAUSE_TEXT[s.pauseReason], action: null };
  }
}

function pointText(cards: readonly ShownCard[]): string {
  const open = cards.filter((c) => c.face);
  return open.length === 0 ? '' : String(handPoint(open.map((c) => c.card)));
}

/** 自己在這一區拿回的積分（含本金）；結果還沒到就是 0。 */
function backOf(s: GameState, area: Area): number {
  if (s.phase !== 'result' || s.mine === null) return 0;
  return s.mine.returns.filter((b) => b.area === area).reduce((n, b) => n + b.returned, 0);
}

/**
 * 結果的籤照演出換（art-direction §6.1）：收的時候輸的換成「沒中」，派的時候贏的換成「拿回」。
 * 拿回不超過押注（和局退回）只寫「退回」，不用贏的顏色。
 */
function resultTags(s: GameState, area: Area, step: Step): ChipTag[] | null {
  if (s.phase !== 'result' || s.mine === null) return null;
  const mine = s.mine.returns.filter((b) => b.area === area);
  if (mine.length === 0) return null;
  const back = mine.reduce((n, b) => n + b.returned, 0);
  const stake = mine.reduce((n, b) => n + b.amount, 0);
  if (back === 0)
    return atLeast(step, 'collect') ? [{ kind: 'lost', text: `沒中 ${fmt(stake)}` }] : null;
  if (!atLeast(step, 'payout')) return null;
  if (back <= stake) return [{ kind: 'back', text: `退回 ${fmt(back)}` }];
  return [{ kind: 'won', text: `拿回 ${fmt(back)}（含本金）` }];
}

function chipTags(s: GameState, area: Area, step: Step): ChipTag[] {
  const done = resultTags(s, area, step);
  if (done !== null) return done;
  const tags: ChipTag[] = [];
  const placed = betAmounts(s, 'accepted')[area];
  const sending = betAmounts(s, 'sending')[area];
  const draft = s.draft[area];
  if (placed > 0) tags.push({ kind: 'placed', text: fmt(placed) });
  if (s.phase === 'result') return tags;
  if (sending > 0) tags.push({ kind: 'sending', text: `${fmt(sending)} 送出中` });
  const verb = placed + sending > 0 ? '加押' : '押';
  if (draft > 0) tags.push({ kind: 'draft', text: `${verb} ${fmt(draft)}` });
  return tags;
}

function lookOf(s: GameState, area: Area, stopped: boolean, winner: Area | null): AreaView['look'] {
  if (winner === null) return stopped ? 'dim' : 'on';
  if (winner === area) return 'win';
  return backOf(s, area) > 0 ? 'on' : 'dim';
}

/** stopped：該是下注的時候卻不能下注（網路不穩、斷線）。 */
function areaView(
  s: GameState,
  area: Area,
  stopped: boolean,
  show: Show,
  winner: Area | null,
): AreaView {
  const t = s.totals[area];
  return {
    chips: chipTags(s, area, show.step),
    total: t.players > 0 ? `全桌 ${fmt(t.players)} 人 ${fmt(t.amount)}` : '',
    look: lookOf(s, area, stopped, winner),
    stake: t.amount,
    back: backOf(s, area),
  };
}

function secondsUp(ms: number): string {
  return String(Math.max(0, Math.ceil(ms / 1_000)));
}

function centerOf(
  s: GameState,
  now: number,
  cutoffMs: number,
  show: Show,
): { center: string; sub: string } {
  switch (s.phase) {
    case 'open':
      if (cutoffMs <= 0) return { center: '已截止', sub: '' };
      if (!canBet(s, now)) return { center: '暫停下注', sub: isWeak(s, now) ? '網路不穩' : '' };
      return {
        center: secondsUp(cutoffMs),
        sub: cutoffMs <= LAST_CALL_MS ? '快截止' : '下注中',
      };
    case 'closing':
      return { center: '已截止', sub: '' };
    case 'dealing':
      return { center: '發牌中', sub: show.draw };
    case 'settling':
      return { center: '結算中', sub: '' };
    case 'result': {
      // 瞇牌還沒開：結果演出還沒開始，勝方先不講。
      if (show.step === 'none') return { center: '發牌中', sub: show.draw };
      if (s.winner === null) return { center: '結算中', sub: '' };
      const center = s.winner === 'T' ? '和局' : `${AREA_NAME[s.winner]}贏`;
      return { center, sub: s.mine === null && s.bets.length === 0 ? '這局沒押' : '' };
    }
    case 'void':
      return { center: '作廢', sub: '' };
    case 'paused':
      return { center: '暫停', sub: '' };
  }
}

function mainOf(s: GameState, now: number, cutoffMs: number, show: Show): View['main'] {
  const idle = (text: string): View['main'] => ({ text, action: null });
  if (s.conn !== 'open' || !s.synced) return idle('連線中');
  if (s.phase === 'result' && show.step !== 'none' && show.step !== 'done') {
    return { text: '略過', action: 'skip' };
  }
  if (s.balance < UNIT && s.bets.length === 0) {
    return { text: '重新領 10,000 積分', action: 'refill' };
  }
  switch (s.phase) {
    case 'open': {
      if (cutoffMs <= 0) return idle('停止下注');
      if (isWeak(s, now)) return idle('暫停下注');
      const draft = draftTotal(s);
      if (draft > 0) {
        const verb = s.bets.length > 0 ? '確認加押' : '確認下注';
        return { text: `${verb} ${fmt(draft)}`, action: 'confirm' };
      }
      if (sendingTotal(s) > 0) return idle('下注送出中');
      const placed = acceptedTotal(s);
      return idle(placed > 0 ? `已押 ${fmt(placed)}` : '點閒、莊或和');
    }
    case 'closing':
      return idle('停止下注');
    case 'dealing':
      return idle('發牌中');
    case 'settling':
      return idle('結算中');
    case 'result': {
      if (show.step === 'none') return idle('發牌中');
      const left = Math.max(1, Math.ceil((s.resultUntilMs - serverNow(s.clock, now)) / 1_000));
      return idle(`下一局 ${String(left)} 秒`);
    }
    case 'void':
      return idle('等下一局');
    case 'paused':
      return idle('牌桌暫停');
  }
}

export function viewOf(s: GameState, now: number): View {
  const cutoffMs = msToCutoff(s, now);
  const betting = s.phase === 'open' && cutoffMs > 0;
  const can = canBet(s, now);
  const show = showOf(showInput(s), serverNow(s.clock, now));
  // 籌碼到了（land）才算數：積分、結果字、路單最新一顆同時出現；之前積分先扣掉這局拿回的。
  const landed = s.phase !== 'result' || atLeast(show.step, 'land');
  const mine = s.phase === 'result' && landed ? s.mine : null;
  const pending =
    s.phase === 'result' && !landed && s.mine !== null
      ? s.mine.returns.reduce((n, b) => n + b.returned, 0)
      : 0;
  const winner = s.phase === 'result' && show.step !== 'none' ? s.winner : null;
  const spend = spendable(s);
  const stopped = betting && !can;
  return {
    // 介面已截止、伺服器還沒廣播時，畫面就當已截止。
    phase: s.phase === 'open' && !betting ? 'closing' : s.phase,
    net: s.conn !== 'open' || !s.synced ? 'recon' : isWeak(s, now) ? 'weak' : 'ok',
    last: can && cutoffMs <= LAST_CALL_MS,
    counting: can,
    ring: can ? Math.min(1, cutoffMs / BET_WINDOW_MS) : 0,
    winner,
    balance: fmt(s.balance - pending),
    ...centerOf(s, now, cutoffMs, show),
    amount: mine !== null && mine.returns.length > 0 ? resultText(mine) : '',
    up: mine !== null && netOf(mine) > 0,
    toast: toastText(s.toast, now),
    overlay: overlayOf(s),
    areas: {
      P: areaView(s, 'P', stopped, show, winner),
      B: areaView(s, 'B', stopped, show, winner),
      T: areaView(s, 'T', stopped, show, winner),
    },
    cards: show.cards,
    points: { P: pointText(show.cards.P), B: pointText(show.cards.B) },
    calls: show.calls,
    naturals: show.naturals,
    squeeze: show.squeeze,
    step: show.step,
    stepSince: show.stepSince,
    scale: show.scale,
    history: landed ? s.history : s.history.slice(0, -1),
    panel: panelOf(s),
    canBet: can,
    chip: s.chip,
    chipOn: CHIPS.map((c) => can && c <= spend),
    canClear: can && draftTotal(s) > 0,
    canAgain: can && s.lastBets !== null && draftTotal(s) === 0,
    main: mainOf(s, now, cutoffMs, show),
  };
}
