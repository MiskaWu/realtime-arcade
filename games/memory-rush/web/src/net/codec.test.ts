// proto → 領域型別：單元測試與「編碼 → 解碼 → 轉換」往返性質測試（docs/frontend.md §3）。
import { create, fromBinary, toBinary } from '@bufbuild/protobuf';
import fc from 'fast-check';
import { describe, expect, it } from 'vitest';
import {
  ErrorCode,
  NewsKind,
  RejectReason,
  RoomPhase,
  TargetKind,
} from '../gen/memoryrush/v1/common_pb';
import { ClientMessageSchema, ServerMessageSchema } from '../gen/memoryrush/v1/realtime_pb';
import { resolveWsUrl } from './api';
import {
  CodecError,
  decodeServerMessage,
  encodeFire,
  encodeHello,
  encodePing,
  hex64,
  safeNumber,
  unknownCounters,
} from './codec';

const u32 = fc.integer({ min: 0, max: 0xffffffff });
const small = fc.integer({ min: 0, max: 100000 });

function encodeServer(init: Parameters<typeof create<typeof ServerMessageSchema>>[1]): Uint8Array {
  return toBinary(ServerMessageSchema, create(ServerMessageSchema, init));
}

describe('上行', () => {
  it('Hello／Fire／Ping 可被解回', () => {
    const hello = fromBinary(ClientMessageSchema, encodeHello('tok', 12, 'b1'));
    expect(hello.payload).toMatchObject({
      case: 'hello',
      value: { protocolVersion: 1, roomToken: 'tok', lastSeenTick: 12, clientBuild: 'b1' },
    });
    const fire = fromBinary(ClientMessageSchema, encodeFire(3, 2500, 5, 77));
    expect(fire.payload).toMatchObject({
      case: 'fire',
      value: { clientSeq: 3, angle: 2500, bet: 5, clientTick: 77 },
    });
    const ping = fromBinary(ClientMessageSchema, encodePing(1234.7));
    expect(ping.payload).toMatchObject({ case: 'ping', value: { clientTimeMs: 1234n } });
  });

  it('Fire 上行訊息很小（protocol.md §7 估 13 位元組）', () => {
    expect(encodeFire(1000, 3982, 5, 1799).length).toBeLessThanOrEqual(16);
  });
});

describe('下行往返', () => {
  it('Frame 的每一種事件', () => {
    fc.assert(
      fc.property(
        u32,
        small,
        u32,
        fc.boolean(),
        fc.integer({ min: -100000, max: 100000 }),
        (tick, id, seq, flag, x) => {
          const bytes = encodeServer({
            payload: {
              case: 'frame',
              value: {
                tick,
                prices: [1, 2, 3, 4, 5],
                events: [
                  {
                    kind: {
                      case: 'bulletFired',
                      value: {
                        bulletId: id,
                        seat: 2,
                        clientSeq: seq,
                        angle: 300,
                        bet: 5,
                        fireTick: 9,
                      },
                    },
                  },
                  {
                    kind: {
                      case: 'spawned',
                      value: { targetId: id, kind: TargetKind.REFURB, pathId: 7, spawnTick: 8 },
                    },
                  },
                  {
                    kind: {
                      case: 'hit',
                      value: {
                        bulletId: id,
                        targetId: 1,
                        x,
                        y: 0 - x, // 0 - x：x = 0 時得 +0（-x 會是 -0，proto 解回 +0）
                        killed: flag,
                        payout: 150n,
                        fake: !flag,
                      },
                    },
                  },
                  { kind: { case: 'bulletExpired', value: { bulletId: id } } },
                  {
                    kind: {
                      case: 'marketNews',
                      value: {
                        news: NewsKind.PRODUCTION_CUT,
                        kind: TargetKind.MEMORY_MODULE,
                        magnitudeBp: 4500,
                        rampTicks: 40,
                      },
                    },
                  },
                  { kind: { case: 'phaseChanged', value: { phase: RoomPhase.BOSS } } },
                  {
                    kind: {
                      case: 'playerPresence',
                      value: { seat: 1, connected: flag, isBot: true },
                    },
                  },
                ],
              },
            },
          });
          const msg = decodeServerMessage(bytes);
          expect(msg?.type).toBe('frame');
          if (msg?.type !== 'frame') return;
          expect(msg.frame.tick).toBe(tick);
          expect(msg.frame.prices).toEqual([1, 2, 3, 4, 5]);
          expect(msg.frame.events).toEqual([
            {
              type: 'bulletFired',
              bulletId: id,
              seat: 2,
              clientSeq: seq,
              angle: 300,
              bet: 5,
              fireTick: 9,
            },
            { type: 'spawned', targetId: id, kind: 4, pathId: 7, spawnTick: 8 },
            {
              type: 'hit',
              bulletId: id,
              targetId: 1,
              x,
              y: 0 - x, // 0 - x：x = 0 時得 +0（-x 會是 -0，proto 解回 +0）
              killed: flag,
              payout: 150,
              fake: !flag,
            },
            { type: 'bulletExpired', bulletId: id },
            { type: 'marketNews', news: 1, kind: 2, magnitudeBp: 4500, rampTicks: 40 },
            { type: 'phaseChanged', phase: 4 },
            { type: 'playerPresence', seat: 1, connected: flag, isBot: true },
          ]);
        },
      ),
      { numRuns: 100 },
    );
  });

  it('Snapshot：uint64 轉 number、雜湊轉 16 位十六進位', () => {
    fc.assert(
      fc.property(
        fc.bigInt({ min: 0n, max: (1n << 64n) - 1n }),
        fc.integer({ min: 0, max: 2 ** 40 }),
        (h, chips) => {
          const msg = decodeServerMessage(
            encodeServer({
              payload: {
                case: 'snapshot',
                value: {
                  tick: 40,
                  phase: RoomPhase.PLAYING,
                  players: [
                    {
                      seat: 1,
                      displayName: 'a',
                      chips: BigInt(chips),
                      wagered: 2n,
                      paidOut: 3n,
                      inventoryUnits: [1, 2, 3, 4, 5],
                      lastClientSeq: 9,
                      nextFireTick: 44,
                    },
                  ],
                  targets: [{ id: 1, kind: TargetKind.MEMORY_MODULE, pathId: 3, spawnTick: 4 }],
                  bullets: [{ id: 5, seat: 1, bet: 2, angle: 3000, fireTick: 39, clientSeq: 9 }],
                  prices: [10000, 10000, 10000, 10000, 10000],
                  nextTargetId: 2,
                  nextBulletId: 6,
                  stateHash: h,
                },
              },
            }),
          );
          if (msg?.type !== 'snapshot') throw new Error('not snapshot');
          expect(msg.snapshot.stateHash).toBe(h.toString(16).padStart(16, '0'));
          expect(msg.snapshot.players[0]).toMatchObject({
            chips,
            wagered: 2,
            paidOut: 3,
            inventory: [1, 2, 3, 4, 5],
          });
          expect(msg.snapshot.bullets[0]).toEqual({
            id: 5,
            seat: 1,
            bet: 2,
            angle: 3000,
            fireTick: 39,
            clientSeq: 9,
          });
        },
      ),
      { numRuns: 100 },
    );
  });

  it('Welcome、RoundResult、Pong、FireRejected、Error', () => {
    const seed = new Uint8Array(32).fill(7);
    const w = decodeServerMessage(
      encodeServer({
        payload: {
          case: 'welcome',
          value: { seat: 3, roomId: 'r', seedCommit: seed, rulesVersion: 1 },
        },
      }),
    );
    expect(w).toMatchObject({
      type: 'welcome',
      welcome: { seat: 3, roomId: 'r', rulesVersion: 1 },
    });
    const r = decodeServerMessage(
      encodeServer({
        payload: {
          case: 'roundResult',
          value: {
            seed,
            finalStateHash: 255n,
            totalWagered: 10n,
            results: [
              {
                seat: 0,
                chips: 900n,
                score: 950n,
                inventoryValue: 50n,
                rank: 1,
                inventoryUnits: [0, 0, 0, 0, 0],
              },
            ],
          },
        },
      }),
    );
    expect(r).toMatchObject({
      type: 'roundResult',
      result: {
        finalStateHash: '00000000000000ff',
        totalWagered: 10,
        results: [{ chips: 900, score: 950, rank: 1 }],
      },
    });
    expect(
      decodeServerMessage(
        encodeServer({
          payload: { case: 'pong', value: { clientTimeMs: 5n, serverTick: 7, tickElapsedMs: 30 } },
        }),
      ),
    ).toEqual({
      type: 'pong',
      pong: { clientTimeMs: 5, serverTick: 7, tickElapsedMs: 30 },
    });
    expect(
      decodeServerMessage(
        encodeServer({
          payload: {
            case: 'fireRejected',
            value: { clientSeq: 4, reason: RejectReason.RATE_LIMITED },
          },
        }),
      ),
    ).toEqual({
      type: 'fireRejected',
      rejected: { clientSeq: 4, reason: 1 },
    });
    expect(
      decodeServerMessage(
        encodeServer({
          payload: { case: 'error', value: { code: ErrorCode.SLOW_CONSUMER, message: 'slow' } },
        }),
      ),
    ).toEqual({
      type: 'error',
      error: { code: 8, message: 'slow' },
    });
  });

  it('不認得的 oneof：忽略並計數，不丟錯', () => {
    const before = unknownCounters.messages;
    expect(decodeServerMessage(new Uint8Array(0))).toBeNull();
    // 欄位 99（未來新增的 oneof 成員）：tag = 99 << 3 | 2
    expect(decodeServerMessage(new Uint8Array([0x9a, 0x06, 0x00]))).toBeNull();
    expect(unknownCounters.messages).toBe(before + 2);
    const evBefore = unknownCounters.events;
    const frame = decodeServerMessage(
      encodeServer({ payload: { case: 'frame', value: { tick: 1, events: [{}] } } }),
    );
    expect(frame).toMatchObject({ type: 'frame', frame: { events: [] } });
    expect(unknownCounters.events).toBe(evBefore + 1);
  });
});

describe('數值轉換', () => {
  it('超過 2^53 視為協定錯誤', () => {
    expect(safeNumber(2n ** 53n - 1n)).toBe(Number.MAX_SAFE_INTEGER);
    expect(() => safeNumber(2n ** 53n)).toThrow(CodecError);
  });

  it('hex64 補滿 16 位', () => {
    expect(hex64(1n)).toBe('0000000000000001');
    expect(hex64((1n << 64n) - 1n)).toBe('ffffffffffffffff');
  });
});

describe('resolveWsUrl', () => {
  it.each([
    ['/v1/ws', 'http://127.0.0.1:18080/', 'ws://127.0.0.1:18080/v1/ws'],
    ['/v1/ws', 'https://game.example/play?x=1', 'wss://game.example/v1/ws'],
    ['wss://other.example/v1/ws', 'http://127.0.0.1/', 'wss://other.example/v1/ws'],
    ['http://h:1/v1/ws', 'https://x/', 'ws://h:1/v1/ws'],
  ])('%s @ %s', (ws, page, want) => {
    expect(resolveWsUrl(ws, page)).toBe(want);
  });
});

describe('不認得的目標種類（protocol.md §2：接收端忽略並計數，不可當機）', () => {
  // 鏡像依種類查路徑時長，種類超出範圍會丟 RangeError；而且之後每一幀都會再丟（sim 審查 2026-12-05）。
  // eslint-disable-next-line @typescript-eslint/no-unsafe-enum-assignment -- 測試的就是本版列舉沒有的值（未來版本新增的種類）
  const unknownKind = 9 as TargetKind;

  it('Spawned：丟掉事件並計數', () => {
    const before = unknownCounters.events;
    const msg = decodeServerMessage(
      encodeServer({
        payload: {
          case: 'frame',
          value: {
            tick: 3,
            events: [
              {
                kind: {
                  case: 'spawned',
                  value: { targetId: 7, kind: unknownKind, pathId: 1, spawnTick: 3 },
                },
              },
              {
                kind: {
                  case: 'spawned',
                  value: { targetId: 8, kind: TargetKind.SSD, pathId: 1, spawnTick: 3 },
                },
              },
            ],
          },
        },
      }),
    );
    expect(msg).toMatchObject({
      type: 'frame',
      frame: { events: [{ type: 'spawned', targetId: 8 }] },
    });
    expect(msg?.type === 'frame' ? msg.frame.events : []).toHaveLength(1);
    expect(unknownCounters.events).toBe(before + 1);
  });

  it('Snapshot 的目標：丟掉並計數', () => {
    const before = unknownCounters.events;
    const msg = decodeServerMessage(
      encodeServer({
        payload: {
          case: 'snapshot',
          value: {
            tick: 40,
            phase: RoomPhase.PLAYING,
            targets: [
              { id: 7, kind: unknownKind, pathId: 1, spawnTick: 3 },
              { id: 8, kind: TargetKind.UNSPECIFIED, pathId: 1, spawnTick: 3 },
              { id: 9, kind: TargetKind.REFURB, pathId: 2, spawnTick: 5 },
            ],
          },
        },
      }),
    );
    expect(msg?.type === 'snapshot' ? msg.snapshot.targets.map((t) => t.id) : null).toEqual([9]);
    expect(unknownCounters.events).toBe(before + 2);
  });
});
