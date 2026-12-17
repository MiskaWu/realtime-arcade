// 驗算面板（設計稿 games/baccarat/docs/design/verify-drafts.html「A＋B 建議的混搭」，擁有者 2026-12-15 拍板）：
// 頂列「紀錄」打開最近的局、點路單的珠直接打開那一局；按「驗算這一局」才驗；四項各一行、算式收起、不符的排前面並列出差在哪。
// 這裡驗面板的狀態與它算出的畫面模型，不碰 DOM。
import { describe, expect, it } from 'vitest';
import raw from '../../../shared/testdata/deal_vectors.json';
import type { Dealt, MyResult, ServerMsg, SnapshotMsg } from '../shared/domain';
import type { Area, Side } from '../shared/rules';
import type { GameState } from './game';
import { initialState, reduce } from './game';
import type { PanelEvent, PanelView } from './panel';
import { roundLabel } from './panel';
import type { RoundRecord } from './verify';
import { deal, fromHex, play, returnOf, verifyRound } from './verify';
import type { View } from './view';
import { viewOf } from './view';

const vector = (raw as { vectors: { seed: string; commit: string }[] }).vectors[0];
if (vector === undefined) throw new Error('沒有向量');
const { seed, commit } = vector;

async function dealtOf(roundId: string): Promise<Dealt> {
  const cards = await deal(fromHex(seed));
  const hand = play(cards);
  const sides: Area[] = ['P', 'B', 'P', 'B'];
  if (hand.player.length === 3) sides.push('P');
  if (hand.banker.length === 3) sides.push('B');
  return {
    roundId,
    cards: sides.map((side, i) => ({
      card: cards[i] ?? -1,
      side: side as 'P' | 'B',
      revealAtMs: 0,
    })),
    winner: hand.winner,
    playerPoints: hand.playerPoint,
    bankerPoints: hand.bankerPoint,
  };
}

/** 開過的一局，押莊 100；returns 給 null 就是結算還沒到。 */
async function played(roundId: string, opts: { returns?: boolean } = {}): Promise<RoundRecord> {
  const dealt = await dealtOf(roundId);
  const bets = [{ id: `${roundId}-b`, area: 'B' as const, amount: 100 }];
  return {
    roundId,
    commit,
    commitEarly: true,
    dealt,
    winner: dealt.winner,
    seed,
    voided: false,
    bets,
    returns:
      opts.returns === false
        ? null
        : bets.map((b) => ({
            betId: b.id,
            area: b.area,
            amount: b.amount,
            returned: returnOf(b.area, b.amount, dealt.winner),
          })),
  };
}

const pending = (roundId: string): RoundRecord => ({
  roundId,
  commit: 'ab'.repeat(32),
  commitEarly: true,
  dealt: null,
  winner: null,
  seed: null,
  voided: false,
  bets: [],
  returns: null,
});

const withRounds = (rounds: readonly RoundRecord[]): GameState => ({ ...initialState, rounds });
const panel = (s: GameState, ev: PanelEvent): GameState => reduce(s, { type: 'panel', ev });
/** 玩家看到的面板：和牌桌同一份畫面模型，一起算出來。 */
const panelOf = (s: GameState): PanelView => viewOf(s, 0).panel;

describe('局號', () => {
  it('取最後一段的流水號；認不得就照原樣', () => {
    expect(roundLabel('t1-ab12cd34-412')).toBe('第 412 局');
    expect(roundLabel('weird')).toBe('第 weird 局');
  });
});

describe('打開與關閉', () => {
  it('一開始關著；頂列「紀錄」打開清單，關閉就關', async () => {
    let s = withRounds([await played('t1-x-1')]);
    expect(panelOf(s).open).toBe(false);
    s = panel(s, { type: 'open' });
    expect(panelOf(s).open).toBe(true);
    expect(panelOf(s).list).not.toBeNull();
    expect(panelOf(s).detail).toBeNull();
    s = panel(s, { type: 'close' });
    expect(panelOf(s).open).toBe(false);
  });

  it('點一局（清單的一列或路單的珠）打開那一局；「‹ 紀錄」回清單', async () => {
    let s = withRounds([await played('t1-x-1'), await played('t1-x-2')]);
    s = panel(s, { type: 'pick', roundId: 't1-x-1' });
    expect(panelOf(s).open).toBe(true);
    expect(panelOf(s).detail?.label).toBe('第 1 局');
    s = panel(s, { type: 'back' });
    expect(panelOf(s).detail).toBeNull();
    expect(panelOf(s).list).not.toBeNull();
  });

  it('點的那一局已經不在紀錄裡（被擠掉了）：回清單，不畫空的', async () => {
    let s = withRounds([await played('t1-x-2')]);
    s = panel(s, { type: 'pick', roundId: 't1-x-1' });
    expect(panelOf(s).detail).toBeNull();
    expect(panelOf(s).list).not.toBeNull();
  });
});

describe('清單', () => {
  it('新的在上；還沒開牌的局寫進行中、開牌後可驗算；開過的寫勝負與輸贏、可驗算', async () => {
    const s = panel(withRounds([await played('t1-x-1'), pending('t1-x-2')]), { type: 'open' });
    const rows = panelOf(s).list ?? [];
    expect(rows.map((r) => r.label)).toEqual(['第 2 局', '第 1 局']);
    expect(rows[0]).toMatchObject({ result: '進行中', status: '開牌後可驗算', tone: 'wait' });
    expect(rows[1]).toMatchObject({ status: '可驗算', tone: 'ready' });
    expect(rows[1]?.result).toMatch(/^(閒勝|莊勝|和局) \d:\d$/);
    expect(rows[1]?.net).toMatch(/^(你 [+−][\d,]+|不輸不贏)$/);
  });

  it('種子公開了、自己的結算還沒到：寫結算未到，照樣能點', async () => {
    const s = panel(withRounds([await played('t1-x-1', { returns: false })]), { type: 'open' });
    expect(panelOf(s).list?.[0]).toMatchObject({ status: '結算未到', tone: 'ready' });
  });

  it('驗過的局在清單上寫結果', async () => {
    const r = await played('t1-x-1');
    let s = withRounds([r]);
    s = panel(s, { type: 'run', record: r });
    s = panel(s, { type: 'done', record: r, report: await verifyRound(r) });
    s = panel(s, { type: 'open' });
    expect(panelOf(s).list?.[0]).toMatchObject({ status: '相符', tone: 'ok' });
  });
});

describe('一局的驗算', () => {
  it('還沒驗：可以按「驗算這一局」，沒有結論；驗算中按鈕停用', async () => {
    const r = await played('t1-x-1');
    let s = panel(withRounds([r]), { type: 'pick', roundId: r.roundId });
    let d = panelOf(s).detail;
    expect(d).toMatchObject({ canRun: true, runText: '驗算這一局', busy: false, verdict: null });
    expect(d?.items).toEqual([]);
    expect(d?.hands?.note).toMatch(/^公布 (閒勝|莊勝|和局) \d:\d・(你 [+−][\d,]+|不輸不贏)$/);
    s = panel(s, { type: 'run', record: r });
    d = panelOf(s).detail;
    expect(d).toMatchObject({ canRun: false, busy: true });
  });

  it('驗完：結論在最上面，四項各一行、算式收起；按「看怎麼算」只展開那一項', async () => {
    const r = await played('t1-x-1');
    let s = panel(withRounds([r]), { type: 'pick', roundId: r.roundId });
    s = panel(s, { type: 'run', record: r });
    s = panel(s, { type: 'done', record: r, report: await verifyRound(r) });
    let d = panelOf(s).detail;
    expect(d?.verdict).toMatchObject({ mark: 'ok', markText: '相符' });
    expect(d?.items.map((i) => [i.name, i.markText])).toEqual([
      ['承諾', '相符'],
      ['牌', '相符'],
      ['勝負', '相符'],
      ['派彩', '相符'],
    ]);
    expect(d?.items.every((i) => i.calc?.open === false)).toBe(true);
    expect(d?.runText).toBe('再驗算一次');
    s = panel(s, { type: 'calc', key: 'deal' });
    d = panelOf(s).detail;
    expect(d?.items.find((i) => i.key === 'deal')?.calc?.open).toBe(true);
    expect(d?.items.find((i) => i.key === 'commit')?.calc?.open).toBe(false);
  });

  it('牌被換過：不符的排前面，牌那一項有上下兩排的對照，標題說哪一張不同', async () => {
    const good = await played('t1-x-1');
    if (good.dealt === null) throw new Error('沒有牌');
    const cards = good.dealt.cards.map((c, i) =>
      i === 3 ? { ...c, card: (c.card + 1) % 416 } : c,
    );
    const bad: RoundRecord = { ...good, dealt: { ...good.dealt, cards } };
    let s = panel(withRounds([bad]), { type: 'pick', roundId: bad.roundId });
    s = panel(s, { type: 'run', record: bad });
    s = panel(s, { type: 'done', record: bad, report: await verifyRound(bad) });
    const d = panelOf(s).detail;
    expect(d?.verdict?.mark).toBe('ng');
    expect(d?.verdict?.markText).toBe('不符');
    const first = d?.items[0];
    expect(first).toMatchObject({
      key: 'deal',
      mark: 'ng',
      markText: '不符',
      head: '莊的第 2 張不同',
    });
    expect(first?.compare?.shown.some((c) => c.differs)).toBe(true);
  });

  it('驗完之後這局又收到新的訊息（例如自己的結算）：舊的結論不算數，要再驗一次', async () => {
    const before = await played('t1-x-1', { returns: false });
    let s = panel(withRounds([before]), { type: 'pick', roundId: before.roundId });
    s = panel(s, { type: 'run', record: before });
    s = panel(s, { type: 'done', record: before, report: await verifyRound(before) });
    expect(panelOf(s).detail?.verdict?.markText).toBe('結算未到');
    const after = await played('t1-x-1');
    s = { ...s, rounds: [after] };
    const d = panelOf(s).detail;
    expect(d?.verdict).toBeNull();
    expect(d?.canRun).toBe(true);
    expect(d?.hint).toContain('再驗算一次');
  });

  it('驗算中紀錄變了：晚到的舊結果也不算數', async () => {
    const before = await played('t1-x-1', { returns: false });
    const after = await played('t1-x-1');
    let s = panel(withRounds([before]), { type: 'pick', roundId: before.roundId });
    s = panel(s, { type: 'run', record: before });
    s = { ...s, rounds: [after] };
    s = panel(s, { type: 'done', record: before, report: await verifyRound(before) });
    expect(panelOf(s).detail?.verdict).toBeNull();
  });

  it('瀏覽器不能驗（不是 https，沒有 Web Crypto）：說清楚為什麼，不是空白', async () => {
    const r = await played('t1-x-1');
    let s = panel(withRounds([r]), { type: 'pick', roundId: r.roundId });
    s = panel(s, { type: 'run', record: r });
    s = panel(s, { type: 'failed', record: r, why: 'no-crypto' });
    const d = panelOf(s).detail;
    expect(d?.verdict).toBeNull();
    expect(d?.hint).toContain('https');
    expect(d?.canRun).toBe(true);
  });

  it('還沒開牌的局：不能驗，說開牌後才公開種子，承諾直接列出', () => {
    const r = pending('t1-x-2');
    const s = panel(withRounds([r]), { type: 'pick', roundId: r.roundId });
    const d = panelOf(s).detail;
    expect(d?.canRun).toBe(false);
    expect(d?.past).toBe('還在進行');
    expect(d?.hint).toContain('開牌後');
    expect(d?.seeds.open).toBe(true);
    expect(d?.seeds.rows.map((x) => x.value)).toContain(r.commit);
  });

  it('種子與承諾收在「看種子與承諾」裡，局號全文也在那裡', async () => {
    const r = await played('t1-x-1');
    let s = panel(withRounds([r]), { type: 'pick', roundId: r.roundId });
    expect(panelOf(s).detail?.seeds.open).toBe(false);
    s = panel(s, { type: 'seeds' });
    const rows = panelOf(s).detail?.seeds.rows ?? [];
    expect(rows.map((x) => x.value)).toEqual(expect.arrayContaining([r.roundId, commit, seed]));
  });

  it('沒收到發牌（重連時錯過）：標「缺資料」，不說作廢、不判不符；清單也寫缺資料', async () => {
    const r = { ...(await played('t1-x-1')), dealt: null };
    let s = panel(withRounds([r]), { type: 'pick', roundId: r.roundId });
    s = panel(s, { type: 'run', record: r });
    s = panel(s, { type: 'done', record: r, report: await verifyRound(r) });
    const d = panelOf(s).detail;
    expect(d?.hands).toBeNull();
    expect(d?.voidNote).toBeNull();
    expect(d?.verdict).toMatchObject({ mark: 'part', markText: '缺資料' });
    expect(d?.items.find((i) => i.key === 'deal')?.markText).toBe('缺資料');
    expect(d?.items.some((i) => i.mark === 'ng')).toBe(false);
    s = panel(s, { type: 'back' });
    expect(panelOf(s).list?.[0]).toMatchObject({ status: '缺資料', tone: 'part' });
  });

  it('作廢的局：沒有兩手牌，寫作廢退回', async () => {
    const r = { ...(await played('t1-x-1')), voided: true, dealt: null, winner: null };
    const s = panel(withRounds([r]), { type: 'pick', roundId: r.roundId });
    const d = panelOf(s).detail;
    expect(d?.hands).toBeNull();
    expect(d?.voidNote).toContain('作廢');
  });
});

// 路單的珠在手機上只有 26px（縮放後約 21px），不到觸控目標 44px（RULES.md 的 UI 門檻），不能一顆一顆按；
// 整條路單是一個目標（和頂列一樣高），按了打開剛開完牌的那一局（設計稿第二題要的「一局剛結束想驗，不用多找」）。
describe('路單', () => {
  it('打開最近一局開過牌的；作廢與還沒開牌的局跳過', async () => {
    const voided = { ...(await played('t1-x-3')), voided: true, dealt: null, winner: null };
    const s = withRounds([
      await played('t1-x-1'),
      await played('t1-x-2'),
      voided,
      pending('t1-x-4'),
    ]);
    expect(panelOf(s).road).toEqual({ roundId: 't1-x-2', label: '驗算剛開完牌的第 2 局' });
  });

  it('還沒看過任何一局開牌：路單不能按', () => {
    expect(panelOf(withRounds([pending('t1-x-1')])).road).toBeNull();
  });
});

// 紀錄不早於牌桌（art-direction §6.1 原則 4）：發牌訊息一到就帶整手牌與勝方，結果與種子也可能在瞇牌、籌碼還在飛時先到；
// 牌桌還沒演到的，紀錄的清單、這一局的內容、路單的按鈕（含給讀屏軟體的文字）都不能先露出來。
describe('紀錄不早於牌桌', () => {
  const OFFSET = 1_000_000;
  /** 第 2 局發牌開始（本機毫秒；伺服器 = OFFSET + 本機）。 */
  const D = 20_000;
  const ROUND = 't1-x-2';
  const noTotals = {
    P: { amount: 0, players: 0 },
    B: { amount: 0, players: 0 },
    T: { amount: 0, players: 0 },
  };
  const hand = (roundId: string, cards: readonly [number, Side, number][]): Dealt => ({
    roundId,
    winner: 'P',
    playerPoints: 9,
    bankerPoints: cards.length === 4 ? 5 : 6,
    cards: cards.map(([card, side, at]) => ({ card, side, revealAtMs: OFFSET + D + at })),
  });
  // 閒 9♠ K♠ = 9、莊 2♠ 3♠ = 5：四張。
  const four = hand(ROUND, [
    [8, 'P', 700],
    [1, 'B', 1_400],
    [12, 'P', 2_100],
    [2, 'B', 2_800],
  ]);
  // 閒 3♣ 2♦ = 5 補 4♠ → 9；莊 K♠ 6♥ = 6：閒贏 9:6。補牌在發牌開始後 3.8 秒翻開，有注的人可以瞇。
  const five = hand(ROUND, [
    [41, 'P', 700],
    [12, 'B', 1_400],
    [27, 'P', 2_100],
    [18, 'B', 2_800],
    [3, 'P', 3_800],
  ]);
  const arriveAt = (d: Dealt): number => (d.cards.length === 4 ? 3_300 : 4_300);
  const untilOf = (d: Dealt): number => OFFSET + D + arriveAt(d) + 4_000;

  const msg = (s: GameState, m: ServerMsg, now = 0): GameState =>
    reduce(s, { type: 'msg', msg: m, now });
  const snapshot = (over: Partial<SnapshotMsg>): SnapshotMsg => ({
    type: 'snapshot',
    serverTimeMs: OFFSET,
    phase: 'open',
    roundId: 't1-x-1',
    seedCommit: 'c1',
    closesAtMs: OFFSET + 1_000,
    resultUntilMs: 0,
    myBets: [],
    dealt: null,
    lastResult: null,
    totals: noTotals,
    history: [],
    balance: 10_000,
    pauseReason: 'unknown',
    ...over,
  });
  const mine = (): MyResult => ({
    roundId: ROUND,
    returns: [{ betId: 'b', area: 'B', amount: 100, returned: 0 }],
    balance: 9_900,
    voided: false,
    seed: 'seed-2',
  });

  /** 第 1 局開完，第 2 局開局、（有押的話）押莊 100。 */
  function opened(bet: boolean): GameState {
    let s = reduce(initialState, { type: 'conn', conn: 'open', note: '', now: 0 });
    s = msg(s, snapshot({}));
    for (let i = 0; i < 3; i++) {
      s = msg(s, { type: 'pong', clientTimeMs: 0, serverTimeMs: OFFSET });
    }
    s = msg(s, { type: 'dealt', dealt: { ...four, roundId: 't1-x-1' } });
    s = msg(s, {
      type: 'result',
      roundId: 't1-x-1',
      winner: 'P',
      seed: 'seed-1',
      resultUntilMs: OFFSET,
    });
    s = msg(s, {
      type: 'opened',
      roundId: ROUND,
      seedCommit: 'c2',
      closesAtMs: OFFSET + D,
    });
    if (!bet) return s;
    const b = { id: 'b', area: 'B' as const, amount: 100, state: 'accepted' as const };
    return msg(s, { type: 'accepted', roundId: ROUND, bet: b, balance: 9_900 });
  }
  interface Act {
    readonly at: number;
    readonly do: (s: GameState) => GameState;
  }
  const squeeze = (act: 'hold' | 'open', at: number): Act => ({
    at,
    do: (s) => reduce(s, { type: 'squeeze', act, now: D + at }),
  });
  /** 把一局的訊息與玩家的動作照時間排好；at 是發牌開始後的毫秒。 */
  function script(d: Dealt, bet: boolean, acts: readonly Act[]): Act[] {
    const a = arriveAt(d);
    const out: Act[] = [
      { at: 0, do: (s) => msg(s, { type: 'closed', roundId: ROUND }, D) },
      { at: 0, do: (s) => msg(s, { type: 'dealt', dealt: d }, D) },
      ...acts,
      {
        at: a,
        do: (s) =>
          msg(
            s,
            {
              type: 'result',
              roundId: ROUND,
              winner: 'P',
              seed: 'seed-2',
              resultUntilMs: untilOf(d),
            },
            D + a,
          ),
      },
    ];
    if (bet) out.push({ at: a, do: (s) => msg(s, { type: 'my-result', result: mine() }, D + a) });
    return out.sort((x, y) => x.at - y.at);
  }
  /** 演到 at 為止的狀態。 */
  const until = (d: Dealt, bet: boolean, acts: readonly Act[], at: number): GameState =>
    script(d, bet, acts)
      .filter((a) => a.at <= at)
      .reduce((s, a) => a.do(s), opened(bet));
  const look = (s: GameState, at: number): { table: View; list: PanelView; one: PanelView } => ({
    table: viewOf(s, D + at),
    list: viewOf(panel(s, { type: 'open' }), D + at).panel,
    one: viewOf(panel(s, { type: 'pick', roundId: ROUND }), D + at).panel,
  });
  const faceUp = (v: View, side: Side): number[] =>
    v.cards[side].filter((c) => c.face).map((c) => c.card);

  /** 牌桌還沒演到籌碼到了：紀錄只有牌桌翻開的牌與點數，其他一律和還沒開牌一樣。 */
  function hidden(s: GameState, at: number): void {
    const { table, list, one } = look(s, at);
    const when = `發牌開始後 ${String(at)} 毫秒`;
    const d = one.detail;
    const open = { P: faceUp(table, 'P'), B: faceUp(table, 'B') };
    expect(d?.hands?.cards ?? { P: [], B: [] }, when).toEqual(open);
    expect(d?.hands?.points ?? { P: '', B: '' }, when).toEqual(table.points);
    expect(d?.hands?.note ?? '', when).toBe('');
    expect([d?.pending, d?.canRun, d?.past], when).toEqual([true, false, '還在進行']);
    expect(JSON.stringify([list, one]), when).not.toContain('seed-2');
    expect(list.list?.[0], when).toMatchObject({
      roundId: ROUND,
      result: '進行中',
      net: '',
      status: '開牌後可驗算',
      tone: 'wait',
    });
    expect(list.road, when).toEqual({ roundId: 't1-x-1', label: '驗算剛開完牌的第 1 局' });
  }
  /** 演完了：整局都看得到，可以驗算。 */
  function revealed(s: GameState, at: number, net: string): void {
    const { list, one } = look(s, at);
    const when = `發牌開始後 ${String(at)} 毫秒`;
    expect(one.detail?.hands?.note, when).toMatch(new RegExp(`^公布 閒勝 9:[56]・${net}$`));
    expect([one.detail?.pending, one.detail?.canRun], when).toEqual([false, true]);
    expect(list.list?.[0], when).toMatchObject({ net, status: '可驗算', tone: 'ready' });
    expect(list.list?.[0]?.result, when).toMatch(/^閒勝 9:[56]$/);
    expect(list.road?.roundId, when).toBe(ROUND);
  }

  it.each<[string, Dealt, boolean, readonly Act[]]>([
    ['沒押', five, false, []],
    ['押了、沒有瞇牌', five, true, []],
    ['四張的局', four, true, []],
    ['瞇牌中途直接開', five, true, [squeeze('hold', 3_500), squeeze('open', 5_000)]],
    ['瞇牌拖到自動開', five, true, [squeeze('hold', 3_500)]],
  ])('整局每 50 毫秒比一次，紀錄和牌桌一致：%s', (_, d, bet, acts) => {
    let early = 0;
    let late = 0;
    for (let at = 0; at <= arriveAt(d) + 3_900; at += 50) {
      const s = until(d, bet, acts, at);
      // 路單多一顆就是「籌碼到了」：勝負、積分、結果字都在這一刻出現。
      if (viewOf(s, D + at).history.length === 2) {
        late++;
        revealed(s, at, bet ? '你 −100' : '沒押');
      } else {
        early++;
        hidden(s, at);
      }
    }
    expect([early > 60, late > 5]).toEqual([true, true]);
  });

  it('發牌中：閒家兩張翻開時，只看得到那兩張與 5 點', () => {
    const { one } = look(until(five, true, [], 2_200), 2_200);
    expect(one.detail?.hands).toEqual({
      cards: { P: [41, 27], B: [] },
      points: { P: '5', B: '' },
      note: '',
    });
  });

  it('還沒有任何一張翻開：不畫兩手牌', () => {
    expect(look(until(five, true, [], 600), 600).one.detail?.hands).toBeNull();
  });

  it('瞇牌中：結果與種子已經到了，第 5 張與勝負照樣不露', () => {
    const s = until(five, true, [squeeze('hold', 3_500)], 5_000);
    expect(s.phase).toBe('result');
    expect(viewOf(s, D + 5_000).squeeze?.state).toBe('peek');
    const hands = look(s, 5_000).one.detail?.hands;
    expect(hands?.cards).toEqual({ P: [41, 27], B: [12, 18] });
    hidden(s, 5_000);
  });

  it('略過之後馬上看得到整局', () => {
    const s = until(five, true, [], 4_500);
    hidden(s, 4_500);
    revealed(reduce(s, { type: 'skip', now: D + 4_500 }), 4_500, '你 −100');
  });

  it('發牌中重連：照牌桌的樣子，翻開的才有；結果中重連：直接是整局', () => {
    const bets = [{ id: 'b', area: 'B' as const, amount: 100, state: 'accepted' as const }];
    const back = (over: Partial<SnapshotMsg>, at: number): GameState =>
      msg(
        until(five, true, [], Math.min(at, 2_000)),
        snapshot({
          roundId: ROUND,
          seedCommit: 'c2',
          serverTimeMs: OFFSET + D + at,
          dealt: five,
          myBets: bets,
          history: ['P'],
          ...over,
        }),
        D + at,
      );
    hidden(back({ phase: 'dealing' }, 3_000), 3_000);
    hidden(back({ phase: 'settling' }, 4_200), 4_200);
    const done = { history: ['P', 'P'] as const, lastResult: mine(), resultUntilMs: untilOf(five) };
    revealed(back({ phase: 'result', ...done }, 4_400), 4_400, '你 −100');
  });

  it('下一局開了：上一局照常看得到整局，就算演出還沒演完', () => {
    const s = msg(
      until(five, true, [], 4_500),
      { type: 'opened', roundId: 't1-x-3', seedCommit: 'c3', closesAtMs: OFFSET + D + 30_000 },
      D + 4_500,
    );
    const { one, list } = look(s, 4_500);
    expect(one.detail?.hands?.note).toBe('公布 閒勝 9:6・你 −100');
    expect(list.list?.map((r) => r.result)).toEqual(['進行中', '閒勝 9:6', '閒勝 9:5']);
    expect(list.road?.roundId).toBe(ROUND);
  });

  it('結果一到就停桌（換版）：牌桌直接是最後的樣子，紀錄也是', () => {
    const s = msg(until(five, true, [], 4_300), { type: 'paused', reason: 'draining' }, D + 4_350);
    expect(viewOf(s, D + 4_350).history).toHaveLength(2);
    revealed(s, 4_350, '你 −100');
  });

  it('作廢的局：照常寫作廢與退回，不當成進行中', () => {
    const s = msg(opened(true), { type: 'voided', roundId: ROUND, seed: 'seed-2' }, 10_000);
    const { one, list } = look(s, -10_000);
    expect(one.detail?.voidNote).toContain('作廢');
    expect([one.detail?.pending, one.detail?.canRun]).toEqual([false, true]);
    expect(list.list?.[0]).toMatchObject({ result: '作廢', status: '可驗算' });
  });
});
