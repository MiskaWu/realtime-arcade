// proto 編解碼：全前端唯一的 fromBinary／toBinary 呼叫點。解碼後立刻轉成 shared/domain 的純物件，proto 型別不離開 net。
import { create, fromBinary, toBinary } from '@bufbuild/protobuf';
import { GuestLoginResponseSchema } from '../gen/slots/v1/api_pb';
import {
  ClientMessageSchema,
  RejectCode as Code,
  ServerMessageSchema,
} from '../gen/slots/v1/game_pb';
import type * as pb from '../gen/slots/v1/game_pb';
import type { Board, ClientMsg, RejectCode, Round, ServerMsg, TitleView } from '../shared/domain';

const PROTOCOL_VERSION = 1;

/** 協定違反（無法安全轉成領域型別）。 */
class CodecError extends Error {
  override readonly name = 'CodecError';
}

function num(v: bigint): number {
  const n = Number(v);
  if (!Number.isSafeInteger(n)) throw new CodecError(`整數超出安全範圍：${v.toString()}`);
  return n;
}

export interface Login {
  readonly token: string;
  /** Unix 秒。 */
  readonly expiresAt: number;
}

export function decodeLogin(b: Uint8Array): Login {
  const m = fromBinary(GuestLoginResponseSchema, b);
  return { token: m.accessToken, expiresAt: num(m.expiresAt) };
}

/** 盤面大小與 Hello、Spin 帶的款式。 */
type Title = Pick<TitleView, 'id' | 'reels' | 'rows'>;

export function encode(m: ClientMsg, t: Title): Uint8Array<ArrayBuffer> {
  return toBinary(ClientMessageSchema, create(ClientMessageSchema, { payload: payload(m, t.id) }));
}

type Payload = NonNullable<Parameters<typeof create<typeof ClientMessageSchema>>[1]>['payload'];

function payload(m: ClientMsg, titleId: string): NonNullable<Payload> {
  switch (m.type) {
    case 'hello':
      return {
        case: 'hello',
        value: {
          protocolVersion: PROTOCOL_VERSION,
          accessToken: m.token,
          titleId,
          lastPresentedRoundId: m.presented,
        },
      };
    case 'spin':
      return {
        case: 'spin',
        value: {
          roundId: m.roundId,
          titleId,
          lineBet: BigInt(m.lineBet),
          expectedCommit: m.commit,
        },
      };
    case 'ack':
      return { case: 'ack', value: { roundId: m.roundId } };
    case 'activate':
      return {
        case: 'activateSeed',
        value: { clientSeed: m.clientSeed, expectedCommit: m.commit },
      };
    case 'ping':
      return { case: 'ping', value: {} };
  }
}

/** 解不開就丟 CodecError；不認得的訊息是 null（憲法第 4 條：向後相容）。 */
export function decode(b: Uint8Array, t: Title): ServerMsg | null {
  let m: pb.ServerMessage;
  try {
    m = fromBinary(ServerMessageSchema, b);
  } catch (e) {
    throw new CodecError('解不開的訊息', { cause: e });
  }
  const p = m.payload;
  switch (p.case) {
    case 'welcome':
      return {
        type: 'welcome',
        balance: num(p.value.balance),
        lineBets: p.value.lineBetOptions.map(num),
        betUnits: num(p.value.betUnits),
        rtp: p.value.effective?.rtp ?? '',
        version: version(p.value.effective),
        active: active(p.value.seeds),
        pending: pending(p.value.seeds),
        unacked: p.value.unacked === undefined ? null : round(p.value.unacked, t),
      };
    case 'seedActivated':
      return { type: 'seedActivated', active: active(p.value.seeds) };
    case 'spinResult':
      if (p.value.round === undefined) throw new CodecError('SpinResult 沒有局');
      return { type: 'spinResult', round: round(p.value.round, t) };
    case 'rejected':
      return {
        type: 'rejected',
        roundId: p.value.roundId,
        code: REJECT[p.value.code],
        retryAfterMs: num(p.value.retryAfterMs),
        balance: num(p.value.balance),
        unseen: p.value.unseen === undefined ? null : round(p.value.unseen, t),
      };
    case 'versionChanged':
      return { type: 'versionChanged' };
    case 'pong':
      return { type: 'pong' };
    case 'historyPage':
    case undefined:
      return null;
  }
}

const REJECT: Readonly<Record<Code, RejectCode>> = {
  [Code.UNSPECIFIED]: 'invalid',
  [Code.INVALID_REQUEST]: 'invalid',
  [Code.ROUND_ID_CONFLICT]: 'conflict',
  [Code.TITLE_UNAVAILABLE]: 'unavailable-title',
  [Code.SEED_COMMIT_MISMATCH]: 'seed',
  [Code.SEED_EXHAUSTED]: 'seed',
  [Code.VERSION_CHANGED]: 'version',
  [Code.UNSEEN_RESULTS]: 'unseen',
  [Code.INSUFFICIENT_CREDITS]: 'insufficient',
  [Code.RATE_LIMITED]: 'busy',
  [Code.UNAVAILABLE]: 'busy',
};

const version = (v: pb.Version | undefined): string =>
  v === undefined ? '' : `${v.hash}/${v.rulesVersion}`;

function active(s: pb.SeedState | undefined): (ServerMsg & { type: 'seedActivated' })['active'] {
  const a = s?.active;
  if (a === undefined) return null;
  return {
    commit: a.commit,
    clientSeed: a.clientSeed,
    version: version(a.version),
    nextNonce: num(a.nextNonce),
  };
}

function pending(s: pb.SeedState | undefined): (ServerMsg & { type: 'welcome' })['pending'] {
  const p = s?.pending;
  return p === undefined ? null : { commit: p.commit, version: version(p.version) };
}

function round(r: pb.Round, t: Title): Round {
  return {
    roundId: r.roundId,
    lineBet: num(r.lineBet),
    totalBet: num(r.totalBet),
    commit: r.commit,
    clientSeed: r.clientSeed,
    nonce: num(r.nonce),
    ...board(r, t),
    totalWin: num(r.totalWin),
    balanceBefore: num(r.balanceBefore),
    balanceAfter: num(r.balanceAfter),
    freeSpins: r.freeSpins.map((f, i) => {
      if (f.index !== i + 1) throw new CodecError(`免費遊戲第 ${i + 1} 筆的轉次是 ${f.index}`);
      return { index: f.index, ...board(f, t) };
    }),
  };
}

/** 基本局或免費遊戲一轉的盤面；格數、停點數要和款式相符。 */
function board(b: pb.Round | pb.FreeSpin, t: Title): Board {
  if (b.window.length !== t.reels * t.rows || b.stops.length !== t.reels) {
    throw new CodecError(`盤面 ${b.window.length} 格、停點 ${b.stops.length} 個`);
  }
  return {
    stops: b.stops,
    window: b.window,
    wins: b.wins.map((w) => ({
      line: w.line,
      symbol: w.symbol,
      count: w.count,
      amount: num(w.amount),
    })),
  };
}
