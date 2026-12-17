// 驗算面板（設計稿 games/baccarat/docs/design/verify-drafts.html「A＋B 建議的混搭」，擁有者 2026-12-15 拍板）：
// 頂列「紀錄」打開最近的局；路單打開剛開完牌的那一局；按「驗算這一局」才驗；四項各一行、算式收起，不符的排前面並列出差在哪。
// 純函式：面板的狀態（開著哪一局、展開了什麼、各局驗算的結果）與畫面模型。驗算本身是非同步的，由 app 呼叫 verifyRound 再把結果送回來。
import { fmt } from '../shared/format';
import type { Side } from '../shared/rules';
import type { Show } from './show';
import type { CardCompare, Diff, Mark, RoundRecord, VerifyKey, VerifyReport } from './verify';
import { winText } from './verify';

/** 驗算失敗的原因：瀏覽器沒有 Web Crypto（不是 https 開的），或其他錯誤。 */
export type FailWhy = 'no-crypto' | 'error';

/** 一局最後一次驗算：以哪一份紀錄為準（之後紀錄變了，這個結果就不算數）。 */
interface Run {
  readonly record: RoundRecord;
  readonly busy: boolean;
  readonly report: VerifyReport | null;
  readonly failed: FailWhy | null;
}

export interface PanelState {
  readonly open: boolean;
  /** 打開的那一局；null 是清單。 */
  readonly roundId: string | null;
  /** 展開了算式的項目（只對打開的那一局）。 */
  readonly calc: readonly VerifyKey[];
  /** 「看種子與承諾」展開了沒。 */
  readonly seeds: boolean;
  readonly runs: readonly Run[];
}

export const initialPanel: PanelState = {
  open: false,
  roundId: null,
  calc: [],
  seeds: false,
  runs: [],
};

export type PanelEvent =
  | { readonly type: 'open' | 'close' | 'back' | 'seeds' }
  | { readonly type: 'pick'; readonly roundId: string }
  | { readonly type: 'calc'; readonly key: VerifyKey }
  | { readonly type: 'run'; readonly record: RoundRecord }
  | { readonly type: 'done'; readonly record: RoundRecord; readonly report: VerifyReport }
  | { readonly type: 'failed'; readonly record: RoundRecord; readonly why: FailWhy };

/** 畫面能送的面板事件（驗算的開始與結果由 app 送）。 */
export type PanelAsk = Extract<
  PanelEvent,
  { readonly type: 'open' | 'close' | 'back' | 'seeds' | 'pick' | 'calc' }
>;

const runOf = (p: PanelState, roundId: string): Run | undefined =>
  p.runs.find((r) => r.record.roundId === roundId);

function putRun(p: PanelState, rounds: readonly RoundRecord[], run: Run): PanelState {
  // 只留還在紀錄裡的局（紀錄最多 60 局，舊的被擠掉時這裡跟著丟）。
  const kept = p.runs.filter(
    (r) =>
      r.record.roundId !== run.record.roundId && rounds.some((x) => x.roundId === r.record.roundId),
  );
  return { ...p, runs: [...kept, run] };
}

export function reducePanel(
  p: PanelState,
  rounds: readonly RoundRecord[],
  ev: PanelEvent,
): PanelState {
  switch (ev.type) {
    case 'open':
      return { ...p, open: true, roundId: null };
    case 'close':
      return { ...p, open: false };
    case 'back':
      return { ...p, roundId: null };
    case 'pick': {
      const known = rounds.some((r) => r.roundId === ev.roundId);
      return { ...p, open: true, roundId: known ? ev.roundId : null, calc: [], seeds: false };
    }
    case 'seeds':
      return { ...p, seeds: !p.seeds };
    case 'calc':
      return {
        ...p,
        calc: p.calc.includes(ev.key) ? p.calc.filter((k) => k !== ev.key) : [...p.calc, ev.key],
      };
    case 'run':
      return {
        ...putRun(p, rounds, { record: ev.record, busy: true, report: null, failed: null }),
        calc: [],
      };
    case 'done':
    case 'failed': {
      // 送出後紀錄又變了（另一次驗算蓋過去）：晚到的舊結果不收。
      if (runOf(p, ev.record.roundId)?.record !== ev.record) return p;
      const run: Run =
        ev.type === 'done'
          ? { record: ev.record, busy: false, report: ev.report, failed: null }
          : { record: ev.record, busy: false, report: null, failed: ev.why };
      return putRun(p, rounds, run);
    }
  }
}

/** 局號的最後一段是流水號（伺服器的「桌號-流水號」）；認不得就照原樣。 */
export function roundLabel(roundId: string): string {
  const n = /-(\d+)$/.exec(roundId)?.[1];
  return `第 ${n ?? roundId} 局`;
}

const MARK_TEXT: Readonly<Record<Exclude<Mark, 'part'>, string>> = { ok: '相符', ng: '不符' };

/**
 * 部分相符的標記字照是哪一項：發牌後才進桌是「進桌後相符」；沒收到發牌或公布的勝負（多半是斷線重連時錯過）是
 * 「缺資料」，驗不了、不判不符；結算還沒到是「結算未到」。
 */
const PART_TEXT: Readonly<Record<VerifyKey, string>> = {
  commit: '進桌後相符',
  deal: '缺資料',
  outcome: '缺資料',
  settle: '結算未到',
};
/** 整局部分相符時標哪一個：缺資料最要緊，其次進桌後相符，最後結算未到。 */
const PART_ORDER: readonly VerifyKey[] = ['deal', 'outcome', 'commit', 'settle'];

function markText(mark: Mark, key: VerifyKey): string {
  return mark === 'part' ? PART_TEXT[key] : MARK_TEXT[mark];
}

function reportMarkText(r: VerifyReport): string {
  if (r.mark !== 'part') return MARK_TEXT[r.mark];
  const key = PART_ORDER.find((k) => r.items.some((i) => i.key === k && i.mark === 'part'));
  return PART_TEXT[key ?? 'settle'];
}

/** 這局自己的輸贏，和設計稿同一套字。 */
function netText(r: RoundRecord): string {
  const returns = r.returns;
  if (returns === null) return r.bets.length === 0 ? '沒押' : '結算未到';
  if (returns.length === 0) return '沒押';
  const staked = returns.reduce((n, b) => n + b.amount, 0);
  const back = returns.reduce((n, b) => n + b.returned, 0);
  if (r.voided) return `退回 ${fmt(back)}`;
  const net = back - staked;
  if (net > 0) return `你 +${fmt(net)}`;
  return net < 0 ? `你 −${fmt(-net)}` : '不輸不贏';
}

function resultOf(r: RoundRecord): string {
  if (r.voided) return '作廢';
  if (r.seed === null) return '進行中';
  const d = r.dealt;
  const w = r.winner ?? d?.winner ?? null;
  if (d === null || w === null) return '已開牌';
  return winText(w, d.playerPoints, d.bankerPoints);
}

/** 目前的結果還算不算數：紀錄在驗算之後沒有變。 */
function liveRun(p: PanelState, r: RoundRecord): Run | null {
  const run = runOf(p, r.roundId);
  return run?.record === r ? run : null;
}

export interface RowView {
  readonly roundId: string;
  readonly label: string;
  readonly result: string;
  readonly net: string;
  readonly status: string;
  /** wait：還不能驗；ready：可以驗；ok／part／ng：驗過的結果。 */
  readonly tone: 'wait' | 'ready' | Mark;
}

function rowOf(p: PanelState, r: RoundRecord): RowView {
  const base = {
    roundId: r.roundId,
    label: roundLabel(r.roundId),
    result: resultOf(r),
    net: netText(r),
  };
  if (r.seed === null) return { ...base, net: '', status: '開牌後可驗算', tone: 'wait' };
  const report = liveRun(p, r)?.report ?? null;
  if (report !== null) return { ...base, status: reportMarkText(report), tone: report.mark };
  const noResult = r.returns === null && r.bets.length > 0 && !r.voided;
  return { ...base, status: noResult ? '結算未到' : '可驗算', tone: 'ready' };
}

export interface ItemView {
  readonly key: VerifyKey;
  readonly name: string;
  readonly mark: Mark;
  readonly markText: string;
  /** 一行的短句；不符時說哪裡不同。 */
  readonly head: string;
  readonly diffs: readonly Diff[];
  readonly compare: CardCompare | null;
  /** 「看怎麼算」：相符時另附完整的那句結論；沒有算式的項目是 null。 */
  readonly calc: {
    readonly open: boolean;
    readonly note: string;
    readonly lines: readonly string[];
  } | null;
}

export interface DetailView {
  readonly roundId: string;
  readonly label: string;
  readonly past: string;
  /** 還沒開牌：種子還沒公開，不能驗。 */
  readonly pending: boolean;
  /**
   * 兩手牌。開完的局是整手與公布的結果；牌桌正在演的局只有已經翻開的牌與它們的點數（一張都沒有的那邊是空字串），
   * note 是空字串。作廢或一張都還沒翻開是 null。
   */
  readonly hands: {
    readonly cards: Readonly<Record<Side, readonly number[]>>;
    readonly points: Readonly<Record<Side, string>>;
    readonly note: string;
  } | null;
  readonly voidNote: string | null;
  readonly canRun: boolean;
  readonly busy: boolean;
  readonly runText: string;
  readonly hint: string;
  readonly verdict: {
    readonly mark: Mark;
    readonly markText: string;
    readonly text: string;
  } | null;
  readonly items: readonly ItemView[];
  readonly seeds: {
    readonly open: boolean;
    readonly rows: readonly { readonly label: string; readonly value: string }[];
  };
}

const HINT_RUN = '用公開的種子在這個瀏覽器重算，和畫面上看到的逐項比對。';
const HINT_PENDING = '開牌後伺服器才公開種子，到時就能驗算這一局。';
const HINT_STALE = '驗算之後這局又收到新的訊息，剛才的結果不算數，請再驗算一次。';
const HINT_FAILED: Readonly<Record<FailWhy, string>> = {
  'no-crypto':
    '這個瀏覽器不讓網頁用加密功能（Web Crypto），通常是因為不是用 https 開的；換成 https 的網址就能驗算。',
  error: '驗算時出了錯，請再驗算一次。',
};

function itemView(p: PanelState, i: VerifyReport['items'][number]): ItemView {
  return {
    key: i.key,
    name: i.title,
    mark: i.mark,
    markText: markText(i.mark, i.key),
    head: i.brief,
    diffs: i.ok ? [] : i.diffs,
    compare: i.compare,
    calc:
      i.details.length === 0
        ? null
        : { open: p.calc.includes(i.key), note: i.ok ? i.summary : '', lines: i.details },
  };
}

/** 牌桌上已經翻開的牌；一張都沒有就不畫。 */
function openHands(show: TableShow): DetailView['hands'] {
  const open = (s: Side): number[] => show.cards[s].filter((c) => c.face).map((c) => c.card);
  const cards = { P: open('P'), B: open('B') };
  return cards.P.length + cards.B.length === 0 ? null : { cards, points: show.points, note: '' };
}

function fullHands(r: RoundRecord): DetailView['hands'] {
  const d = r.dealt;
  const w = r.winner ?? d?.winner ?? null;
  if (d === null || r.voided || w === null) return null;
  const side = (s: Side): number[] => d.cards.filter((c) => c.side === s).map((c) => c.card);
  return {
    cards: { P: side('P'), B: side('B') },
    points: { P: String(d.playerPoints), B: String(d.bankerPoints) },
    note: `公布 ${winText(w, d.playerPoints, d.bankerPoints)}・${netText(r)}`,
  };
}

function detailOf(p: PanelState, r: RoundRecord, hands: DetailView['hands']): DetailView {
  const pending = r.seed === null;
  const run = runOf(p, r.roundId) ?? null;
  const live = run?.record === r ? run : null;
  const report = live?.report ?? null;
  const busy = live?.busy ?? false;
  let hint = pending ? HINT_PENDING : HINT_RUN;
  if (live !== null && live.failed !== null) hint = HINT_FAILED[live.failed];
  else if (run !== null && live === null) hint = HINT_STALE;
  return {
    roundId: r.roundId,
    label: roundLabel(r.roundId),
    past: pending ? '還在進行' : '過去的局，不是現在的牌桌',
    pending,
    hands,
    voidNote: r.voided ? '這局作廢，沒有開牌；押的注全數退回。' : null,
    canRun: !pending && !busy,
    busy,
    runText: busy ? '驗算中…' : report === null ? '驗算這一局' : '再驗算一次',
    hint,
    verdict:
      report === null
        ? null
        : { mark: report.mark, markText: reportMarkText(report), text: report.verdict },
    items: report === null ? [] : report.items.map((i) => itemView(p, i)),
    seeds: {
      open: p.seeds || pending,
      rows: [
        { label: '局號', value: r.roundId },
        { label: `承諾（${r.commitEarly ? '押注前' : '進桌時'}收到）`, value: r.commit },
        { label: '種子（開牌後公開）', value: r.seed ?? '開牌後公開' },
      ],
    },
  };
}

export interface PanelView {
  readonly open: boolean;
  /** 清單，新的在上；打開一局時是 null。 */
  readonly list: readonly RowView[] | null;
  readonly detail: DetailView | null;
  /** 按路單打開的局：最近一局開過牌的；還沒看過開牌是 null。 */
  readonly road: { readonly roundId: string; readonly label: string } | null;
}

/** 牌桌這一局演到哪（state/show.ts）。 */
type TableShow = Pick<Show, 'cards' | 'points' | 'landed'>;

/**
 * 面板的畫面模型；紀錄在 GameState.rounds，面板狀態在 GameState.panel，牌桌這一局（roundId）演到哪在 show。
 * 紀錄不早於牌桌（art-direction §6.1 原則 4）：籌碼到了之前，這一局的紀錄先遮成還沒開牌的樣子，
 * 清單、內容、驗算、路單都只讀遮過的；牌桌上已經翻開的牌另外畫。
 */
export function panelOf(
  s: {
    readonly panel: PanelState;
    readonly rounds: readonly RoundRecord[];
    readonly roundId: string;
  },
  show: TableShow,
): PanelView {
  const p = s.panel;
  const onTable = (r: RoundRecord): boolean => r.roundId === s.roundId && !show.landed;
  const rounds = s.rounds.map((r) =>
    onTable(r) ? { ...r, dealt: null, winner: null, seed: null, returns: null } : r,
  );
  const done = [...rounds].reverse().find((r) => r.seed !== null && !r.voided && r.winner !== null);
  const road =
    done === undefined
      ? null
      : { roundId: done.roundId, label: `驗算剛開完牌的${roundLabel(done.roundId)}` };
  if (!p.open) return { open: false, list: null, detail: null, road };
  const r = p.roundId === null ? undefined : rounds.find((x) => x.roundId === p.roundId);
  if (r !== undefined) {
    const hands = onTable(r) ? openHands(show) : fullHands(r);
    return { open: true, list: null, detail: detailOf(p, r, hands), road };
  }
  return { open: true, list: [...rounds].reverse().map((x) => rowOf(p, x)), detail: null, road };
}

/** 打開的那一局的紀錄（app 按「驗算這一局」時拿去驗）。 */
export function selectedRecord(s: {
  readonly panel: PanelState;
  readonly rounds: readonly RoundRecord[];
}): RoundRecord | null {
  const id = s.panel.roundId;
  if (!s.panel.open || id === null) return null;
  return s.rounds.find((r) => r.roundId === id) ?? null;
}
