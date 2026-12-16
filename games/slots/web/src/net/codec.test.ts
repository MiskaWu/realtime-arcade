import { create, toBinary } from '@bufbuild/protobuf';
import { expect, test } from 'vitest';
import { ClientMessageSchema, RejectCode, ServerMessageSchema } from '../gen/slots/v1/game_pb';
import { fromBinary } from '@bufbuild/protobuf';
import { NEON_GEODE } from '../shared/titles/neon-geode';
import { NEON_HIVE } from '../shared/titles/neon-hive';
import { NEON_QUARRY as T } from '../shared/titles/neon-quarry';
import { decode, encode } from './codec';

const wire = (payload: Parameters<typeof create<typeof ServerMessageSchema>>[1]) =>
  toBinary(ServerMessageSchema, create(ServerMessageSchema, payload));

test('下注帶局號、這一頁的款式、線注與承諾', () => {
  const m = fromBinary(
    ClientMessageSchema,
    encode({ type: 'spin', roundId: 'r', lineBet: 5, commit: 'c' }, T),
  );
  expect(m.payload.case).toBe('spin');
  expect(m.payload.value).toMatchObject({
    roundId: 'r',
    titleId: 'neon-quarry',
    lineBet: 5n,
    expectedCommit: 'c',
  });
});

test('拒絕碼轉成前端的分類', () => {
  const m = decode(
    wire({
      payload: {
        case: 'rejected',
        value: { roundId: 'r', code: RejectCode.INSUFFICIENT_CREDITS, balance: 7n },
      },
    }),
    T,
  );
  expect(m).toMatchObject({
    type: 'rejected',
    roundId: 'r',
    code: 'insufficient',
    balance: 7,
    unseen: null,
  });
});

test('盤面格數不對、整數超出安全範圍都是錯', () => {
  const round = { roundId: 'r', stops: [0, 0, 0, 0, 0], window: Array<string>(15).fill('ACE') };
  expect(decode(wire({ payload: { case: 'spinResult', value: { round } } }), T)).toMatchObject({
    type: 'spinResult',
  });
  expect(() =>
    decode(
      wire({ payload: { case: 'spinResult', value: { round: { ...round, window: ['ACE'] } } } }),
      T,
    ),
  ).toThrow();
  expect(() =>
    decode(
      wire({
        payload: { case: 'spinResult', value: { round: { ...round, totalWin: 1n << 60n } } },
      }),
      T,
    ),
  ).toThrow();
});

// 前端核對一局時要比玩家種子與序號（game-rules §2.3、§4），解碼不能丟掉它們。
test('一局帶玩家種子與序號，種子期帶下一個序號', () => {
  const round = {
    roundId: 'r',
    clientSeed: 'x',
    nonce: 7n,
    stops: [0, 0, 0, 0, 0],
    window: Array<string>(15).fill('ACE'),
  };
  expect(decode(wire({ payload: { case: 'spinResult', value: { round } } }), T)).toMatchObject({
    round: { clientSeed: 'x', nonce: 7 },
  });
  const seeds = { active: { commit: 'c', clientSeed: 'x', nextNonce: 8n } };
  expect(decode(wire({ payload: { case: 'seedActivated', value: { seeds } } }), T)).toMatchObject({
    active: { commit: 'c', clientSeed: 'x', nextNonce: 8 },
  });
});

// 驗算面板要的欄位（game-rules §9）：版本、版本雜湊、rules_version、倍數與時間，解碼不能丟掉。
test('紀錄頁：每一局帶驗算要的欄位、是否確認與揭露的伺服器種子', () => {
  const round = {
    roundId: 'r',
    titleId: 'neon-quarry',
    version: { id: 'rtp96', rtp: '1/2', hash: 'ab', rulesVersion: 1 },
    lineBet: 2n,
    totalBet: 50n,
    commit: 'c',
    clientSeed: 'x',
    nonce: 3n,
    stops: [1, 2, 3, 4, 5],
    window: Array<string>(15).fill('ACE'),
    wins: [{ line: 0, symbol: 'ACE', count: 5, multiplier: 40n, amount: 80n }],
    totalWin: 80n,
    balanceBefore: 100n,
    balanceAfter: 130n,
    timeMs: 1_765_000_000_123n,
  };
  const m = decode(
    wire({
      payload: {
        case: 'historyPage',
        value: {
          entries: [
            { round, acked: true, serverSeed: 'ff' },
            { round: { ...round, roundId: 'q' }, acked: false, serverSeed: '' },
          ],
        },
      },
    }),
    T,
  );
  expect(m).toEqual({
    type: 'historyPage',
    entries: [
      {
        acked: true,
        serverSeed: 'ff',
        round: {
          roundId: 'r',
          titleId: 'neon-quarry',
          versionId: 'rtp96',
          versionHash: 'ab',
          rulesVersion: 1,
          lineBet: 2,
          totalBet: 50,
          commit: 'c',
          clientSeed: 'x',
          nonce: 3,
          stops: [1, 2, 3, 4, 5],
          window: Array<string>(15).fill('ACE'),
          wins: [{ line: 0, symbol: 'ACE', count: 5, multiplier: 40, amount: 80 }],
          totalWin: 80,
          balanceBefore: 100,
          balanceAfter: 130,
          timeMs: 1_765_000_000_123,
          values: [],
          subs: [],
        },
      },
      expect.objectContaining({ acked: false, serverSeed: '' }) as unknown,
    ],
  });
});

// 盤面與中獎的符號會變成畫面上的圖（ui/symbols.ts 的 symbolImg 寫進 HTML）：不是這一款的符號在這裡就擋下，
// 之後的狀態層與畫面拿到的一定是款式資料裡的符號（#192 之後紀錄頁的快審）。
test('盤面或中獎有這一款沒有的符號是錯：主畫面與紀錄頁都一樣', () => {
  const window = Array<string>(15).fill('ACE');
  const ok = { roundId: 'r', stops: [0, 0, 0, 0, 0], window };
  const bad = (over: object) => ({ ...ok, ...over });
  const cases: Record<string, object> = {
    另一款的符號: { window: ['CHERRY', ...window.slice(1)] },
    大小寫不同: { window: ['Ace', ...window.slice(1)] },
    '帶 HTML 的字串': { window: [`"><img src=x onerror=alert(1)>`, ...window.slice(1)] },
    空字串: { window: ['', ...window.slice(1)] },
    中獎的符號不認得: {
      wins: [{ line: 0, symbol: 'CHERRY', count: 5, multiplier: 40n, amount: 80n }],
    },
  };
  expect(decode(wire({ payload: { case: 'spinResult', value: { round: ok } } }), T)).toMatchObject({
    type: 'spinResult',
  });
  for (const [name, over] of Object.entries(cases)) {
    const round = bad(over);
    expect(
      () => decode(wire({ payload: { case: 'spinResult', value: { round } } }), T),
      name,
    ).toThrow(/符號/);
    expect(
      () => decode(wire({ payload: { case: 'historyPage', value: { entries: [{ round }] } } }), T),
      `紀錄頁：${name}`,
    ).toThrow(/符號/);
  }
});

test('紀錄頁的局盤面格數不對也是錯', () => {
  const bad = { roundId: 'r', stops: [0, 0, 0, 0, 0], window: ['ACE'] };
  expect(() =>
    decode(wire({ payload: { case: 'historyPage', value: { entries: [{ round: bad }] } } }), T),
  ).toThrow();
});

test('換種子完成：帶揭露的舊伺服器種子與新的待啟用承諾', () => {
  const seeds = {
    active: {
      commit: 'c2',
      clientSeed: 'y',
      nextNonce: 0n,
      version: { hash: 'h', rulesVersion: 1 },
    },
    pending: { commit: 'p3', version: { id: 'rtp96', hash: 'h', rulesVersion: 1 } },
  };
  expect(
    decode(
      wire({ payload: { case: 'seedActivated', value: { seeds, revealedServerSeed: 'ab' } } }),
      T,
    ),
  ).toEqual({
    type: 'seedActivated',
    active: { commit: 'c2', clientSeed: 'y', version: 'h/1', nextNonce: 0 },
    pending: { commit: 'p3', version: 'h/1' },
    revealed: 'ab',
  });
});

test('Welcome 帶生效版本的 id', () => {
  const effective = { id: 'rtp94', rtp: '47/50', hash: 'h', rulesVersion: 1 };
  expect(decode(wire({ payload: { case: 'welcome', value: { effective } } }), T)).toMatchObject({
    versionId: 'rtp94',
    version: 'h/1',
    rtp: '47/50',
  });
});

test('讀紀錄帶筆數', () => {
  const m = fromBinary(ClientMessageSchema, encode({ type: 'history', limit: 50 }, T));
  expect(m.payload.case).toBe('history');
  expect(m.payload.value).toMatchObject({ limit: 50 });
});

test('局號已經用過和格式錯分開：前者不能說那一局沒有成立', () => {
  const reject = (code: RejectCode) =>
    decode(wire({ payload: { case: 'rejected', value: { roundId: 'r', code } } }), T);
  expect(reject(RejectCode.ROUND_ID_CONFLICT)).toMatchObject({ code: 'conflict' });
  expect(reject(RejectCode.INVALID_REQUEST)).toMatchObject({ code: 'invalid' });
});

test('不認得的訊息略過', () => {
  expect(decode(new Uint8Array(), T)).toBeNull();
});

test('伺服器忙碌和限流分開：兩者的退避間隔不同（game-rules §16，#85 G2）', () => {
  const reject = (code: RejectCode) =>
    decode(wire({ payload: { case: 'rejected', value: { roundId: 'r', code } } }), T);
  expect(reject(RejectCode.UNAVAILABLE)).toMatchObject({ code: 'busy' });
  expect(reject(RejectCode.RATE_LIMITED)).toMatchObject({ code: 'limited' });
});

test('鎖定重轉：面額與每一轉的面額照格子對齊轉成數字；沒有觸發的局兩者都是空的（game-rules §9.2）', () => {
  const window = Array<string>(15).fill('CLUSTER');
  const values = Array.from({ length: 15 }, (_, i) => BigInt(i % 3 === 0 ? 50 : 0));
  const after = Array.from({ length: 15 }, (_, i) => BigInt(i % 3 === 0 ? 50 : i === 1 ? 25 : 0));
  const round = {
    roundId: 'r',
    stops: [0, 0, 0, 0, 0],
    window,
    values,
    freeSpins: [{ index: 1, values: after }],
  };
  expect(
    decode(wire({ payload: { case: 'spinResult', value: { round } } }), NEON_GEODE),
  ).toMatchObject({
    type: 'spinResult',
    round: {
      values: values.map(Number),
      subs: [{ index: 1, stops: [], window: [], wins: [], values: after.map(Number) }],
    },
  });
  const plain = { roundId: 'r', stops: [0, 0, 0, 0, 0], window };
  expect(
    decode(wire({ payload: { case: 'spinResult', value: { round: plain } } }), NEON_GEODE),
  ).toMatchObject({ round: { values: [], subs: [] } });
});

test('面額的格數和盤面不同是錯', () => {
  const round = { roundId: 'r', stops: [0, 0, 0, 0, 0], window: Array<string>(15).fill('CLUSTER') };
  expect(() =>
    decode(
      wire({ payload: { case: 'spinResult', value: { round: { ...round, values: [1n] } } } }),
      NEON_GEODE,
    ),
  ).toThrow();
  expect(() =>
    decode(
      wire({
        payload: {
          case: 'spinResult',
          value: { round: { ...round, freeSpins: [{ index: 1, values: [1n, 2n] }] } },
        },
      }),
      NEON_GEODE,
    ),
  ).toThrow();
});

test('收集條：局帶局前、局後、花蜜格數與付出；Welcome 帶目前的收集條（game-rules §9.4、§12.7）', () => {
  const round = {
    roundId: 'r2',
    stops: [0, 0, 0, 0, 0],
    window: Array<string>(15).fill('NECTAR'),
    meterBefore: { cells: 17, banked: 136n, lastRoundId: 'r1' },
    meterAfter: { cells: 0, banked: 0n, lastRoundId: 'r2' },
    meterDrops: 3,
    meterPaid: 160n,
  };
  expect(
    decode(wire({ payload: { case: 'spinResult', value: { round } } }), NEON_HIVE),
  ).toMatchObject({
    round: {
      meter: {
        before: { cells: 17, banked: 136, lastRoundId: 'r1' },
        after: { cells: 0, banked: 0, lastRoundId: 'r2' },
        drops: 3,
        paid: 160,
      },
    },
  });
  const meter = { cells: 5, banked: 40n, lastRoundId: 'r9' };
  expect(decode(wire({ payload: { case: 'welcome', value: { meter } } }), NEON_HIVE)).toMatchObject(
    { meter: { cells: 5, banked: 40, lastRoundId: 'r9' } },
  );
  // 還沒玩過：伺服器帶 0 格、空局號，不是沒有這個欄位。
  expect(
    decode(wire({ payload: { case: 'welcome', value: { meter: {} } } }), NEON_HIVE),
  ).toMatchObject({ meter: { cells: 0, banked: 0, lastRoundId: '' } });
});

test('沒有收集條的款式：局沒有 meter、Welcome 的收集條是 null', () => {
  const plain = { roundId: 'r', stops: [0, 0, 0, 0, 0], window: Array<string>(15).fill('ACE') };
  const m = decode(wire({ payload: { case: 'spinResult', value: { round: plain } } }), T);
  expect(m?.type === 'spinResult' && 'meter' in m.round).toBe(false);
  expect(decode(wire({ payload: { case: 'welcome', value: {} } }), T)).toMatchObject({
    meter: null,
  });
});

test('收集條和款式對不上是錯：有收集條的款式缺了它、沒有的款式卻帶了它', () => {
  const window = Array<string>(15).fill('NECTAR');
  const half = {
    roundId: 'r',
    stops: [0, 0, 0, 0, 0],
    window,
    meterBefore: { cells: 1, banked: 8n, lastRoundId: '' },
  };
  expect(() =>
    decode(wire({ payload: { case: 'spinResult', value: { round: half } } }), NEON_HIVE),
  ).toThrow();
  expect(() => decode(wire({ payload: { case: 'welcome', value: {} } }), NEON_HIVE)).toThrow();
  const stray = { cells: 1, banked: 8n, lastRoundId: '' };
  expect(() =>
    decode(wire({ payload: { case: 'welcome', value: { meter: stray } } }), T),
  ).toThrow();
  const quarry = {
    roundId: 'r',
    stops: [0, 0, 0, 0, 0],
    window: Array<string>(15).fill('ACE'),
    meterBefore: stray,
    meterAfter: stray,
  };
  expect(() =>
    decode(wire({ payload: { case: 'spinResult', value: { round: quarry } } }), T),
  ).toThrow();
});
