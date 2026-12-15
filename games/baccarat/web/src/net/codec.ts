// proto 編解碼：全前端唯一的 fromBinary／toBinary 呼叫點。解碼後立刻轉成 shared/domain 的純物件，proto 型別不離開 net。
import { create, fromBinary, toBinary } from '@bufbuild/protobuf';
import { GuestLoginRequestSchema, GuestLoginResponseSchema } from '../gen/baccarat/v1/api_pb';
import type {
  AreaTotal as PbAreaTotal,
  Bet as PbBet,
  DealtCard as PbDealtCard,
} from '../gen/baccarat/v1/common_pb';
import {
  Area as PbArea,
  BetRejectReason,
  BetState,
  PauseReason as PbPauseReason,
  TablePhase,
} from '../gen/baccarat/v1/common_pb';
import type {
  Dealt as PbDealt,
  MyResult as PbMyResult,
  ServerMessage,
  TableSnapshot,
} from '../gen/baccarat/v1/realtime_pb';
import { ClientMessageSchema, ServerMessageSchema } from '../gen/baccarat/v1/realtime_pb';
import type {
  AreaTotal,
  BetSnap,
  Dealt,
  DealtCard,
  MyResult,
  OutgoingBet,
  PauseReason,
  Phase,
  RejectReason,
  ServerMsg,
  SnapshotMsg,
  Totals,
} from '../shared/domain';
import type { Area } from '../shared/rules';
import { PROTOCOL_VERSION } from '../shared/rules';

/** 協定違反：解不出能安全使用的內容。 */
class CodecError extends Error {
  override readonly name = 'CodecError';
}

const AREA_FROM_PB: Readonly<Partial<Record<PbArea, Area>>> = {
  [PbArea.PLAYER]: 'P',
  [PbArea.BANKER]: 'B',
  [PbArea.TIE]: 'T',
};
const AREA_TO_PB: Readonly<Record<Area, PbArea>> = {
  P: PbArea.PLAYER,
  B: PbArea.BANKER,
  T: PbArea.TIE,
};
const PHASE: Readonly<Partial<Record<TablePhase, Phase>>> = {
  [TablePhase.OPEN]: 'open',
  [TablePhase.CLOSING]: 'closing',
  [TablePhase.DEALING]: 'dealing',
  [TablePhase.SETTLING]: 'settling',
  [TablePhase.RESULT]: 'result',
  [TablePhase.VOID]: 'void',
  [TablePhase.PAUSED]: 'paused',
};
const PAUSE: Readonly<Partial<Record<PbPauseReason, PauseReason>>> = {
  [PbPauseReason.DRAINING]: 'draining',
  [PbPauseReason.MAINTENANCE]: 'maintenance',
  [PbPauseReason.INTERNAL]: 'internal',
  [PbPauseReason.NO_PLAYERS]: 'no-players',
};
const REJECT: Readonly<Partial<Record<BetRejectReason, RejectReason>>> = {
  [BetRejectReason.LATE]: 'late',
  [BetRejectReason.ROUND_VOID]: 'round-void',
  [BetRejectReason.TABLE_PAUSED]: 'table-paused',
  [BetRejectReason.BAD_AREA]: 'bad-area',
  [BetRejectReason.BAD_AMOUNT]: 'bad-amount',
  [BetRejectReason.OVER_LIMIT]: 'over-limit',
  [BetRejectReason.INSUFFICIENT_BALANCE]: 'insufficient',
  [BetRejectReason.BET_ID_CONFLICT]: 'conflict',
  [BetRejectReason.ROUND_MISMATCH]: 'round-mismatch',
  [BetRejectReason.TOO_MANY_BETS]: 'too-many',
  [BetRejectReason.BUSY]: 'busy',
};

/** 64 位元整數 → number；超過 2^53 視為協定錯誤。 */
function num(v: bigint): number {
  if (v > BigInt(Number.MAX_SAFE_INTEGER) || v < BigInt(Number.MIN_SAFE_INTEGER)) {
    throw new CodecError(`整數超出安全範圍：${v.toString()}`);
  }
  return Number(v);
}

function area(v: PbArea): Area {
  const a = AREA_FROM_PB[v];
  if (a === undefined) throw new CodecError(`不認得的押注區：${String(v)}`);
  return a;
}

function toHex(bytes: Uint8Array): string {
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

function fromHex(s: string): Uint8Array {
  const out = new Uint8Array(s.length / 2);
  for (let i = 0; i < out.length; i++) out[i] = Number.parseInt(s.slice(i * 2, i * 2 + 2), 16);
  return out;
}

// ───────────── 上行 ─────────────

export function encodeHello(accessToken: string, clientBuild: string): Uint8Array<ArrayBuffer> {
  return toBinary(
    ClientMessageSchema,
    create(ClientMessageSchema, {
      payload: {
        case: 'hello',
        value: { protocolVersion: PROTOCOL_VERSION, accessToken, clientBuild },
      },
    }),
  );
}

export function encodePlaceBet(b: OutgoingBet): Uint8Array<ArrayBuffer> {
  return toBinary(
    ClientMessageSchema,
    create(ClientMessageSchema, {
      payload: {
        case: 'placeBet',
        value: {
          roundId: b.roundId,
          betId: fromHex(b.id),
          area: AREA_TO_PB[b.area],
          amount: b.amount,
        },
      },
    }),
  );
}

export function encodePing(clientTimeMs: number): Uint8Array<ArrayBuffer> {
  return toBinary(
    ClientMessageSchema,
    create(ClientMessageSchema, {
      payload: { case: 'ping', value: { clientTimeMs: BigInt(Math.floor(clientTimeMs)) } },
    }),
  );
}

// ───────────── 下行 ─────────────

function toBet(b: PbBet): BetSnap {
  return {
    id: toHex(b.betId),
    area: area(b.area),
    amount: b.amount,
    state: b.state === BetState.ACCEPTED ? 'accepted' : 'pending',
  };
}

function toCard(c: PbDealtCard): DealtCard {
  const side = area(c.side);
  if (side === 'T') throw new CodecError('牌不會發給和');
  return { card: c.card, side, revealAtMs: num(c.revealAtMs) };
}

function toDealt(d: PbDealt): Dealt {
  return {
    roundId: d.roundId,
    cards: d.cards.map(toCard),
    winner: area(d.winner),
    playerPoints: d.playerPoints,
    bankerPoints: d.bankerPoints,
  };
}

function toMyResult(r: PbMyResult): MyResult {
  return {
    roundId: r.roundId,
    returns: r.returns.map((b) => ({
      betId: toHex(b.betId),
      area: area(b.area),
      amount: b.amount,
      returned: b.returned,
    })),
    balance: num(r.balance),
    voided: r.voided,
    seed: toHex(r.seed),
  };
}

function toTotals(list: readonly PbAreaTotal[]): Totals {
  const out: Record<Area, AreaTotal> = {
    P: { amount: 0, players: 0 },
    B: { amount: 0, players: 0 },
    T: { amount: 0, players: 0 },
  };
  for (const t of list) out[area(t.area)] = { amount: num(t.amount), players: t.players };
  return out;
}

function toSnapshot(s: TableSnapshot): SnapshotMsg {
  return {
    type: 'snapshot',
    serverTimeMs: num(s.serverTimeMs),
    phase: PHASE[s.phase] ?? 'paused',
    roundId: s.roundId,
    seedCommit: toHex(s.seedCommit),
    closesAtMs: num(s.closesAtMs),
    resultUntilMs: num(s.resultUntilMs),
    myBets: s.myBets.map(toBet),
    dealt: s.dealt === undefined ? null : toDealt(s.dealt),
    lastResult: s.lastResult === undefined ? null : toMyResult(s.lastResult),
    totals: toTotals(s.totals),
    history: s.history.map(area),
    balance: num(s.balance),
    pauseReason: PAUSE[s.pauseReason] ?? 'unknown',
  };
}

function toServerMsg(p: ServerMessage['payload']): ServerMsg | null {
  switch (p.case) {
    case 'tableSnapshot':
      return toSnapshot(p.value);
    case 'roundOpened':
      return {
        type: 'opened',
        roundId: p.value.roundId,
        seedCommit: toHex(p.value.seedCommit),
        closesAtMs: num(p.value.closesAtMs),
      };
    case 'betAccepted':
      if (p.value.bet === undefined) throw new CodecError('BetAccepted 沒有帶注');
      return {
        type: 'accepted',
        roundId: p.value.roundId,
        bet: toBet(p.value.bet),
        balance: num(p.value.balance),
      };
    case 'betRejected':
      return {
        type: 'rejected',
        roundId: p.value.roundId,
        betId: toHex(p.value.betId),
        reason: REJECT[p.value.reason] ?? 'unknown',
      };
    case 'betPending':
      return null; // 還在處理：畫面本來就顯示送出中
    case 'tableTotals':
      return { type: 'totals', roundId: p.value.roundId, totals: toTotals(p.value.totals) };
    case 'bettingClosed':
      return { type: 'closed', roundId: p.value.roundId };
    case 'dealt':
      return { type: 'dealt', dealt: toDealt(p.value) };
    case 'roundResult':
      return {
        type: 'result',
        roundId: p.value.roundId,
        seed: toHex(p.value.seed),
        winner: area(p.value.winner),
        resultUntilMs: num(p.value.resultUntilMs),
      };
    case 'myResult':
      return { type: 'my-result', result: toMyResult(p.value) };
    case 'roundVoided':
      return { type: 'voided', roundId: p.value.roundId, seed: toHex(p.value.seed) };
    case 'tablePaused':
      return { type: 'paused', reason: PAUSE[p.value.reason] ?? 'unknown' };
    case 'pong':
      return {
        type: 'pong',
        clientTimeMs: num(p.value.clientTimeMs),
        serverTimeMs: num(p.value.serverTimeMs),
      };
    case 'error':
      return { type: 'error', code: p.value.code };
    case undefined:
      return null; // 新版伺服器才有的訊息：忽略
  }
}

/** 解不開的訊息回 null：忽略，不可當機。 */
export function decodeServerMessage(bytes: Uint8Array): ServerMsg | null {
  try {
    return toServerMsg(fromBinary(ServerMessageSchema, bytes).payload);
  } catch {
    return null;
  }
}

// ───────────── HTTPS ─────────────

export interface GuestLogin {
  readonly accessToken: string;
  /** Unix 秒。 */
  readonly expiresAt: number;
  readonly wsUrl: string;
}

export function encodeGuestLoginRequest(): Uint8Array<ArrayBuffer> {
  return toBinary(GuestLoginRequestSchema, create(GuestLoginRequestSchema, {}));
}

export function decodeGuestLoginResponse(bytes: Uint8Array): GuestLogin {
  const r = fromBinary(GuestLoginResponseSchema, bytes);
  return { accessToken: r.accessToken, expiresAt: num(r.expiresAt), wsUrl: r.wsUrl };
}
