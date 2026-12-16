// proto 編解碼：全前端唯一的 fromBinary／toBinary 呼叫點。解碼後立刻轉成 shared/domain 的純物件，proto 型別不離開 net。
// 盤面與中獎的符號 id 在這裡核對是這一款的符號，不是就丟 CodecError：之後的狀態層與畫面（ui/symbols.ts 把 id 寫進 HTML）
// 拿到的符號一定來自款式資料，不再各自檢查。
import { create, fromBinary, toBinary } from '@bufbuild/protobuf';
import { GuestLoginResponseSchema } from '../gen/slots/v1/api_pb';
import {
  ClientMessageSchema,
  RejectCode as Code,
  ServerMessageSchema,
} from '../gen/slots/v1/game_pb';
import type * as pb from '../gen/slots/v1/game_pb';
import type {
  ClientMsg,
  MeterState,
  RejectCode,
  Round,
  RoundMeter,
  ServerMsg,
  TitleView,
} from '../shared/domain';
import { meterOf } from '../shared/meter';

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

/** 盤面大小、核對符號用的符號清單與 Hello、Spin 帶的款式。 */
type Title = Pick<TitleView, 'id' | 'reels' | 'rows' | 'symbols' | 'feature'>;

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
    case 'history':
      return { case: 'history', value: { limit: m.limit } };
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
        versionId: p.value.effective?.id ?? '',
        active: active(p.value.seeds),
        pending: pending(p.value.seeds),
        unacked: p.value.unacked === undefined ? null : round(p.value.unacked, t),
        meter: welcomeMeter(p.value.meter, t),
      };
    case 'seedActivated':
      return {
        type: 'seedActivated',
        active: active(p.value.seeds),
        pending: pending(p.value.seeds),
        revealed: p.value.revealedServerSeed,
      };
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
      return {
        type: 'historyPage',
        entries: p.value.entries.map((e) => {
          if (e.round === undefined) throw new CodecError('HistoryEntry 沒有局');
          return { round: round(e.round, t), acked: e.acked, serverSeed: e.serverSeed };
        }),
      };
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
  [Code.RATE_LIMITED]: 'limited',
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

const win = (w: pb.Win): Round['wins'][number] => ({
  line: w.line,
  symbol: w.symbol,
  count: w.count,
  multiplier: num(w.multiplier),
  amount: num(w.amount),
});

function round(r: pb.Round, t: Title): Round {
  const cells = t.reels * t.rows;
  if (r.window.length !== cells || r.stops.length !== t.reels) {
    throw new CodecError(`盤面 ${r.window.length} 格、停點 ${r.stops.length} 個`);
  }
  for (const id of [
    ...r.window,
    ...r.wins.map((w) => w.symbol),
    ...r.freeSpins.flatMap((s) => [...s.window, ...s.wins.map((w) => w.symbol)]),
  ]) {
    if (!t.symbols.some((s) => s.id === id)) {
      throw new CodecError(`${t.id} 沒有這個符號：${JSON.stringify(id)}`);
    }
  }
  // 面額與盤面對齊：沒有觸發是空的，觸發了就每格一個（game-rules §9.2）。
  const values = (v: readonly bigint[]): number[] => {
    if (v.length !== 0 && v.length !== cells) throw new CodecError(`面額 ${v.length} 格`);
    return v.map(num);
  };
  return {
    roundId: r.roundId,
    titleId: r.titleId,
    versionId: r.version?.id ?? '',
    versionHash: r.version?.hash ?? '',
    rulesVersion: r.version?.rulesVersion ?? 0,
    lineBet: num(r.lineBet),
    totalBet: num(r.totalBet),
    commit: r.commit,
    clientSeed: r.clientSeed,
    nonce: num(r.nonce),
    stops: r.stops,
    window: r.window,
    wins: r.wins.map(win),
    totalWin: num(r.totalWin),
    balanceBefore: num(r.balanceBefore),
    balanceAfter: num(r.balanceAfter),
    timeMs: num(r.timeMs),
    values: values(r.values),
    subs: r.freeSpins.map((s) => ({
      index: s.index,
      stops: s.stops,
      window: s.window,
      wins: s.wins.map(win),
      values: values(s.values),
    })),
    ...roundMeter(r, t),
  };
}

const meterState = (m: pb.Meter): MeterState => ({
  cells: m.cells,
  banked: num(m.banked),
  lastRoundId: m.lastRoundId,
});

/** 局的收集條（game-rules §9.4）：有收集條的款式一定帶局前與局後，沒有的款式一個都不帶。 */
function roundMeter(r: pb.Round, t: Title): { readonly meter?: RoundMeter } {
  const has = meterOf(t) !== null;
  const { meterBefore: before, meterAfter: after } = r;
  if (!has) {
    if (before !== undefined || after !== undefined) throw new CodecError(`${t.id} 沒有收集條`);
    return {};
  }
  if (before === undefined || after === undefined) throw new CodecError(`${t.id} 的局沒有收集條`);
  return {
    meter: {
      before: meterState(before),
      after: meterState(after),
      drops: r.meterDrops,
      paid: num(r.meterPaid),
    },
  };
}

/** Welcome 的收集條（§12.7）：有收集條的款式一定帶（還沒玩過是 0 格），沒有的款式不帶。 */
function welcomeMeter(m: pb.Meter | undefined, t: Title): MeterState | null {
  const has = meterOf(t) !== null;
  if (m === undefined) {
    if (has) throw new CodecError(`${t.id} 的 Welcome 沒有收集條`);
    return null;
  }
  if (!has) throw new CodecError(`${t.id} 沒有收集條`);
  return meterState(m);
}
