// 驗算面板的重算（game-rules §4、§9）：數字全部來自數學規格的測試向量（neon-orchard §11、neon-quarry §10、neon-glacier §10），
// 和伺服器的 internal/fair 用同一組；這裡對不上，代表瀏覽器和伺服器算的不是同一件事。
import { describe, expect, test } from 'vitest';
import type { HistoryEntry, Round, TitleView, Win } from '../shared/domain';
import { TITLES } from '../shared/title';
import { NEON_GEODE } from '../shared/titles/neon-geode';
import { NEON_GLACIER } from '../shared/titles/neon-glacier';
import { NEON_ORCHARD } from '../shared/titles/neon-orchard';
import { NEON_QUARRY } from '../shared/titles/neon-quarry';
import { accept, commitOf, keyOf, replay, verifiable, verify, versionHash } from './verify';
import type { KnownSeed } from './verify';

const SERVER = '000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f';
const CLIENT = 'player-seed-01';
const K = 'dc8d33d3fafc78cd8ed9339ce7e3d9dcac0cbbca01011299c8886538abeddfb3';

const HASH = {
  'neon-orchard': {
    rtp96: 'b5837e5a18a0422cb0177cf2cadc51e3e90da91401d1665de5ef8ed5a18088b5',
    rtp94: '9fd8a3529d0e13b3870274b66f389a36b67a8ec50564e68b7316bef22ff8a98a',
    rtp92: '8782c05eb901caeed5b29bee6b5180f99f8bf65163ea008a325f096c377ddb9a',
  },
  'neon-quarry': {
    rtp96: '6ad47f32d9864411ca773a3a7e833993bced9a867868395c5111738fd6e78626',
    rtp94: 'f565c9104fb0ffddee923953bc3eadb34e6a172626598fcac2ffa17df11f1caf',
    rtp92: '76a3f5ed53423ee70ebc2349254303c8ed7b7da92e16d9e2847cef698593d7ad',
  },
} as const;

const COMMIT = {
  'neon-orchard': {
    rtp96: '5d7e1d6a4a50d685d1e8fe3a47cc4b88c02cbb3d6a4d6bbddb998506624866e9',
    rtp94: 'f5e6ee4760e349cefad84a2a1fedd80922b0d7acc3c1d09e8118acf06748bf33',
    rtp92: '6576abe9471554369a222dde74fc6d0708e61104b12b811a52c2017fe7a38bc5',
  },
  'neon-quarry': {
    rtp96: '695b5d722536d1df8c430c0f127bf56998aa5d92475d14ef6ca01bbcc70df04e',
    rtp94: '9c1a626d9ff02c52a711f18a7461034729c4d37c6df0ad9216f18d0cd55dd86a',
    rtp92: '6412d9c89e54bbe21a8bebebedf1342544e7676d626de7668c69b955886308e7',
  },
} as const;

type VersionId = 'rtp96' | 'rtp94' | 'rtp92';

/** 規格表格的盤面（上／中／下三列，每列第 1 到第 5 輪）轉成局紀錄的順序（第 1 輪由上到下，再第 2 輪…）。 */
function board(t: TitleView, rows: string): string[] {
  const byCode = new Map(t.symbols.map((s) => [s.code, s.id]));
  const grid = rows.split('/').map((r) => r.trim().split(' '));
  const out: string[] = [];
  for (let reel = 0; reel < t.reels; reel++) {
    for (const row of grid) out.push(byCode.get(row[reel] ?? '') ?? '?');
  }
  return out;
}

const win = (line: number, symbol: string, count: number, multiplier: number): Win => ({
  line,
  symbol,
  count,
  multiplier,
  amount: multiplier,
});

interface Vector {
  readonly v: VersionId;
  readonly nonce: number;
  readonly stops: number[];
  readonly board: string;
  readonly wins: Win[];
}

const ORCHARD: Vector[] = [
  {
    v: 'rtp96',
    nonce: 0,
    stops: [12, 14, 24, 6, 11],
    board: 'G M M M C / P C C C P / L P G L L',
    wins: [],
  },
  {
    v: 'rtp96',
    nonce: 5,
    stops: [1, 12, 6, 12, 13],
    board: 'W B M B L / 7 L C L M / M M L M G',
    wins: [win(4, 'LEMON', 5, 100)],
  },
  {
    v: 'rtp96',
    nonce: 42,
    stops: [0, 12, 0, 14, 18],
    board: 'B B W M B / W L 7 C P / 7 M B P L',
    wins: [win(2, 'BELL', 3, 30), win(6, 'BELL', 3, 30)],
  },
  {
    v: 'rtp96',
    nonce: 51,
    stops: [14, 24, 28, 21, 19],
    board: 'L M L P P / C C C B L / B G W L P',
    wins: [win(1, 'CHERRY', 3, 8)],
  },
  {
    v: 'rtp96',
    nonce: 6901,
    stops: [1, 0, 29, 3, 23],
    board: 'W W C L L / 7 7 W P M / M B 7 G B',
    // 線 8 是 W W W G B：同分記 WILD（engine.md §5.3 第 3 步）
    wins: [
      win(1, 'SEVEN', 3, 50),
      win(2, 'CHERRY', 3, 8),
      win(4, 'SEVEN', 3, 50),
      win(8, 'WILD', 3, 50),
      win(10, 'SEVEN', 3, 50),
    ],
  },
  {
    v: 'rtp94',
    nonce: 0,
    stops: [12, 14, 24, 6, 11],
    board: 'M M M M G / G C C C C / P P G L P',
    wins: [win(2, 'MELON', 4, 80)],
  },
  {
    v: 'rtp94',
    nonce: 11885,
    stops: [0, 0, 0, 19, 3],
    board: 'G W W G G / W 7 7 C L / 7 B B P M',
    wins: [
      win(1, 'SEVEN', 3, 50),
      win(2, 'GRAPE', 5, 150),
      win(5, 'SEVEN', 3, 50),
      win(6, 'WILD', 3, 50),
      win(7, 'BELL', 3, 30),
    ],
  },
  {
    v: 'rtp92',
    nonce: 0,
    stops: [12, 14, 24, 6, 11],
    board: 'C M M M G / B C C C B / P P G L P',
    wins: [win(10, 'CHERRY', 4, 20)],
  },
];

const QUARRY: Vector[] = [
  ...(['rtp96', 'rtp94', 'rtp92'] as const).flatMap((v): Vector[] => [
    {
      v,
      nonce: 0,
      stops: [12, 14, 24, 6, 11],
      board: 'K R E D B / E E B D A / J J A D R',
      wins: [win(0, 'EMERALD', 3, 10)],
    },
    {
      v,
      nonce: 1,
      stops: [2, 7, 12, 14, 25],
      board: 'R D A K B / Q D K R A / B J R E K',
      wins: [],
    },
    {
      v,
      nonce: 62,
      stops: [11, 16, 29, 12, 4],
      board: 'Q J J A A / K W W Q D / E Q R K D',
      wins: [win(0, 'EMERALD', 3, 10), win(0, 'KING', 4, 9), win(0, 'QUEEN', 4, 16)],
    },
    {
      v,
      nonce: 927,
      stops: [6, 5, 5, 8, 7],
      board: 'D K K D D / D D D J Q / A D D W J',
      wins: [win(0, 'DIAMOND', 5, 4800)],
    },
  ]),
  {
    v: 'rtp96',
    nonce: 41,
    stops: [26, 28, 19, 10, 22],
    board: 'A Q B W K / K J A B R / Q W K A E',
    wins: [win(0, 'ACE', 4, 20), win(0, 'KING', 5, 30)],
  },
  {
    v: 'rtp94',
    nonce: 41,
    stops: [26, 28, 19, 10, 22],
    board: 'J Q B W K / K J A B R / Q W K A E',
    wins: [win(0, 'KING', 5, 30)],
  },
  {
    v: 'rtp92',
    nonce: 41,
    stops: [26, 28, 19, 10, 22],
    board: 'J Q B W K / K J A B R / Q W K A E',
    wins: [win(0, 'KING', 5, 30)],
  },
];

const version = (t: TitleView, id: string) => {
  const v = t.versions.find((x) => x.id === id);
  if (v === undefined) throw new Error(`沒有 ${id}`);
  return v;
};

describe.each([
  [NEON_ORCHARD, ORCHARD],
  [NEON_QUARRY, QUARRY],
] as const)('$id 的測試向量', (t, vectors) => {
  const id = t.id as keyof typeof HASH;

  test.each(['rtp96', 'rtp94', 'rtp92'] as const)('%s：版本雜湊與承諾', (v) => {
    expect(versionHash(t, version(t, v))).toBe(HASH[id][v]);
    expect(commitOf(SERVER, HASH[id][v], 1)).toBe(COMMIT[id][v]);
  });

  test('金鑰 K', () => {
    expect(keyOf(SERVER, CLIENT)).toBe(K);
  });

  test.each(vectors)('$v nonce $nonce：停點、盤面、贏分', (x) => {
    const got = replay(t, version(t, x.v), K, x.nonce, 1);
    expect(got.stops).toEqual(x.stops);
    expect(got.window).toEqual(board(t, x.board));
    expect(got.wins).toEqual(x.wins);
    expect(got.totalWin).toBe(x.wins.reduce((a, w) => a + w.amount, 0));
  });

  test('贏分是倍數乘線注', () => {
    const x = vectors.find((v) => v.wins.length > 0);
    if (x === undefined) throw new Error('沒有中獎的向量');
    const got = replay(t, version(t, x.v), K, x.nonce, 5);
    expect(got.wins.map((w) => w.amount)).toEqual(x.wins.map((w) => w.multiplier * 5));
  });
});

test('拒絕取樣：2^64 mod n 之上的值丟掉重抽（game-rules §4）', () => {
  const top = 1n << 64n;
  // n = 30：2^64 mod 30 = 16，接受區間是 [0, 2^64 − 16)
  expect(accept(top - 17n, 30)).toBe(Number((top - 17n) % 30n));
  expect(accept(top - 16n, 30)).toBeNull();
  expect(accept(top - 1n, 30)).toBeNull();
  expect(accept(0n, 30)).toBe(0);
  // n 是 2 的冪：沒有餘數，全部接受
  expect(accept(top - 1n, 32)).toBe(31);
});

// ───────────── 整局驗算（game-rules §9 的五個步驟） ─────────────

const V96 = HASH['neon-orchard'].rtp96;

/** 霓虹果園 rtp96 的一局，線注 2；欄位全是伺服器會送來的值。 */
function orchardRound(nonce: number, over: Partial<Round> = {}): Round {
  const x = ORCHARD.find((v) => v.v === 'rtp96' && v.nonce === nonce);
  if (x === undefined) throw new Error(`沒有 nonce ${nonce}`);
  const wins = x.wins.map((w) => ({ ...w, amount: w.multiplier * 2 }));
  const totalWin = wins.reduce((a, w) => a + w.amount, 0);
  return {
    roundId: `r${nonce}`,
    titleId: 'neon-orchard',
    versionId: 'rtp96',
    versionHash: V96,
    rulesVersion: 1,
    lineBet: 2,
    totalBet: 20,
    commit: COMMIT['neon-orchard'].rtp96,
    clientSeed: CLIENT,
    nonce,
    stops: x.stops,
    window: board(NEON_ORCHARD, x.board),
    wins,
    totalWin,
    balanceBefore: 5000,
    balanceAfter: 5000 - 20 + totalWin,
    timeMs: 1_765_000_000_000,
    values: [],
    subs: [],
    ...over,
  };
}

const entry = (round: Round, serverSeed = SERVER): HistoryEntry => ({
  round,
  acked: true,
  serverSeed,
});

/** 不一致的欄位，照步驟收集。 */
function failed(
  t: TitleView,
  e: HistoryEntry,
  page: HistoryEntry[] = [e],
  limit = 50,
  known: readonly KnownSeed[] = [],
) {
  const v = verify(t, e, page, limit, known);
  if (v === null) throw new Error('沒有揭露');
  return Object.fromEntries(
    v.steps.filter((s) => !s.ok).map((s) => [s.key, s.diffs.map((d) => d.field)]),
  );
}

describe('整局驗算', () => {
  test('種子期還沒結束（沒有揭露的伺服器種子）：不能驗算', () => {
    expect(verify(NEON_ORCHARD, entry(orchardRound(0), ''), [], 50, [])).toBeNull();
  });

  test('伺服器誠實：七步都通過', () => {
    const e = entry(orchardRound(0));
    const v = verify(NEON_ORCHARD, e, [e], 50, [{ commit: e.round.commit, clientSeed: CLIENT }]);
    expect(v?.ok).toBe(true);
    expect(v?.steps.map((s) => [s.key, s.ok])).toEqual([
      ['commit', true],
      ['draw', true],
      ['data', true],
      ['result', true],
      ['nonce', true],
      ['seed', true],
      ['balance', true],
    ]);
  });

  // 總結論要分得出「玩家種子是不是你送出的」有沒有核對到（ui/historyCopy 的 verdictText）。
  test('記得這一期送出的玩家種子才算核對到；沒有這一期的紀錄照樣相符，但標明沒核對到', () => {
    const e = entry(orchardRound(0));
    const known = [{ commit: e.round.commit, clientSeed: CLIENT }];
    expect(verify(NEON_ORCHARD, e, [e], 50, known)).toMatchObject({
      ok: true,
      sentSeedKnown: true,
    });
    expect(verify(NEON_ORCHARD, e, [e], 50, [])).toMatchObject({ ok: true, sentSeedKnown: false });
    const other = [{ commit: 'not-this-epoch', clientSeed: CLIENT }];
    expect(verify(NEON_ORCHARD, e, [e], 50, other)).toMatchObject({ sentSeedKnown: false });
  });

  test('有中獎的局：每條線的贏分與總贏分都重算', () => {
    const e = entry(orchardRound(6901));
    // 紀錄頁滿了（50 局），更早的局看不到：只核對看得到的序號
    const v = verify(NEON_ORCHARD, e, [e], 1, []);
    expect(v?.ok).toBe(true);
  });

  test.each<[string, Partial<Round>, Record<string, string[]>]>([
    ['停點被改', { stops: [12, 14, 25, 6, 11] }, { result: ['stops[2]'] }],
    [
      '盤面被改',
      { window: ['MELON', ...orchardRound(0).window.slice(1)] },
      { result: ['window[0]'] },
    ],
    ['贏分被改', { wins: [win(4, 'LEMON', 5, 100)] }, { result: ['wins'] }],
    // 總贏分改了，餘額卻沒跟著改：第 7 步也抓得到
    ['總贏分被改', { totalWin: 10 }, { result: ['total_win'], balance: ['balance_after'] }],
    ['總押注和線注對不上', { totalBet: 10 }, { balance: ['total_bet', 'balance_after'] }],
    ['結算後的餘額對不上', { balanceAfter: 4000 }, { balance: ['balance_after'] }],
    ['結算前的餘額對不上', { balanceBefore: 6000 }, { balance: ['balance_after'] }],
    ['承諾被換', { commit: COMMIT['neon-orchard'].rtp94 }, { commit: ['commit'] }],
    // 規則版本或玩家種子不對時沒辦法重算結果：第 4 步不通過、沒有可比的欄位
    [
      '不認得的規則版本',
      { rulesVersion: 2 },
      { commit: ['commit'], draw: ['rules_version'], result: [] },
    ],
    ['玩家種子格式不對', { clientSeed: 'a b' }, { draw: ['client_seed'], result: [] }],
    ['版本 id 和版本雜湊對不上', { versionId: 'rtp94' }, { data: ['version_id'] }],
    ['別款的局', { titleId: 'neon-quarry' }, { data: ['title_id'] }],
  ])('%s：指出不一致的欄位', (_, over, want) => {
    expect(failed(NEON_ORCHARD, entry(orchardRound(0, over)))).toEqual(want);
  });

  test('贏分逐欄比對：筆數相同時指出哪一筆的哪一欄', () => {
    const r = orchardRound(5);
    const bumped = { ...r, wins: r.wins.map((w) => ({ ...w, amount: w.amount + 2 })) };
    // 紀錄頁上限 1 局：更早的局看不到，第 5 步只核對看得到的
    expect(failed(NEON_ORCHARD, entry(bumped), [entry(bumped)], 1)).toEqual({
      result: ['wins[0].amount'],
    });
    const relined = { ...r, wins: r.wins.map((w) => ({ ...w, line: 3 })) };
    expect(failed(NEON_ORCHARD, entry(relined), [entry(relined)], 1)).toEqual({
      result: ['wins[0].line'],
    });
  });

  test('揭露的伺服器種子不是這一期的：承諾對不上', () => {
    const other = 'ff'.repeat(32);
    expect(failed(NEON_ORCHARD, entry(orchardRound(0), other))).toMatchObject({
      commit: ['commit'],
    });
  });

  test('揭露的伺服器種子格式不對', () => {
    expect(failed(NEON_ORCHARD, entry(orchardRound(0), 'xyz'))).toMatchObject({
      commit: ['server_seed'],
    });
  });

  test('前端套件裡沒有這一版的款式資料：說找不到，結果無從重算', () => {
    const r = orchardRound(0, { versionHash: 'ab'.repeat(32) });
    const got = failed(NEON_ORCHARD, entry(r));
    expect(got['data']).toEqual(['version_hash']);
    expect(got['result']).toEqual([]);
  });

  describe('第 5 步：同一期的序號連續', () => {
    const at = (nonce: number) => entry(orchardRound(0, { nonce, roundId: `r${nonce}` }));

    test('看得到的局從 0 起連續：通過', () => {
      const page = [at(2), at(1), at(0)];
      // 只核對序號：第 1、2 局的停點不是向量，看第 5 步就好
      expect(
        verify(NEON_ORCHARD, at(0), page, 50, [])?.steps.find((s) => s.key === 'nonce')?.ok,
      ).toBe(true);
    });

    test('中間缺號：不通過', () => {
      const page = [at(3), at(1), at(0)];
      expect(failed(NEON_ORCHARD, at(0), page, 50)['nonce']).toEqual(['nonce']);
    });

    test('同一個序號出現兩次（伺服器重用序號）：不通過', () => {
      const twin = entry(orchardRound(0, { nonce: 1, roundId: 'twin' }));
      const page = [at(1), twin, at(0)];
      expect(failed(NEON_ORCHARD, at(0), page, 50)['nonce']).toEqual(['nonce']);
    });

    test('紀錄頁沒滿，最早的局卻不是序號 0：不通過', () => {
      const page = [at(2), at(1)];
      expect(failed(NEON_ORCHARD, at(1), page, 50)['nonce']).toEqual(['nonce']);
    });

    test('紀錄頁滿了：更早的局超出紀錄頁，只核對看得到的', () => {
      const page = [at(2), at(1)];
      expect(
        verify(NEON_ORCHARD, at(1), page, 2, [])?.steps.find((s) => s.key === 'nonce')?.ok,
      ).toBe(true);
    });

    test('別的種子期的局不算', () => {
      const other = entry(orchardRound(0, { nonce: 7, commit: 'c'.repeat(64), roundId: 'x' }));
      expect(
        verify(NEON_ORCHARD, at(0), [other, at(1), at(0)], 50, [])?.steps.find(
          (s) => s.key === 'nonce',
        )?.ok,
      ).toBe(true);
    });

    test('同一期的局版本雜湊不同：第 1 步不通過', () => {
      const odd = entry(
        orchardRound(0, { nonce: 1, roundId: 'r1', versionHash: HASH['neon-orchard'].rtp94 }),
      );
      expect(failed(NEON_ORCHARD, at(0), [odd, at(0)], 50)['commit']).toEqual([
        'rounds[r1].version_hash',
      ]);
    });
  });

  describe('第 6 步：同一期的玩家種子相同，也等於這個瀏覽器送出的', () => {
    const e = entry(orchardRound(0));
    const mine = { commit: e.round.commit, clientSeed: CLIENT };

    test('同一期另一局的玩家種子不同：不通過，指出是哪一局', () => {
      const odd = entry(orchardRound(0, { nonce: 1, roundId: 'r1', clientSeed: 'other' }));
      expect(failed(NEON_ORCHARD, e, [odd, e], 50)['seed']).toEqual(['rounds[r1].client_seed']);
    });

    test('這個瀏覽器記得這一期，送出的玩家種子不是紀錄上的：不通過', () => {
      const sent = [{ commit: e.round.commit, clientSeed: 'sent-by-me' }];
      expect(failed(NEON_ORCHARD, e, [e], 50, sent)).toEqual({ seed: ['sent.client_seed'] });
    });

    test('記得的是別的種子期：不拿來比，只核對同一期的局', () => {
      const elsewhere = [{ commit: 'c'.repeat(64), clientSeed: 'sent-by-me' }];
      const v = verify(NEON_ORCHARD, e, [e], 50, elsewhere);
      expect(v?.ok).toBe(true);
      expect(v?.steps.find((s) => s.key === 'seed')?.note).toBe(
        '這個瀏覽器沒有這一期的紀錄，只核對同一期的局都相同',
      );
    });

    // 同一個承諾送過兩個玩家種子：正式環境的承諾不會重複，L4 的固定伺服器種子讓每一期的承諾都一樣。
    // 這一頁記得的這一期在前、換種子揭露的上一期在後；舊的那一期的局要等於後面那個，不能只拿第一個比。
    test('同一個承諾記得兩個送出的玩家種子：等於其中一個就通過，兩個都不等才不通過', () => {
      const twice = [{ commit: e.round.commit, clientSeed: 'next-period' }, mine];
      expect(verify(NEON_ORCHARD, e, [e], 50, twice)?.ok).toBe(true);
      const neither = [
        { commit: e.round.commit, clientSeed: 'next-period' },
        { commit: e.round.commit, clientSeed: 'sent-by-me' },
      ];
      expect(failed(NEON_ORCHARD, e, [e], 50, neither)).toEqual({ seed: ['sent.client_seed'] });
    });

    test('記得這一期且相同：通過，並說明比過送出的值', () => {
      const v = verify(NEON_ORCHARD, e, [e], 50, [mine]);
      expect(v?.steps.find((s) => s.key === 'seed')).toMatchObject({
        ok: true,
        note: '和這個瀏覽器送出的玩家種子相同',
      });
    });
  });
});

// 驗算的判獎（judge）只算連線與 ways 的一般符號與百搭，不算 scatter 與免費遊戲（game-rules §2.4）。
// 加這類款式時這裡先紅：要一起改 judge 與它的規格測試向量，再改這條。
// 驗算還不會算 scatter 觸發的鎖定重轉（第三款 G11），這種款式標成不提供重算，紀錄頁才不會顯示「不符」；
// 收集條的 scatter 只存值、不觸發什麼（§9.4），照常重算（第五款 H11，verifyMeter.test.ts）。
// 之後新增有 scatter、卻不是這兩種的款式（例如免費遊戲），這條會紅，提醒要一起改判獎與 game-rules §2.4。
test('有觸發用的 scatter 的款式還不提供重算，收集條的與沒有 scatter 的照常重算', () => {
  for (const t of TITLES) {
    const meter = t.feature?.kind === 'meter' ? t.feature.symbol : null;
    const triggers = t.symbols.some((s) => s.kind === 'scatter' && s.id !== meter);
    expect(verifiable(t), t.id).toBe(!triggers);
  }
});

// ───────────── 第四款：連消（neon-glacier §10） ─────────────

const GLACIER_HASH = '5a18fe167f3a6233e3bd74b4bfda4198f574bc18c07fe4b743aaf091fe40a055';
const GLACIER_COMMIT = 'c89442bf965e3d2df6c944c996fe2012a5de494a11f0e56dd4a23635a6591ec2';

/** 規格 §10 下表的一列：第幾次掉落之後每輪的頂、盤面與中獎（倍數已乘倍數軌）。 */
interface Drop {
  readonly tops: number[];
  readonly board: string;
  readonly wins: Win[];
}

interface CascadeVector {
  readonly nonce: number;
  readonly stops: number[];
  readonly board: string;
  readonly wins: Win[];
  readonly drops: Drop[];
  readonly total: number;
}

const GLACIER: CascadeVector[] = [
  {
    nonce: 0,
    stops: [12, 14, 24, 6, 11],
    board: 'K P X S F / X X F S A / J J A S P',
    wins: [win(0, 'AXE', 3, 12)],
    drops: [{ tops: [11, 13, 23, 6, 11], board: 'Q I P S F / K P F S A / J J A S P', wins: [] }],
    total: 12,
  },
  {
    nonce: 1,
    stops: [2, 7, 12, 14, 25],
    board: 'P S A K F / I S K P I / F I P X K',
    wins: [],
    drops: [],
    total: 0,
  },
  {
    nonce: 17,
    stops: [22, 3, 22, 10, 17],
    board: 'Q X J W K / X A P F F / K K X I A',
    wins: [win(0, 'AXE', 4, 36)],
    drops: [
      {
        tops: [21, 2, 21, 9, 17],
        board: 'J F K J K / Q A J F F / K K P I A',
        wins: [win(0, 'KING', 3, 10)],
      },
      { tops: [20, 1, 20, 9, 17], board: 'K P I J K / J F J F F / Q A P I A', wins: [] },
    ],
    total: 46,
  },
  {
    nonce: 387,
    stops: [24, 4, 24, 6, 9],
    board: 'K A X S J / F K F S I / A S A S F',
    wins: [win(0, 'ACE', 3, 5)],
    drops: [
      {
        tops: [23, 3, 23, 6, 9],
        board: 'X X P S J / K K X S I / F S F S F',
        wins: [win(0, 'AXE', 3, 24)],
      },
      {
        tops: [22, 2, 22, 6, 9],
        board: 'Q F J S J / K K P S I / F S F S F',
        wins: [win(0, 'FLAKE', 3, 30)],
      },
      {
        tops: [21, 1, 21, 6, 9],
        board: 'J P K S J / Q K J S I / K S P S F',
        wins: [win(0, 'KING', 3, 25)],
      },
      {
        tops: [20, 0, 20, 6, 9],
        board: 'K W I S J / J P J S I / Q S P S F',
        wins: [win(0, 'JACK', 3, 24)],
      },
      // 第 2 輪的頂從 0 往前挪 1 格是 29（取餘數）
      {
        tops: [19, 29, 19, 6, 9],
        board: 'P J F S J / K P I S I / Q S P S F',
        wins: [win(0, 'PENGUIN', 3, 144)],
      },
      { tops: [18, 28, 18, 6, 9], board: 'I Q I S J / K J F S I / Q S I S F', wins: [] },
    ],
    total: 252,
  },
];

const subsOf = (t: TitleView, x: CascadeVector, bet = 1) =>
  x.drops.map((d, i) => ({
    index: i + 1,
    stops: d.tops,
    window: board(t, d.board),
    wins: d.wins.map((w) => ({ ...w, amount: w.multiplier * bet })),
    values: [],
  }));

describe('neon-glacier 的測試向量（連消，engine.md §5.7）', () => {
  const t = NEON_GLACIER;
  const v = version(t, 'rtp96');

  test('版本雜湊與承諾：標準文字含連消的參數', () => {
    expect(versionHash(t, v)).toBe(GLACIER_HASH);
    expect(commitOf(SERVER, GLACIER_HASH, 1)).toBe(GLACIER_COMMIT);
  });

  test.each(GLACIER)('nonce $nonce：基本局與每一次掉落', (x) => {
    const got = replay(t, v, K, x.nonce, 1);
    expect(got.stops).toEqual(x.stops);
    expect(got.window).toEqual(board(t, x.board));
    expect(got.wins).toEqual(x.wins);
    expect(got.subs).toEqual(subsOf(t, x));
    expect(got.totalWin).toBe(x.total);
  });

  test('線注 3：每一次掉落的贏分是（已乘倍數軌的）倍數乘線注', () => {
    const x = GLACIER.find((g) => g.nonce === 387);
    if (x === undefined) throw new Error('沒有 nonce 387');
    const got = replay(t, v, K, x.nonce, 3);
    expect(got.subs).toEqual(subsOf(t, x, 3));
    expect(got.totalWin).toBe(x.total * 3);
  });

  test('連消的款式提供重算；鎖定重轉的還沒有', () => {
    expect(verifiable(NEON_GLACIER)).toBe(true);
    expect(verifiable(NEON_GEODE)).toBe(false);
  });
});

// 版本雜湊要照 engine.md §3.6 把追加流程的機制寫成一行；寫錯時第三步（款式資料）永遠對不上。
// 第三款還不重算，但雜湊照樣核對，之後做重算時不用再對一次（neon-geode §的版本雜湊表）。
test('第三款的版本雜湊（標準文字含鎖定重轉的機制那一行）', () => {
  expect(versionHash(NEON_GEODE, version(NEON_GEODE, 'rtp96'))).toBe(
    'f254cc927c74d90e41e0ba807e4d1c666b98335b5403b068de6ec7aa109a00d2',
  );
});

/** 霓虹冰川 nonce 387 的一局（掉 6 次），線注 2。 */
function glacierRound(over: Partial<Round> = {}): Round {
  const x = GLACIER.find((g) => g.nonce === 387);
  if (x === undefined) throw new Error('沒有 nonce 387');
  const wins = x.wins.map((w) => ({ ...w, amount: w.multiplier * 2 }));
  return {
    roundId: 'g387',
    titleId: 'neon-glacier',
    versionId: 'rtp96',
    versionHash: GLACIER_HASH,
    rulesVersion: 1,
    lineBet: 2,
    totalBet: 50,
    commit: GLACIER_COMMIT,
    clientSeed: CLIENT,
    nonce: 387,
    stops: x.stops,
    window: board(NEON_GLACIER, x.board),
    wins,
    totalWin: x.total * 2,
    balanceBefore: 5000,
    balanceAfter: 5000 - 50 + x.total * 2,
    timeMs: 1_765_000_000_000,
    values: [],
    subs: subsOf(NEON_GLACIER, x, 2),
    ...over,
  };
}

describe('整局驗算：連消', () => {
  // 序號 387 不是 0：同一期更早的局不在這一頁時，第 5 步只說核對不到，不算不符；這裡只看結果那一步。
  const resultOf = (r: Round) => failed(NEON_GLACIER, entry(r), [entry(r)], 1)['result'];

  test('與紀錄相同時，結果那一步通過', () => {
    expect(resultOf(glacierRound())).toBeUndefined();
  });

  test('改動第 3 次掉落的盤面：標出是哪一次、哪一格', () => {
    const r = glacierRound();
    const subs = r.subs.map((s, i) =>
      i === 2 ? { ...s, window: s.window.map((id, j) => (j === 4 ? 'STAR' : id)) } : s,
    );
    expect(resultOf({ ...r, subs })).toEqual(['subs[2].window[4]']);
  });

  test('改動第 5 次掉落的贏分：贏分與總贏分都不符', () => {
    const r = glacierRound();
    const subs = r.subs.map((s, i) =>
      i === 4 ? { ...s, wins: s.wins.map((w) => ({ ...w, amount: w.amount + 2 })) } : s,
    );
    expect(
      resultOf({ ...r, subs, totalWin: r.totalWin + 2, balanceAfter: r.balanceAfter + 2 }),
    ).toEqual(['subs[4].wins[0].amount', 'total_win']);
  });

  test('少記一次掉落：子局數不符', () => {
    const r = glacierRound();
    expect(resultOf({ ...r, subs: r.subs.slice(0, 5) })).toEqual(['subs']);
  });
});
