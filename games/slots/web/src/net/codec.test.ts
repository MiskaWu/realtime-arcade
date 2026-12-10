import { create, toBinary } from '@bufbuild/protobuf';
import { expect, test } from 'vitest';
import { ClientMessageSchema, RejectCode, ServerMessageSchema } from '../gen/slots/v1/game_pb';
import { fromBinary } from '@bufbuild/protobuf';
import { decode, encode } from './codec';

const T = { id: 'neon-quarry', reels: 5, rows: 3 };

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
  const round = { roundId: 'r', stops: [0, 0, 0, 0, 0], window: Array<string>(15).fill('C') };
  expect(decode(wire({ payload: { case: 'spinResult', value: { round } } }), T)).toMatchObject({
    type: 'spinResult',
  });
  expect(() =>
    decode(
      wire({ payload: { case: 'spinResult', value: { round: { ...round, window: ['C'] } } } }),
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
    window: Array<string>(15).fill('C'),
  };
  expect(decode(wire({ payload: { case: 'spinResult', value: { round } } }), T)).toMatchObject({
    round: { clientSeed: 'x', nonce: 7 },
  });
  const seeds = { active: { commit: 'c', clientSeed: 'x', nextNonce: 8n } };
  expect(decode(wire({ payload: { case: 'seedActivated', value: { seeds } } }), T)).toMatchObject({
    active: { commit: 'c', clientSeed: 'x', nextNonce: 8 },
  });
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
