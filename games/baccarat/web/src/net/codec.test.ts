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

  // 驗算（game-rules §5.4）只用伺服器送來的東西：承諾、公開的種子、牌與點數、每一注的結算。
  it('驗算要用的欄位：承諾、種子、點數、注單編號', () => {
    const commit = 'ab'.repeat(32);
    const seed = 'cd'.repeat(32);
    const snap = snapshotValue({ betId: fromHexBytes(ID) });
    snap.seedCommit = fromHexBytes(commit);
    if (snap.dealt !== undefined) {
      snap.dealt.playerPoints = 7;
      snap.dealt.bankerPoints = 9;
    }
    expect(decode({ case: 'tableSnapshot', value: snap })).toMatchObject({
      seedCommit: commit,
      dealt: { playerPoints: 7, bankerPoints: 9 },
    });
    const opened = msgValue('roundOpened', { seedCommit: fromHexBytes(commit), closesAtMs: 5n });
    expect(decodeServerMessage(opened)).toEqual({
      type: 'opened',
      roundId: 't-9',
      seedCommit: commit,
      closesAtMs: 5,
    });
    const result = msgValue('roundResult', { seed: fromHexBytes(seed), winner: Area.PLAYER });
    expect(decodeServerMessage(result)).toMatchObject({ type: 'result', seed, winner: 'P' });
    const mine = msgValue('myResult', {
      seed: fromHexBytes(seed),
      returns: [{ betId: fromHexBytes(ID), area: Area.PLAYER, amount: 100, returned: 200 }],
    });
    expect(decodeServerMessage(mine)).toMatchObject({
      type: 'my-result',
      result: { seed, returns: [{ betId: ID, area: 'P', amount: 100, returned: 200 }] },
    });
    const voided = msgValue('roundVoided', { seed: fromHexBytes(seed) });
    expect(decodeServerMessage(voided)).toEqual({ type: 'voided', roundId: 't-9', seed });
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

function msgValue(
  kind: 'betRejected' | 'roundResult' | 'roundOpened' | 'myResult' | 'roundVoided',
  value: Record<string, unknown>,
): Uint8Array {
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
