// 每局保存驗算要用的紀錄（game-rules §5.4）：從牌桌真的會收到的訊息流一路走到「驗算這局」。
// 牌與種子取自共用向量 games/baccarat/shared/testdata/deal_vectors.json，和 Go 的 sim 逐位元相同。
import { describe, expect, it } from 'vitest';
import raw from '../../../shared/testdata/deal_vectors.json';
import type { Dealt, ServerMsg, SnapshotMsg } from '../shared/domain';
import type { Area } from '../shared/rules';
import type { GameState } from './game';
import { initialState, reduce } from './game';
import { ROUNDS_KEPT } from './rounds';
import { deal, fromHex, play, returnOf, verifyRound } from './verify';

const vector = (raw as { vectors: { seed: string; commit: string }[] }).vectors[0];
if (vector === undefined) throw new Error('沒有向量');
const { seed, commit } = vector;

const msg = (s: GameState, m: ServerMsg): GameState => reduce(s, { type: 'msg', msg: m, now: 0 });

function snapshot(over: Partial<SnapshotMsg>): SnapshotMsg {
  return {
    type: 'snapshot',
    serverTimeMs: 0,
    phase: 'open',
    roundId: 't-1',
    seedCommit: commit,
    closesAtMs: 12_000,
    resultUntilMs: 0,
    myBets: [],
    dealt: null,
    lastResult: null,
    totals: {
      P: { amount: 0, players: 0 },
      B: { amount: 0, players: 0 },
      T: { amount: 0, players: 0 },
    },
    history: [],
    balance: 10_000,
    pauseReason: 'unknown',
    ...over,
  };
}

/** 照向量的種子發牌：伺服器會送的 Dealt。 */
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

/** 押了 bets 的一整局：開局之前就在桌上，一路收到結算。 */
async function playedRound(bets: { id: string; area: Area; amount: number }[]): Promise<GameState> {
  const dealt = await dealtOf('t-1');
  let s = msg(initialState, snapshot({}));
  for (const b of bets) {
    s = msg(s, { type: 'accepted', roundId: 't-1', bet: { ...b, state: 'accepted' }, balance: 0 });
  }
  s = msg(s, { type: 'closed', roundId: 't-1' });
  s = msg(s, { type: 'dealt', dealt });
  s = msg(s, { type: 'result', roundId: 't-1', seed, winner: dealt.winner, resultUntilMs: 0 });
  return msg(s, {
    type: 'my-result',
    result: {
      roundId: 't-1',
      seed,
      balance: 0,
      voided: false,
      returns: bets.map((b) => ({
        betId: b.id,
        area: b.area,
        amount: b.amount,
        returned: returnOf(b.area, b.amount, dealt.winner),
      })),
    },
  });
}

const okOf = async (s: GameState): Promise<Record<string, boolean>> => {
  const r = s.rounds.at(-1);
  if (r === undefined) throw new Error('沒有紀錄');
  return Object.fromEntries((await verifyRound(r)).items.map((i) => [i.key, i.ok]));
};

describe('每局的驗算紀錄', () => {
  it('從開局前就在桌上、押了兩注：四項都過', async () => {
    const s = await playedRound([
      { id: 'b1', area: 'B', amount: 100 },
      { id: 't1', area: 'T', amount: 20 },
    ]);
    expect(s.rounds).toHaveLength(1);
    expect(s.rounds[0]).toMatchObject({ roundId: 't-1', commit, commitEarly: true, seed });
    expect(s.rounds[0]?.bets).toEqual([
      { id: 'b1', area: 'B', amount: 100 },
      { id: 't1', area: 'T', amount: 20 },
    ]);
    expect(await okOf(s)).toEqual({ commit: true, deal: true, outcome: true, settle: true });
  });

  it('下一局開局時另開一筆，上一局的紀錄留著', async () => {
    let s = await playedRound([{ id: 'b1', area: 'B', amount: 100 }]);
    s = msg(s, { type: 'opened', roundId: 't-2', seedCommit: 'ee'.repeat(32), closesAtMs: 0 });
    expect(s.rounds.map((r) => [r.roundId, r.commitEarly])).toEqual([
      ['t-1', true],
      ['t-2', true],
    ]);
    expect(await okOf({ ...s, rounds: s.rounds.slice(0, 1) })).toMatchObject({ settle: true });
  });

  it('發牌後才進桌：承諾不是押注前拿到的，照樣驗得過', async () => {
    const dealt = await dealtOf('t-1');
    let s = msg(initialState, snapshot({ phase: 'dealing', dealt }));
    s = msg(s, { type: 'result', roundId: 't-1', seed, winner: dealt.winner, resultUntilMs: 0 });
    expect(s.rounds[0]).toMatchObject({ commitEarly: false, returns: null });
    expect(await okOf(s)).toMatchObject({ commit: true, deal: true, outcome: true });
  });

  it('截止後才進桌也一樣不算押注前', () => {
    const s = msg(initialState, snapshot({ phase: 'closing' }));
    expect(s.rounds[0]?.commitEarly).toBe(false);
  });

  it('作廢的局：記下種子與作廢，驗承諾與本來會發的牌', async () => {
    let s = msg(initialState, snapshot({}));
    s = msg(s, {
      type: 'accepted',
      roundId: 't-1',
      bet: { id: 'p1', area: 'P', amount: 100, state: 'accepted' },
      balance: 0,
    });
    s = msg(s, { type: 'voided', roundId: 't-1', seed });
    expect(s.rounds[0]).toMatchObject({ voided: true, seed });
    // 押了一注：多一項「退回」；退回還沒收到，先不比對（不算失敗）。
    expect(await okOf(s)).toEqual({ commit: true, deal: true, settle: true });
  });

  it('只從自己的結算得知作廢（沒收到作廢的廣播）：一樣記成作廢', () => {
    let s = msg(initialState, snapshot({}));
    s = msg(s, {
      type: 'my-result',
      result: {
        roundId: 't-1',
        seed,
        balance: 0,
        voided: true,
        returns: [{ betId: 'p1', area: 'P', amount: 100, returned: 100 }],
      },
    });
    expect(s.rounds[0]).toMatchObject({ voided: true, seed });
  });

  it('發牌後斷線、下一局才重連：快照附的上一局結果補進那一局，四項都過', async () => {
    const dealt = await dealtOf('t-1');
    let s = msg(initialState, snapshot({}));
    const bet = { id: 'b1', area: 'B' as const, amount: 100 };
    s = msg(s, {
      type: 'accepted',
      roundId: 't-1',
      bet: { ...bet, state: 'accepted' },
      balance: 0,
    });
    s = msg(s, { type: 'dealt', dealt });
    const lastResult = {
      roundId: 't-1',
      seed,
      balance: 0,
      voided: false,
      returns: [{ betId: 'b1', ...bet, returned: returnOf('B', 100, dealt.winner) }],
    };
    s = msg(s, snapshot({ roundId: 't-2', seedCommit: 'ee'.repeat(32), lastResult }));
    expect(s.rounds.map((r) => r.roundId)).toEqual(['t-1', 't-2']);
    expect(await okOf({ ...s, rounds: s.rounds.slice(0, 1) })).toEqual({
      commit: true,
      deal: true,
      outcome: true,
      settle: true,
    });
  });

  it('同一局重連：承諾照第一次收到時，快照帶來的注與牌補上', async () => {
    const dealt = await dealtOf('t-1');
    let s = msg(initialState, snapshot({}));
    const myBets = [{ id: 'b1', area: 'B' as const, amount: 100, state: 'accepted' as const }];
    s = msg(s, snapshot({ phase: 'dealing', dealt, myBets }));
    expect(s.rounds).toHaveLength(1);
    expect(s.rounds[0]).toMatchObject({ commitEarly: true, dealt, bets: [{ id: 'b1' }] });
  });

  it('停桌的快照沒有承諾：不開紀錄', () => {
    const s = msg(initialState, snapshot({ phase: 'paused', seedCommit: '' }));
    expect(s.rounds).toEqual([]);
  });

  it('別局的訊息不會寫進這局；同一注重送不重複記', () => {
    let s = msg(initialState, snapshot({}));
    const bet = { id: 'b1', area: 'B' as const, amount: 100, state: 'accepted' as const };
    s = msg(s, { type: 'accepted', roundId: 't-1', bet, balance: 0 });
    s = msg(s, { type: 'accepted', roundId: 't-1', bet, balance: 0 });
    s = msg(s, { type: 'accepted', roundId: 't-0', bet: { ...bet, id: 'x' }, balance: 0 });
    s = msg(s, { type: 'result', roundId: 't-0', seed: 'ff', winner: 'P', resultUntilMs: 0 });
    expect(s.rounds).toHaveLength(1);
    expect(s.rounds[0]).toMatchObject({ bets: [{ id: 'b1', area: 'B', amount: 100 }], seed: null });
  });

  it(`最多留 ${String(ROUNDS_KEPT)} 局，最舊的先丟`, () => {
    let s = msg(initialState, snapshot({}));
    for (let i = 2; i <= ROUNDS_KEPT + 5; i++) {
      s = msg(s, { type: 'opened', roundId: `t-${String(i)}`, seedCommit: commit, closesAtMs: 0 });
    }
    expect(s.rounds).toHaveLength(ROUNDS_KEPT);
    expect(s.rounds[0]?.roundId).toBe('t-6');
    expect(s.rounds.at(-1)?.roundId).toBe(`t-${String(ROUNDS_KEPT + 5)}`);
  });
});
