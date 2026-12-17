// 牌桌畫面狀態的測試：期望值從 table.md §6、§7、§9 與 game-rules.md §4 推導。
import { describe, expect, it } from 'vitest';
import smoke from '../../../../../deploy/smoke/games/baccarat.mjs?raw';
import type { Dealt, MyResult, ServerMsg, SnapshotMsg } from '../shared/domain';
import type { Area } from '../shared/rules';
import type { GameState } from './game';
import { draftTotal, initialState, outgoingBets, reduce } from './game';
import { viewOf } from './view';

/** 伺服器時間 = 本機時間 + OFFSET。 */
const OFFSET = 1_000_000;
const CLOSES = OFFSET + 12_000;
const noTotals = {
  P: { amount: 0, players: 0 },
  B: { amount: 0, players: 0 },
  T: { amount: 0, players: 0 },
};

function snapshot(over: Partial<SnapshotMsg> = {}): SnapshotMsg {
  return {
    type: 'snapshot',
    serverTimeMs: OFFSET,
    phase: 'open',
    roundId: 't-1',
    seedCommit: '',
    closesAtMs: CLOSES,
    resultUntilMs: 0,
    myBets: [],
    dealt: null,
    lastResult: null,
    totals: noTotals,
    history: ['P', 'B'],
    balance: 10_000,
    pauseReason: 'unknown',
    ...over,
  };
}

const msg = (s: GameState, m: ServerMsg, now = 0): GameState =>
  reduce(s, { type: 'msg', msg: m, now });
const place = (s: GameState, area: Area, now = 0): GameState =>
  reduce(s, { type: 'place', area, now });
const ids = (n: number) => ({ P: `p${String(n)}`, B: `b${String(n)}`, T: `t${String(n)}` });
const confirm = (s: GameState, n = 1, now = 0): GameState =>
  reduce(s, { type: 'confirm', ids: ids(n), now });
/** 樣本齊全、往返 0：提前量是下限 100 ms。 */
function seated(over: Partial<SnapshotMsg> = {}): GameState {
  let s = reduce(initialState, { type: 'conn', conn: 'open', note: '', now: 0 });
  s = msg(s, snapshot(over));
  for (let i = 0; i < 3; i++) {
    s = msg(s, { type: 'pong', clientTimeMs: 0, serverTimeMs: OFFSET });
  }
  return s;
}

// 閒 9＋K＝9 點、莊 2＋3＝5 點：例牌，不補牌。
const dealt: Dealt = {
  roundId: 't-1',
  winner: 'P',
  playerPoints: 9,
  bankerPoints: 5,
  cards: [
    { card: 8, side: 'P', revealAtMs: CLOSES + 700 },
    { card: 1, side: 'B', revealAtMs: CLOSES + 1_400 },
    { card: 12, side: 'P', revealAtMs: CLOSES + 2_100 },
    { card: 2, side: 'B', revealAtMs: CLOSES + 2_800 },
  ],
};
const won: MyResult = {
  roundId: 't-1',
  returns: [{ betId: 'r', area: 'P', amount: 100, returned: 200 }],
  balance: 10_100,
  voided: false,
  seed: '',
};

const faceUp = (cards: readonly { card: number; face: boolean }[]): number[] =>
  cards.filter((c) => c.face).map((c) => c.card);

describe('翻完之前不洩漏勝方', () => {
  it('先翻閒家兩張、再翻莊家（art-direction §6.1），點數只算翻開的牌', () => {
    const s = msg(msg(seated(), { type: 'closed', roundId: 't-1' }), { type: 'dealt', dealt });
    const at = (now: number) => viewOf(s, now);
    expect(at(11_999).cards).toEqual({ P: [], B: [] });
    expect(at(12_450).cards.P.map((c) => c.face)).toEqual([false, false]);
    expect(faceUp(at(13_699).cards.P)).toEqual([]);
    expect(faceUp(at(13_700).cards.P)).toEqual([8]);
    expect(at(13_700).points).toEqual({ P: '9', B: '' });
    expect(at(14_499).points).toEqual({ P: '9', B: '' });
    expect(at(14_500).points).toEqual({ P: '9', B: '2' });
    expect(at(14_800).points).toEqual({ P: '9', B: '5' });
    expect(at(14_400).calls).toEqual({ P: '閒 9 點', B: '' });
    expect(at(14_400).naturals).toEqual({ P: '天生 9', B: '' });
    for (const now of [12_000, 12_700, 14_799, 14_800, 60_000]) {
      const v = at(now);
      expect(v.winner).toBeNull();
      expect([v.center, v.sub, v.amount, v.main.text].join()).not.toMatch(/贏|輸|和局/);
      expect(v.history).toEqual(['P', 'B']);
    }
  });

  it('發牌中重新整理也一樣，晚到的牌直接翻開', () => {
    const s = seated({ phase: 'dealing', dealt });
    expect(faceUp(viewOf(s, 13_500).cards.B)).toEqual([1]);
    expect(viewOf(s, 13_500).winner).toBeNull();
  });

  it('結果到了才有勝方；本機時鐘慢，牌也全部翻開', () => {
    let s = msg(seated(), { type: 'dealt', dealt });
    s = msg(s, {
      type: 'result',
      seed: '',
      roundId: 't-1',
      winner: 'P',
      resultUntilMs: CLOSES + 7_000,
    });
    const v = viewOf(s, 12_000);
    expect(v.winner).toBe('P');
    expect(v.center).toBe('閒贏');
    expect(v.cards.P).toHaveLength(2);
    expect(v.history).toEqual(['P', 'B', 'P']);
    expect(v.sub).toBe('這局沒押');
  });
});

describe('未確認的籌碼', () => {
  it('介面截止時收回並提示，不送出', () => {
    let s = place(place(seated(), 'B'), 'B');
    expect(draftTotal(s)).toBe(200);
    s = reduce(s, { type: 'tick', now: 11_899 });
    expect(draftTotal(s)).toBe(200);
    s = reduce(s, { type: 'tick', now: 11_900 });
    expect(draftTotal(s)).toBe(0);
    expect(viewOf(s, 11_900).toast).toBe('未確認的籌碼已收回');
    expect(viewOf(s, 11_900).canBet).toBe(false);
  });

  it('伺服器先說截止也收回', () => {
    const s = msg(place(seated(), 'P'), { type: 'closed', roundId: 't-1' });
    expect(draftTotal(s)).toBe(0);
    expect(viewOf(s, 0).toast).toBe('未確認的籌碼已收回');
  });

  it('超過每區上限或積分就不放', () => {
    let s = reduce(seated(), { type: 'chip', value: 1000 });
    s = place(place(place(s, 'T'), 'T'), 'T');
    expect(s.draft.T).toBe(2_000);
    expect(viewOf(s, 0).toast).toBe('和一局最多押 2,000');
    s = seated({ balance: 150 });
    s = place(place(s, 'P'), 'B');
    expect(s.draft).toEqual({ P: 100, B: 0, T: 0 });
    expect(viewOf(s, 0).toast).toBe('積分不夠');
  });

  it('截止後點區沒有作用', () => {
    const s = place(seated(), 'P', 11_900);
    expect(draftTotal(s)).toBe(0);
    expect(viewOf(s, 11_900).toast).toBe('已經截止，等下一局');
  });
});

describe('餘額只信伺服器', () => {
  it('放籌碼、確認、結果都不動餘額；接受與本人結果才動', () => {
    let s = place(seated(), 'P');
    s = confirm(s);
    expect(s.balance).toBe(10_000);
    s = msg(s, {
      type: 'accepted',
      roundId: 't-1',
      bet: { id: 'p1', area: 'P', amount: 100, state: 'accepted' },
      balance: 9_900,
    });
    expect(s.balance).toBe(9_900);
    s = msg(s, { type: 'dealt', dealt });
    s = msg(s, {
      type: 'result',
      seed: '',
      roundId: 't-1',
      winner: 'P',
      resultUntilMs: CLOSES + 7_000,
    });
    expect(s.balance).toBe(9_900);
    s = msg(s, { type: 'my-result', result: won });
    expect(s.balance).toBe(10_100);
    const v = viewOf(s, 16_000);
    expect(v.amount).toBe('你贏 100');
    expect(v.areas.P.chips).toEqual([{ kind: 'won', text: '拿回 200（含本金）' }]);
  });

  it('處理中的注先佔住積分，不能重複花', () => {
    let s = seated({ balance: 100 });
    s = confirm(place(s, 'P'));
    expect(draftTotal(place(s, 'B'))).toBe(0);
  });

  it('結算的亮暗：贏的亮、輸的暗；和局時有拿回積分的那邊不壓暗', () => {
    const looks = (winner: Area, returns: MyResult['returns']) => {
      let s = msg(seated(), {
        type: 'result',
        seed: '',
        roundId: 't-1',
        winner,
        resultUntilMs: CLOSES,
      });
      s = msg(s, { type: 'my-result', result: { ...won, returns } });
      const { P, B, T } = viewOf(s, 0).areas;
      return [P.look, T.look, B.look];
    };
    expect(looks('P', [])).toEqual(['win', 'dim', 'dim']);
    expect(looks('T', [{ betId: 'r', area: 'B', amount: 100, returned: 100 }])).toEqual([
      'dim',
      'win',
      'on',
    ]);
  });

  it('輸掉的注不用還沒確認的樣式', () => {
    let s = msg(seated(), {
      type: 'result',
      seed: '',
      roundId: 't-1',
      winner: 'P',
      resultUntilMs: CLOSES,
    });
    s = msg(s, {
      type: 'my-result',
      result: { ...won, returns: [{ betId: 'r', area: 'B', amount: 300, returned: 0 }] },
    });
    expect(viewOf(s, 0).areas.B.chips).toEqual([{ kind: 'lost', text: '沒中 300' }]);
  });

  it('輸與和局退回的字', () => {
    const end = (returns: MyResult['returns'], winner: Area) => {
      let s = msg(seated(), {
        type: 'result',
        seed: '',
        roundId: 't-1',
        winner,
        resultUntilMs: CLOSES + 7_000,
      });
      s = msg(s, { type: 'my-result', result: { ...won, returns } });
      return viewOf(s, 0).amount;
    };
    expect(end([{ betId: 'r', area: 'B', amount: 100, returned: 0 }], 'P')).toBe('你輸 100');
    // 贏分不超過押注不慶祝（art-direction §6）：只說「退回」。
    expect(end([{ betId: 'r', area: 'B', amount: 100, returned: 100 }], 'T')).toBe('退回 100');
  });

  // #79：兩邊都押、淨輸時，結算金額顯示成贏的金色。字與顏色都由同一個淨額決定。
  it('淨額決定字與金色：有一注贏、合計輸時說輸、不亮金色', () => {
    const end = (returns: MyResult['returns']) => {
      let s = msg(seated(), {
        type: 'result',
        seed: '',
        roundId: 't-1',
        winner: 'P',
        resultUntilMs: CLOSES + 7_000,
      });
      s = msg(s, { type: 'my-result', result: { ...won, returns } });
      const v = viewOf(s, 0);
      return [v.amount, v.up];
    };
    const bothSides = [
      { betId: 'p', area: 'P' as const, amount: 100, returned: 200 },
      { betId: 'b', area: 'B' as const, amount: 500, returned: 0 },
    ];
    expect(end(bothSides)).toEqual(['你輸 400', false]);
    expect(
      end([
        { betId: 'p', area: 'P', amount: 500, returned: 1_000 },
        { betId: 'b', area: 'B', amount: 100, returned: 0 },
      ]),
    ).toEqual(['你贏 400', true]);
    expect(
      end([
        { betId: 'p', area: 'P', amount: 100, returned: 200 },
        { betId: 'b', area: 'B', amount: 100, returned: 0 },
      ]),
    ).toEqual(['不輸不贏', false]);
  });
});

describe('下注', () => {
  it('確認時每區一則，送出後是處理中，接受才算數', () => {
    let s = place(place(seated(), 'P'), 'T');
    expect(outgoingBets(s, ids(1), 0)).toEqual([
      { roundId: 't-1', id: 'p1', area: 'P', amount: 100 },
      { roundId: 't-1', id: 't1', area: 'T', amount: 100 },
    ]);
    s = confirm(s);
    expect(viewOf(s, 0).areas.P.chips).toEqual([{ kind: 'sending', text: '100 送出中' }]);
    expect(viewOf(s, 0).main).toEqual({ text: '下注送出中', action: null });
    for (const [id, area] of [
      ['p1', 'P'],
      ['t1', 'T'],
    ] as const) {
      s = msg(s, {
        type: 'accepted',
        roundId: 't-1',
        bet: { id, area, amount: 100, state: 'accepted' },
        balance: 9_800,
      });
    }
    expect(viewOf(s, 0).areas.P.chips).toEqual([{ kind: 'placed', text: '100' }]);
    expect(viewOf(s, 0).main).toEqual({ text: '已押 200', action: null });
  });

  it('加押：籤與按鈕說的是這次加的，不跟已押的混在一起', () => {
    let s = seated({ myBets: [{ id: 'x', area: 'B', amount: 1_000, state: 'accepted' }] });
    s = place(s, 'B');
    expect(viewOf(s, 0).areas.B.chips).toEqual([
      { kind: 'placed', text: '1,000' },
      { kind: 'draft', text: '加押 100' },
    ]);
    expect(viewOf(s, 0).main).toEqual({ text: '確認加押 100', action: 'confirm' });
    s = msg(confirm(s), {
      type: 'accepted',
      roundId: 't-1',
      bet: { id: 'b1', area: 'B', amount: 100, state: 'accepted' },
      balance: 8_900,
    });
    expect(viewOf(s, 0).toast).toBe('莊加押 100');
    expect(viewOf(s, 0).main.text).toBe('已押 1,100');
  });

  it('押上局也檢查每區上限與積分', () => {
    const last = { P: 0, B: 0, T: 2_000 };
    const over = {
      ...seated({ myBets: [{ id: 'x', area: 'T', amount: 100, state: 'accepted' }] }),
      lastBets: last,
    };
    expect(draftTotal(reduce(over, { type: 'again', now: 0 }))).toBe(0);
    const poor = { ...seated({ balance: 1_900 }), lastBets: last };
    const s = reduce(poor, { type: 'again', now: 0 });
    expect(draftTotal(s)).toBe(0);
    expect(viewOf(s, 0).toast).toBe('積分不夠');
  });

  it('被拒就拿掉，說原因', () => {
    const s = msg(confirm(place(seated(), 'B')), {
      type: 'rejected',
      roundId: 't-1',
      betId: 'b1',
      reason: 'late',
    });
    expect(viewOf(s, 0).areas.B.chips).toEqual([]);
    expect(viewOf(s, 0).toast).toBe('莊 100 晚到，已退回，沒有扣積分');
  });

  // #79：同一局多注同時晚到，提示只有一格、後一則蓋掉前一則，其他注沒有說明就消失。提示期間被退回的注都要說到。
  it('同一局幾注一起被退回，每一注都說到', () => {
    let s = confirm(place(place(seated(), 'P'), 'B'));
    const reject = (st: GameState, betId: string, reason: 'late' | 'over-limit', now = 0) =>
      msg(st, { type: 'rejected', roundId: 't-1', betId, reason }, now);
    s = reject(s, 'p1', 'late');
    s = reject(s, 'b1', 'late', 100);
    expect(viewOf(s, 100).toast).toBe('閒 100、莊 100 晚到，已退回，沒有扣積分');
    expect(viewOf(s, 100).areas.P.chips).toEqual([]);
    expect(viewOf(s, 100).areas.B.chips).toEqual([]);

    let mixed = confirm(place(place(seated(), 'P'), 'T'));
    mixed = reject(mixed, 'p1', 'late');
    mixed = reject(mixed, 't1', 'over-limit');
    expect(viewOf(mixed, 0).toast).toBe(
      '閒 100 晚到，已退回，沒有扣積分；和一局最多押 2,000，這注沒有扣積分',
    );

    let caps = confirm(place(place(seated(), 'P'), 'B'));
    caps = reject(caps, 'p1', 'over-limit');
    caps = reject(caps, 'b1', 'over-limit');
    expect(viewOf(caps, 0).toast).toBe(
      '閒一局最多押 10,000、莊一局最多押 10,000，這幾注沒有扣積分',
    );

    // 前一則提示已經收掉之後才被退回的，只說新的那一注。
    let later = confirm(place(place(seated(), 'P'), 'B'));
    later = reject(later, 'p1', 'late');
    later = reduce(later, { type: 'tick', now: 60_000 });
    later = reject(later, 'b1', 'late', 60_000);
    expect(viewOf(later, 60_000).toast).toBe('莊 100 晚到，已退回，沒有扣積分');
  });

  it('退回的說明不會被之後的一般提示蓋掉', () => {
    let s = confirm(place(place(seated(), 'P'), 'B'));
    s = msg(s, { type: 'rejected', roundId: 't-1', betId: 'p1', reason: 'late' });
    // 截止時收回還沒確認的籌碼：一般提示，接在退回的說明後面。
    s = msg(place(s, 'T', 100), { type: 'closed', roundId: 't-1' }, 200);
    expect(viewOf(s, 200).toast).toBe('閒 100 晚到，已退回，沒有扣積分；未確認的籌碼已收回');
    s = msg(s, { type: 'rejected', roundId: 't-1', betId: 'b1', reason: 'late' }, 300);
    expect(viewOf(s, 300).toast).toBe('閒 100、莊 100 晚到，已退回，沒有扣積分');
  });

  it('連線中斷沒送出的幾注也都說到', () => {
    let s = confirm(place(place(seated(), 'P'), 'B'));
    s = reduce(s, { type: 'unsent', betId: 'p1', now: 0 });
    s = reduce(s, { type: 'unsent', betId: 'b1', now: 10 });
    expect(viewOf(s, 10).toast).toBe('連線中斷，閒 100、莊 100 沒有送出');
    expect(viewOf(s, 10).areas.P.chips).toEqual([]);
  });

  it('局號不符不說「沒有扣積分」', () => {
    const s = msg(confirm(place(seated(), 'B')), {
      type: 'rejected',
      roundId: 't-1',
      betId: 'b1',
      reason: 'round-mismatch',
    });
    expect(viewOf(s, 0).toast).not.toBe('');
    expect(viewOf(s, 0).toast).not.toMatch(/扣/);
  });

  it('押上局：把上一局確認過的注放成未確認的籌碼', () => {
    let s = msg(confirm(place(seated(), 'B')), {
      type: 'accepted',
      roundId: 't-1',
      bet: { id: 'b1', area: 'B', amount: 100, state: 'accepted' },
      balance: 9_900,
    });
    expect(viewOf(s, 0).canAgain).toBe(false);
    s = msg(
      s,
      { type: 'opened', roundId: 't-2', seedCommit: '', closesAtMs: CLOSES + 20_000 },
      20_000,
    );
    s = msg(s, { type: 'pong', clientTimeMs: 20_000, serverTimeMs: OFFSET + 20_000 }, 20_000);
    expect(viewOf(s, 20_000).canAgain).toBe(true);
    s = reduce(s, { type: 'again', now: 20_000 });
    expect(s.draft).toEqual({ P: 0, B: 100, T: 0 });
    expect(reduce(s, { type: 'clear' }).draft).toEqual({ P: 0, B: 0, T: 0 });
  });

  it('沒有積分了就改成重新領', () => {
    const v = viewOf(seated({ balance: 10 }), 0);
    expect(v.main).toEqual({ text: '重新領 10,000 積分', action: 'refill' });
    expect(
      viewOf(
        seated({
          balance: 0,
          myBets: [{ id: 'x', area: 'P', amount: 100, state: 'accepted' }],
        }),
        0,
      ).main.action,
    ).toBeNull();
  });
});

describe('快照重建各階段', () => {
  it('下注中：自己的注、倒數', () => {
    const s = seated({
      myBets: [{ id: 'x', area: 'P', amount: 300, state: 'accepted' }],
      balance: 9_700,
    });
    const v = viewOf(s, 0);
    expect(v.phase).toBe('open');
    expect(v.center).toBe('12'); // 距介面截止 11.9 秒，向上取整
    expect(v.canBet).toBe(true);
    expect(v.areas.P.chips).toEqual([{ kind: 'placed', text: '300' }]);
    const alive = msg(
      s,
      { type: 'pong', clientTimeMs: 8_000, serverTimeMs: OFFSET + 8_000 },
      8_000,
    );
    expect(viewOf(alive, 8_800).last).toBe(false);
    expect(viewOf(alive, 9_000).last).toBe(true);
  });

  it('結果展示中：勝方、自己的結果、下一局倒數', () => {
    const v = viewOf(
      seated({
        phase: 'result',
        dealt,
        lastResult: won,
        resultUntilMs: OFFSET + 3_000,
        history: ['P', 'B', 'P'],
      }),
      500,
    );
    expect(v.winner).toBe('P');
    expect(v.amount).toBe('你贏 100');
    expect(v.main.text).toBe('下一局 3 秒');
    expect(v.history).toEqual(['P', 'B', 'P']);
    expect(v.toast).toBe('');
  });

  it('錯過的上一局用提示條說一句', () => {
    expect(viewOf(seated({ roundId: 't-2', lastResult: won }), 0).toast).toBe('上一局你贏 100');
    const voided = { ...won, voided: true };
    expect(viewOf(seated({ roundId: 't-2', lastResult: voided }), 0).toast).toBe(
      '上一局作廢，積分已退回',
    );
  });

  it('停桌：說原因', () => {
    const v = viewOf(seated({ phase: 'paused', pauseReason: 'maintenance' }), 0);
    expect(v.overlay?.title).toBe('牌桌暫停');
    expect(v.canBet).toBe(false);
  });

  it('作廢：提示條留到下一局', () => {
    let s = msg(seated(), { type: 'voided', roundId: 't-1', seed: '' });
    expect(viewOf(s, 0).phase).toBe('void');
    s = msg(s, { type: 'opened', roundId: 't-2', seedCommit: '', closesAtMs: CLOSES });
    expect(viewOf(s, 0).toast).toBe('本局作廢，積分已退回');
  });
});

describe('斷線與重連', () => {
  const lost = (s: GameState): GameState =>
    reduce(s, { type: 'conn', conn: 'reconnecting', note: '', now: 100 });

  it('斷線時停用下注、收回未確認的籌碼', () => {
    const s = lost(place(seated(), 'P'));
    expect(draftTotal(s)).toBe(0);
    expect(viewOf(s, 100).canBet).toBe(false);
    expect(viewOf(s, 100).overlay?.title).toBe('重新連線中');
    expect(viewOf(reduce(s, { type: 'conn', conn: 'open', note: '', now: 200 }), 200).canBet).toBe(
      false, // 收到快照之前不能下注
    );
  });

  it('快照有這注就照快照；沒有就是沒送到，不補送', () => {
    const s = lost(confirm(place(place(seated(), 'P'), 'B')));
    const again = msg(
      reduce(s, { type: 'conn', conn: 'open', note: '', now: 200 }),
      snapshot({
        serverTimeMs: OFFSET + 200,
        myBets: [{ id: 'p1', area: 'P', amount: 100, state: 'accepted' }],
        balance: 9_900,
      }),
      200,
    );
    expect(viewOf(again, 200).areas.P.chips).toEqual([{ kind: 'placed', text: '100' }]);
    expect(viewOf(again, 200).areas.B.chips).toEqual([]);
    expect(viewOf(again, 200).toast).toBe('莊 100 沒有送到，沒有扣積分');
  });

  it('斷線期間換了局：不說沒有扣積分', () => {
    const s = lost(confirm(place(seated(), 'B')));
    const again = msg(
      reduce(s, { type: 'conn', conn: 'open', note: '', now: 200 }),
      snapshot({ serverTimeMs: OFFSET + 200, roundId: 't-2' }),
      200,
    );
    expect(viewOf(again, 200).toast).not.toMatch(/沒有扣/);
  });

  it('6 秒沒有 Pong：網路不穩，停用下注', () => {
    const s = seated();
    expect(viewOf(s, 6_000).net).toBe('ok');
    expect(viewOf(s, 6_001).net).toBe('weak');
    const v = viewOf(s, 6_001);
    expect(v.canBet).toBe(false);
    expect([v.center, v.sub, v.counting, v.last]).toEqual(['暫停下注', '網路不穩', false, false]);
    expect(Object.values(v.areas).map((a) => a.look)).toEqual(['dim', 'dim', 'dim']);
    expect(viewOf(place(s, 'P', 6_001), 6_001).toast).toBe('網路不穩，暫停下注');
  });

  it('被別的分頁取代：給繼續的按鈕', () => {
    const s = reduce(seated(), { type: 'conn', conn: 'replaced', note: '', now: 0 });
    expect(viewOf(s, 0).overlay).toMatchObject({
      title: '在別的分頁開著',
      action: { kind: 'resume', text: '在這裡繼續' },
    });
  });
});

describe('結果演出（art-direction §6.1）', () => {
  // 發牌開始 = CLOSES（本機 12,000）；四張的局 deal_until = +3,300，結果在本機 15,320 到。
  const ARRIVE = 15_320;
  const S = ARRIVE; // 本機毫秒；伺服器 = OFFSET + 本機
  const until = CLOSES + 7_320;
  function played(returns: MyResult['returns'], winner: Area, bets: [Area, number][]): GameState {
    let s = seated();
    let balance = 10_000;
    for (const [area, amount] of bets) {
      balance -= amount;
      s = msg(s, {
        type: 'accepted',
        roundId: 't-1',
        bet: { id: `${area}1`, area, amount, state: 'accepted' },
        balance,
      });
    }
    s = msg(s, { type: 'closed', roundId: 't-1' });
    s = msg(s, { type: 'dealt', dealt: { ...dealt, winner } });
    s = msg(s, { type: 'result', seed: '', roundId: 't-1', winner, resultUntilMs: until }, ARRIVE);
    const back = returns.reduce((n, b) => n + b.returned, 0);
    return msg(
      s,
      { type: 'my-result', result: { ...won, returns, balance: balance + back } },
      ARRIVE + 10,
    );
  }
  const winP = played([{ betId: 'P1', area: 'P', amount: 100, returned: 200 }], 'P', [['P', 100]]);

  it('勝方亮：中間大字、勝方區亮、主按鈕是略過；籤、積分、路單還沒變', () => {
    const v = viewOf(winP, S);
    expect([v.winner, v.center, v.areas.P.look, v.areas.B.look]).toEqual([
      'P',
      '閒贏',
      'win',
      'dim',
    ]);
    expect(v.areas.P.chips).toEqual([{ kind: 'placed', text: '100' }]);
    expect([v.balance, v.amount, v.up]).toEqual(['9,900', '', false]);
    expect(v.history).toEqual(['P', 'B']);
    expect(v.main).toEqual({ text: '略過', action: 'skip' });
    expect(v.step).toBe('win');
  });

  it('收輸的籌碼時，輸的籤換成「沒中」；派彩時，贏的籤換成「拿回」', () => {
    const s = played(
      [
        { betId: 'P1', area: 'P', amount: 100, returned: 200 },
        { betId: 'B1', area: 'B', amount: 100, returned: 0 },
      ],
      'P',
      [
        ['P', 100],
        ['B', 100],
      ],
    );
    expect(viewOf(s, S + 499).areas.B.chips).toEqual([{ kind: 'placed', text: '100' }]);
    expect(viewOf(s, S + 500).areas.B.chips).toEqual([{ kind: 'lost', text: '沒中 100' }]);
    expect(viewOf(s, S + 1_099).areas.P.chips).toEqual([{ kind: 'placed', text: '100' }]);
    expect(viewOf(s, S + 1_100).areas.P.chips).toEqual([
      { kind: 'won', text: '拿回 200（含本金）' },
    ]);
  });

  it('籌碼到了積分才變，結果字與路單最新一顆同時出現；演完主按鈕換回下一局', () => {
    expect(viewOf(winP, S + 2_199).balance).toBe('9,900');
    const v = viewOf(winP, S + 2_200);
    expect([v.balance, v.amount, v.up]).toEqual(['10,100', '你贏 100', true]);
    expect(v.history).toEqual(['P', 'B', 'P']);
    expect(viewOf(winP, S + 2_599).main.action).toBe('skip');
    expect(viewOf(winP, S + 2_600).main).toEqual({ text: '下一局 2 秒', action: null });
  });

  it('自己的結果比這局的結果先到：積分、結果字、路單照樣等籌碼到了才變', () => {
    let s = msg(seated(), {
      type: 'accepted',
      roundId: 't-1',
      bet: { id: 'P1', area: 'P', amount: 100, state: 'accepted' },
      balance: 9_900,
    });
    s = msg(msg(s, { type: 'closed', roundId: 't-1' }), { type: 'dealt', dealt });
    s = msg(s, { type: 'my-result', result: won }, ARRIVE - 10);
    const early = viewOf(s, ARRIVE - 10);
    expect([early.phase, early.balance, early.amount]).toEqual(['dealing', '9,900', '']);
    expect(early.history).toEqual(['P', 'B']);
    const result = { roundId: 't-1', winner: 'P', seed: '', resultUntilMs: until } as const;
    s = msg(s, { type: 'result', ...result }, ARRIVE);
    for (const at of [0, 499, 1_100, 2_199, 2_200, 2_600]) {
      expect(viewOf(s, S + at), String(at)).toEqual({
        ...viewOf(winP, S + at),
        toast: viewOf(s, S + at).toast,
        panel: viewOf(s, S + at).panel,
      });
    }
  });

  it('全桌各區的金額與自己拿回的積分交給畫面算飛哪幾枚', () => {
    let s = msg(winP, {
      type: 'totals',
      roundId: 't-1',
      totals: {
        P: { amount: 600, players: 2 },
        B: { amount: 1_000, players: 1 },
        T: { amount: 0, players: 0 },
      },
    });
    s = { ...s };
    const v = viewOf(s, S + 600);
    expect([v.areas.P.stake, v.areas.B.stake, v.areas.T.stake]).toEqual([600, 1_000, 0]);
    expect([v.areas.P.back, v.areas.B.back]).toEqual([200, 0]);
  });

  it('和局時押閒拿回本金：籤與結果字都只寫「退回」，不亮金', () => {
    const s = played([{ betId: 'P1', area: 'P', amount: 100, returned: 100 }], 'T', [['P', 100]]);
    expect(viewOf(s, S + 1_100).areas.P.chips).toEqual([{ kind: 'back', text: '退回 100' }]);
    const v = viewOf(s, S + 2_200);
    expect([v.amount, v.up, v.balance]).toEqual(['退回 100', false, '10,000']);
  });

  // 部署後的檢查（L6）在瀏覽器裡等這些字；開和約一成才遇到，前端改了字而腳本沒跟上，會到部署後才紅（L-825）。
  it.each<[string, Area, number]>([
    ['莊贏', 'B', 195],
    ['和局', 'T', 100],
    ['閒贏', 'P', 0],
  ])('部署後檢查等的字和前端一致：押莊 100、開「%s」', (center, winner, returned) => {
    const v = viewOf(
      played([{ betId: 'B1', area: 'B', amount: 100, returned }], winner, [['B', 100]]),
      S + 2_200,
    );
    const row = new RegExp(`${center}: \\[.+, \`(.+)\`\\]`).exec(smoke)?.[1];
    const want = row?.replaceAll('${STAKE * 0.95}', '95').replaceAll('${STAKE}', '100');
    expect([v.center, v.amount]).toEqual([center, want]);
  });

  it('略過：直接跳到最後，不改結果與積分', () => {
    const s = reduce(winP, { type: 'skip', now: S + 600 });
    const v = viewOf(s, S + 600);
    expect([v.balance, v.amount, v.step]).toEqual(['10,100', '你贏 100', 'done']);
    expect(v.history).toEqual(['P', 'B', 'P']);
    expect(v.areas.P.chips).toEqual([{ kind: 'won', text: '拿回 200（含本金）' }]);
    expect(s.balance).toBe(winP.balance);
  });

  it('重新整理或重連進來時不補播：直接是最後狀態', () => {
    const s = seated({
      phase: 'result',
      dealt,
      resultUntilMs: until,
      history: ['P', 'B', 'P'],
      balance: 10_100,
      lastResult: won,
    });
    const v = viewOf(s, 0);
    expect([v.balance, v.amount, v.step, v.history.length]).toEqual([
      '10,100',
      '你贏 100',
      'done',
      3,
    ]);
  });

  it('下一局開了，上一局的演出就收掉', () => {
    const s = msg(
      winP,
      { type: 'opened', roundId: 't-2', seedCommit: '', closesAtMs: CLOSES + 30_000 },
      S + 700,
    );
    const v = viewOf(s, S + 700);
    expect([v.balance, v.step]).toEqual(['10,100', 'none']);
    expect(v.history).toEqual(['P', 'B', 'P']);
  });
});

describe('瞇牌（art-direction §6.1）', () => {
  // 閒 3♣ 2♦ = 5 補 4♠ → 9；莊 K♠ 6♥ = 6：閒贏。補牌的翻牌時刻 = 發牌開始 + 3,800（本機 15,800）。
  const five: Dealt = {
    roundId: 't-1',
    winner: 'P',
    playerPoints: 9,
    bankerPoints: 6,
    cards: [
      { card: 41, side: 'P', revealAtMs: CLOSES + 700 },
      { card: 12, side: 'B', revealAtMs: CLOSES + 1_400 },
      { card: 27, side: 'P', revealAtMs: CLOSES + 2_100 },
      { card: 18, side: 'B', revealAtMs: CLOSES + 2_800 },
      { card: 3, side: 'P', revealAtMs: CLOSES + 3_800 },
    ],
  };
  function dealing(bet: boolean): GameState {
    let s = seated();
    if (bet) {
      s = msg(s, {
        type: 'accepted',
        roundId: 't-1',
        bet: { id: 'P1', area: 'P', amount: 100, state: 'accepted' },
        balance: 9_900,
      });
    }
    return msg(msg(s, { type: 'closed', roundId: 't-1' }), { type: 'dealt', dealt: five });
  }

  it('有注的玩家在牌背發出後按住：翻牌時刻起瞇牌，按「直接開」就開', () => {
    let s = reduce(dealing(true), { type: 'squeeze', act: 'hold', now: 15_500 });
    expect(viewOf(s, 15_500).squeeze?.state).toBe('offer');
    expect(viewOf(s, 15_800).squeeze?.state).toBe('peek');
    expect(faceUp(viewOf(s, 16_500).cards.P)).toEqual([41, 27]);
    s = reduce(s, { type: 'squeeze', act: 'open', now: 16_500 });
    expect(viewOf(s, 16_500).squeeze).toBeNull();
    expect(faceUp(viewOf(s, 16_500).cards.P)).toEqual([41, 27, 3]);
  });

  it('沒按的玩家、沒押的玩家：照常在翻牌時刻翻開', () => {
    for (const s of [
      dealing(true),
      reduce(dealing(false), { type: 'squeeze', act: 'hold', now: 15_500 }),
    ]) {
      expect(viewOf(s, 15_800).squeeze).toBeNull();
      expect(faceUp(viewOf(s, 15_800).cards.P)).toEqual([41, 27, 3]);
    }
  });

  it('說明誰補：補牌的牌背發出時寫在中間', () => {
    expect(viewOf(dealing(false), 15_300).sub).toBe('閒 5 點，補牌');
  });
});
