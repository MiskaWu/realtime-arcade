// 編解碼：proto 型別轉成領域型別的對映，以及壞訊息不當機。
import { create, fromBinary, toBinary } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import { Area, BetRejectReason, BetState, TablePhase } from '../gen/baccarat/v1/common_pb';
import type { ServerMessage } from '../gen/baccarat/v1/realtime_pb';
import { ClientMessageSchema, ServerMessageSchema } from '../gen/baccarat/v1/realtime_pb';
import { decodeServerMessage, encodePlaceBet } from './codec';

const decode = (payload: Parameters<typeof build>[0]) => decodeServerMessage(build(payload));
function build(payload: ServerMessage['payload']): Uint8Array {
  return toBinary(ServerMessageSchema, create(ServerMessageSchema, { payload }));
}
const ID = '000102030405060708090a0b0c0d0eff';

describe('上行', () => {
  it('下注：16 位元組的編號與押注區', () => {
    const bytes = encodePlaceBet({ roundId: 't-1', id: ID, area: 'B', amount: 500 });
    const p = fromBinary(ClientMessageSchema, bytes).payload;
    if (p.case !== 'placeBet') throw new Error('不是下注');
    expect(p.value.roundId).toBe('t-1');
    expect([...p.value.betId]).toEqual([0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 255]);
    expect(p.value.area).toBe(Area.BANKER);
    expect(p.value.amount).toBe(500);
  });
});

describe('下行', () => {
  it('快照', () => {
    const bytes = fromHexBytes(ID);
    const m = decode({
      case: 'tableSnapshot',
      value: snapshotValue({ betId: bytes }),
    });
    expect(m).toMatchObject({
      type: 'snapshot',
      phase: 'dealing',
      roundId: 't-9',
      balance: 9_900,
      history: ['P', 'T'],
      myBets: [{ id: ID, area: 'P', amount: 100, state: 'accepted' }],
      dealt: { winner: 'B', cards: [{ card: 415, side: 'B', revealAtMs: 1_700_000_000_123 }] },
      lastResult: null,
    });
  });

  it('被拒的原因', () => {
    const value = msgValue('betRejected', {
      betId: fromHexBytes(ID),
      reason: BetRejectReason.LATE,
    });
    expect(decodeServerMessage(value)).toEqual({
      type: 'rejected',
      roundId: 't-9',
      betId: ID,
      reason: 'late',
    });
  });

  it('壞訊息、空訊息、勝方不明：忽略', () => {
    expect(decodeServerMessage(new Uint8Array([255, 255, 255]))).toBeNull();
    expect(decodeServerMessage(new Uint8Array())).toBeNull();
    expect(decodeServerMessage(msgValue('roundResult', { winner: Area.UNSPECIFIED }))).toBeNull();
  });
});

function fromHexBytes(s: string): Uint8Array {
  return Uint8Array.from(s.match(/../g) ?? [], (h) => Number.parseInt(h, 16));
}

function msgValue(kind: 'betRejected' | 'roundResult', value: Record<string, unknown>): Uint8Array {
  return toBinary(
    ServerMessageSchema,
    create(ServerMessageSchema, { payload: { case: kind, value: { roundId: 't-9', ...value } } }),
  );
}

function snapshotValue(o: { betId: Uint8Array }) {
  const m = create(ServerMessageSchema, {
    payload: {
      case: 'tableSnapshot',
      value: {
        phase: TablePhase.DEALING,
        roundId: 't-9',
        balance: 9_900n,
        history: [Area.PLAYER, Area.TIE],
        myBets: [{ betId: o.betId, area: Area.PLAYER, amount: 100, state: BetState.ACCEPTED }],
        dealt: {
          roundId: 't-9',
          winner: Area.BANKER,
          cards: [{ card: 415, side: Area.BANKER, revealAtMs: 1_700_000_000_123n }],
        },
      },
    },
  });
  if (m.payload.case !== 'tableSnapshot') throw new Error('不是快照');
  return m.payload.value;
}
