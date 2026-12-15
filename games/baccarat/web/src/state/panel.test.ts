// 驗算面板（設計稿 games/baccarat/docs/design/verify-drafts.html「A＋B 建議的混搭」，擁有者 2026-12-15 拍板）：
// 頂列「紀錄」打開最近的局、點路單的珠直接打開那一局；按「驗算這一局」才驗；四項各一行、算式收起、不符的排前面並列出差在哪。
// 這裡驗面板的狀態與它算出的畫面模型，不碰 DOM。
import { describe, expect, it } from 'vitest';
import raw from '../../../shared/testdata/deal_vectors.json';
import type { Dealt } from '../shared/domain';
import type { Area } from '../shared/rules';
import type { GameState } from './game';
import { initialState, reduce } from './game';
import type { PanelEvent } from './panel';
import { panelOf, roundLabel } from './panel';
import type { RoundRecord } from './verify';
import { deal, fromHex, play, returnOf, verifyRound } from './verify';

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
