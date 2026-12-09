import { create, toBinary } from '@bufbuild/protobuf';
import { expect, test } from 'vitest';
import { ClientMessageSchema, RejectCode, ServerMessageSchema } from '../gen/slots/v1/game_pb';
import { fromBinary } from '@bufbuild/protobuf';
import { decode, encode } from './codec';

const wire = (payload: Parameters<typeof create<typeof ServerMessageSchema>>[1]) =>
  toBinary(ServerMessageSchema, create(ServerMessageSchema, payload));

test('下注帶局號、款式、線注與承諾', () => {
  const m = fromBinary(
    ClientMessageSchema,
    encode({ type: 'spin', roundId: 'r', lineBet: 5, commit: 'c' }),
  );
  expect(m.payload.case).toBe('spin');
  expect(m.payload.value).toMatchObject({
    roundId: 'r',
    titleId: 'neon-orchard',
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
  expect(decode(wire({ payload: { case: 'spinResult', value: { round } } }))).toMatchObject({
    type: 'spinResult',
  });
  expect(() =>
    decode(
      wire({ payload: { case: 'spinResult', value: { round: { ...round, window: ['C'] } } } }),
    ),
  ).toThrow();
  expect(() =>
    decode(
      wire({
        payload: { case: 'spinResult', value: { round: { ...round, totalWin: 1n << 60n } } },
      }),
    ),
  ).toThrow();
});

test('不認得的訊息略過', () => {
  expect(decode(new Uint8Array())).toBeNull();
});
