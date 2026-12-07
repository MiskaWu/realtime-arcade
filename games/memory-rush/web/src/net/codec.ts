// proto 編解碼：全前端唯一的 fromBinary／toBinary 呼叫點（docs/frontend.md §3）。
// 解碼後立刻轉成 shared/domain 的純物件，proto 型別不離開 net。
import { create, fromBinary, toBinary } from '@bufbuild/protobuf';
import {
  GuestLoginRequestSchema,
  GuestLoginResponseSchema,
  JoinMatchRequestSchema,
  JoinMatchResponseSchema,
} from '../gen/memoryrush/v1/api_pb';
import { ErrorSchema } from '../gen/memoryrush/v1/common_pb';
import type { BulletState, PlayerState, TargetState } from '../gen/memoryrush/v1/common_pb';
import { ClientMessageSchema, ServerMessageSchema } from '../gen/memoryrush/v1/realtime_pb';
import type {
  Event,
  Frame,
  RoundResult,
  ServerMessage,
  Snapshot,
  Welcome,
} from '../gen/memoryrush/v1/realtime_pb';
import type {
  BulletSnap,
  ErrorMsg,
  FrameMsg,
  GameEvent,
  PlayerSnap,
  RoundResultMsg,
  ServerMsg,
  SnapshotMsg,
  TargetSnap,
  WelcomeMsg,
} from '../shared/domain';
import { NUM_KINDS, PROTOCOL_VERSION } from '../shared/rules';

/** 協定違反（無法安全轉成領域型別）。 */
export class CodecError extends Error {
  override readonly name = 'CodecError';
}

/** 不認得的 oneof 成員與列舉值：忽略並計數，不可當機（protocol.md §2）。 */
export const unknownCounters = { messages: 0, events: 0 };

/** uint64／int64 → number；超過 2^53 視為協定錯誤（規則保證不會發生）。 */
export function safeNumber(v: bigint): number {
  if (v > BigInt(Number.MAX_SAFE_INTEGER) || v < BigInt(Number.MIN_SAFE_INTEGER)) {
    throw new CodecError(`整數超出安全範圍：${v.toString()}`);
  }
  return Number(v);
}

export function hex64(v: bigint): string {
  return BigInt.asUintN(64, v).toString(16).padStart(16, '0');
}

// ───────────── 上行 ─────────────

export function encodeHello(
  roomToken: string,
  lastSeenTick: number,
  clientBuild: string,
): Uint8Array<ArrayBuffer> {
  return toBinary(
    ClientMessageSchema,
    create(ClientMessageSchema, {
      payload: {
        case: 'hello',
        value: { protocolVersion: PROTOCOL_VERSION, roomToken, lastSeenTick, clientBuild },
      },
    }),
  );
}

export function encodeFire(
  clientSeq: number,
  angle: number,
  bet: number,
  clientTick: number,
): Uint8Array<ArrayBuffer> {
  return toBinary(
    ClientMessageSchema,
    create(ClientMessageSchema, {
      payload: { case: 'fire', value: { clientSeq, angle, bet, clientTick } },
    }),
  );
}

export function encodePing(clientTimeMs: number): Uint8Array<ArrayBuffer> {
  return toBinary(
    ClientMessageSchema,
    create(ClientMessageSchema, {
      payload: {
        case: 'ping',
        value: { clientTimeMs: BigInt(Math.max(0, Math.floor(clientTimeMs))) },
      },
    }),
  );
}

// ───────────── 下行 ─────────────

/** 目標種類在本版規則的範圍內。超出範圍的（未來新增的列舉值）連同所屬事件或目標一起丟掉並計數（protocol.md §2）。 */
function knownKind(kind: number): boolean {
  return kind >= 1 && kind <= NUM_KINDS;
}

function toEvent(e: Event): GameEvent | null {
  const k = e.kind;
  switch (k.case) {
    case 'bulletFired':
      return {
        type: 'bulletFired',
        bulletId: k.value.bulletId,
        seat: k.value.seat,
        clientSeq: k.value.clientSeq,
        angle: k.value.angle,
        bet: k.value.bet,
        fireTick: k.value.fireTick,
      };
    case 'spawned':
      if (!knownKind(k.value.kind)) {
        unknownCounters.events++;
        return null;
      }
      return {
        type: 'spawned',
        targetId: k.value.targetId,
        kind: k.value.kind,
        pathId: k.value.pathId,
        spawnTick: k.value.spawnTick,
      };
    case 'hit':
      return {
        type: 'hit',
        bulletId: k.value.bulletId,
        targetId: k.value.targetId,
        x: k.value.x,
        y: k.value.y,
        killed: k.value.killed,
        payout: safeNumber(k.value.payout),
        fake: k.value.fake,
      };
    case 'bulletExpired':
      return { type: 'bulletExpired', bulletId: k.value.bulletId };
    case 'marketNews':
      return {
        type: 'marketNews',
        news: k.value.news,
        kind: k.value.kind,
        magnitudeBp: k.value.magnitudeBp,
        rampTicks: k.value.rampTicks,
      };
    case 'phaseChanged':
      return { type: 'phaseChanged', phase: k.value.phase };
    case 'playerPresence':
      return {
        type: 'playerPresence',
        seat: k.value.seat,
        connected: k.value.connected,
        isBot: k.value.isBot,
      };
    case undefined:
      unknownCounters.events++;
      return null;
    default:
      unknownCounters.events++;
      return null;
  }
}

function toFrame(f: Frame): FrameMsg {
  const events: GameEvent[] = [];
  for (const e of f.events) {
    const ev = toEvent(e);
    if (ev !== null) events.push(ev);
  }
  return { tick: f.tick, events, prices: [...f.prices] };
}

function toPlayer(p: PlayerState): PlayerSnap {
  return {
    seat: p.seat,
    displayName: p.displayName,
    isBot: p.isBot,
    connected: p.connected,
    chips: safeNumber(p.chips),
    wagered: safeNumber(p.wagered),
    paidOut: safeNumber(p.paidOut),
    inventory: [...p.inventoryUnits],
    lastClientSeq: p.lastClientSeq,
    nextFireTick: p.nextFireTick,
  };
}

function toTarget(t: TargetState): TargetSnap {
  return { id: t.id, kind: t.kind, pathId: t.pathId, spawnTick: t.spawnTick };
}

function toTargets(ts: readonly TargetState[]): TargetSnap[] {
  const out: TargetSnap[] = [];
  for (const t of ts) {
    if (knownKind(t.kind)) out.push(toTarget(t));
    else unknownCounters.events++;
  }
  return out;
}

function toBullet(b: BulletState): BulletSnap {
  return {
    id: b.id,
    seat: b.seat,
    bet: b.bet,
    angle: b.angle,
    fireTick: b.fireTick,
    clientSeq: b.clientSeq,
  };
}

function toSnapshot(s: Snapshot): SnapshotMsg {
  return {
    tick: s.tick,
    phase: s.phase,
    players: s.players.map(toPlayer),
    targets: toTargets(s.targets),
    bullets: s.bullets.map(toBullet),
    prices: [...s.prices],
    nextTargetId: s.nextTargetId,
    nextBulletId: s.nextBulletId,
    stateHash: hex64(s.stateHash),
  };
}

function toWelcome(w: Welcome): WelcomeMsg {
  return {
    protocolVersion: w.protocolVersion,
    rulesVersion: w.rulesVersion,
    roomId: w.roomId,
    matchId: w.matchId,
    seat: w.seat,
    seedCommit: w.seedCommit,
    tickRateHz: w.tickRateHz,
    roundTicks: w.roundTicks,
    bossTick: w.bossTick,
    serverBuild: w.serverBuild,
  };
}

function toRoundResult(r: RoundResult): RoundResultMsg {
  return {
    matchId: r.matchId,
    seed: r.seed,
    results: r.results.map((p) => ({
      seat: p.seat,
      displayName: p.displayName,
      isBot: p.isBot,
      chips: safeNumber(p.chips),
      inventory: [...p.inventoryUnits],
      inventoryValue: safeNumber(p.inventoryValue),
      score: safeNumber(p.score),
      rank: p.rank,
    })),
    finalPrices: [...r.finalPrices],
    finalStateHash: hex64(r.finalStateHash),
    totalWagered: safeNumber(r.totalWagered),
    totalPaidOut: safeNumber(r.totalPaidOut),
  };
}

function toServerMsg(m: ServerMessage): ServerMsg | null {
  const p = m.payload;
  switch (p.case) {
    case 'welcome':
      return { type: 'welcome', welcome: toWelcome(p.value) };
    case 'frame':
      return { type: 'frame', frame: toFrame(p.value) };
    case 'snapshot':
      return { type: 'snapshot', snapshot: toSnapshot(p.value) };
    case 'fireRejected':
      return {
        type: 'fireRejected',
        rejected: { clientSeq: p.value.clientSeq, reason: p.value.reason },
      };
    case 'pong':
      return {
        type: 'pong',
        pong: {
          clientTimeMs: safeNumber(p.value.clientTimeMs),
          serverTick: p.value.serverTick,
          tickElapsedMs: p.value.tickElapsedMs,
        },
      };
    case 'roundResult':
      return { type: 'roundResult', result: toRoundResult(p.value) };
    case 'error':
      return { type: 'error', error: { code: p.value.code, message: p.value.message } };
    case undefined:
      unknownCounters.messages++;
      return null;
    default:
      unknownCounters.messages++;
      return null;
  }
}

/** 解一則 WebSocket binary frame；不認得的訊息回傳 null（已計數）。 */
export function decodeServerMessage(bytes: Uint8Array): ServerMsg | null {
  return toServerMsg(fromBinary(ServerMessageSchema, bytes));
}

// ───────────── HTTPS ─────────────

export interface GuestLogin {
  readonly playerId: string;
  readonly displayName: string;
  readonly accessToken: string;
  readonly expiresAt: number;
}

export interface JoinMatch {
  readonly roomId: string;
  readonly matchId: string;
  readonly seat: number;
  readonly wsUrl: string;
  readonly roomToken: string;
}

export function encodeGuestLoginRequest(displayName: string): Uint8Array<ArrayBuffer> {
  return toBinary(GuestLoginRequestSchema, create(GuestLoginRequestSchema, { displayName }));
}

export function decodeGuestLoginResponse(bytes: Uint8Array): GuestLogin {
  const r = fromBinary(GuestLoginResponseSchema, bytes);
  return {
    playerId: r.playerId,
    displayName: r.displayName,
    accessToken: r.accessToken,
    expiresAt: safeNumber(r.expiresAt),
  };
}

export function encodeJoinMatchRequest(): Uint8Array<ArrayBuffer> {
  return toBinary(
    JoinMatchRequestSchema,
    create(JoinMatchRequestSchema, { protocolVersion: PROTOCOL_VERSION }),
  );
}

export function decodeJoinMatchResponse(bytes: Uint8Array): JoinMatch {
  const r = fromBinary(JoinMatchResponseSchema, bytes);
  return {
    roomId: r.roomId,
    matchId: r.matchId,
    seat: r.seat,
    wsUrl: r.wsUrl,
    roomToken: r.roomToken,
  };
}

/** HTTP 非 2xx 的本文是 Error（protocol.md §6）；解不開就回傳 null。 */
export function decodeErrorBody(bytes: Uint8Array): ErrorMsg | null {
  try {
    const e = fromBinary(ErrorSchema, bytes);
    return { code: e.code, message: e.message };
  } catch {
    return null;
  }
}
