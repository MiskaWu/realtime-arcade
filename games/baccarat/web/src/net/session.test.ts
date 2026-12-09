// 連線生命週期：假的 WebSocket、計時器與儲存。
import { create, fromBinary, toBinary } from '@bufbuild/protobuf';
import { beforeEach, describe, expect, it } from 'vitest';
import { ClientMessageSchema, ServerMessageSchema } from '../gen/baccarat/v1/realtime_pb';
import type { GuestLogin } from './api';
import { resolveWsUrl } from './api';
import protocolDoc from '../../../docs/spec/protocol.md?raw';
import type { SessionStatus, SocketLike } from './session';
import { CLOSE_CODES, Session, closeAction } from './session';

class FakeSocket implements SocketLike {
  binaryType: BinaryType = 'blob';
  readyState = 0;
  sent: string[] = [];
  tokens: string[] = [];
  closed = false;
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  constructor(readonly url: string) {}
  send(data: Uint8Array): void {
    const p = fromBinary(ClientMessageSchema, data).payload;
    this.sent.push(p.case ?? '');
    if (p.case === 'hello') this.tokens.push(p.value.accessToken);
  }
  close(): void {
    this.closed = true;
  }
  opened(): void {
    this.readyState = 1;
    this.onopen?.({} as Event);
  }
  snapshot(): void {
    const bytes = toBinary(
      ServerMessageSchema,
      create(ServerMessageSchema, { payload: { case: 'tableSnapshot', value: {} } }),
    );
    this.onmessage?.({ data: bytes.buffer } as MessageEvent);
  }
  drop(code: number): void {
    this.readyState = 3;
    this.onclose?.({ code } as CloseEvent);
  }
}

const UNIX = 1_000_000;
let now = 0;
let timers: { at: number; fn: () => void; id: number }[] = [];
let nextId = 1;
let sockets: FakeSocket[] = [];
let logins = 0;
let loginFails = false;
let saved: GuestLogin | null = null;
let statuses: SessionStatus[] = [];

/** 讓登入的 Promise 跑完。 */
const flush = async () => {
  for (let i = 0; i < 4; i++) await Promise.resolve();
};

async function advance(ms: number): Promise<void> {
  const end = now + ms;
  for (;;) {
    await flush();
    const due = timers.filter((t) => t.at <= end).sort((a, b) => a.at - b.at)[0];
    if (due === undefined) break;
    timers = timers.filter((t) => t.id !== due.id);
    now = due.at;
    due.fn();
  }
  now = end;
}

function make(): Session {
  return new Session({
    serviceRoot: 'https://host.example/baccarat/',
    clientBuild: 'test',
    socket: (url) => {
      const s = new FakeSocket(url);
      sockets.push(s);
      return s;
    },
    login: () => {
      logins++;
      if (loginFails) return Promise.reject(new Error('offline'));
      return Promise.resolve({
        accessToken: `token-${String(logins)}`,
        expiresAt: UNIX + 3_600,
        wsUrl: 'v1/ws',
      });
    },
    store: {
      load: () => saved,
      save: (l) => {
        saved = l;
      },
      clear: () => {
        saved = null;
      },
    },
    sched: {
      now: () => now,
      unixNow: () => UNIX,
      setTimeout: (fn, ms) => {
        timers.push({ at: now + ms, fn, id: nextId });
        return nextId++;
      },
      clearTimeout: (id) => {
        timers = timers.filter((t) => t.id !== id);
      },
    },
    onMessage: () => undefined,
    onStatus: (s) => {
      statuses.push(s);
    },
  });
}

const last = (): FakeSocket => sockets[sockets.length - 1]!;

beforeEach(() => {
  now = 0;
  timers = [];
  sockets = [];
  logins = 0;
  loginFails = false;
  saved = null;
  statuses = [];
});

describe('關線碼的動作和 protocol.md §6.2 一致（lessons L-802）', () => {
  const start = protocolDoc.indexOf('### 6.2 關線碼');
  const table = protocolDoc.slice(start, protocolDoc.indexOf('\n## ', start));
  const rows = [...table.matchAll(/^\| (\d{4}) \|[^|\n]*\|[^|\n]*\|[^|\n]*\| `(\w+)` \|$/gm)].map(
    (m) => ({ code: Number(m[1]), action: m[2] }),
  );

  it('讀得到整張表', () => {
    expect(start).toBeGreaterThan(0);
    expect(rows.length).toBeGreaterThanOrEqual(10);
  });

  it('每一列的關線碼，用戶端都照「用戶端」欄的動作做', () => {
    for (const r of rows) expect([r.code, closeAction(r.code)]).toEqual([r.code, r.action]);
  });

  it('用戶端另外列的關線碼都在表裡', () => {
    const documented = new Set(rows.map((r) => r.code));
    expect(CLOSE_CODES.filter((c) => !documented.has(c))).toEqual([]);
  });

  it('表外的關線碼（瀏覽器的 1006、之後新增的）保留憑證照退避重連', () => {
    for (const code of [1006, 4007, 4999]) expect(closeAction(code)).toBe('retry');
  });
});

it('網址對服務根解析：留在前綴裡，換成 wss', () => {
  expect(resolveWsUrl('v1/ws', 'https://host.example/baccarat/')).toBe(
    'wss://host.example/baccarat/v1/ws',
  );
  expect(resolveWsUrl('v1/ws', 'http://localhost:5173/')).toBe('ws://localhost:5173/v1/ws');
});

describe('登入與連線', () => {
  it('第一次：登入、存起來、連線、第一則是 Hello', async () => {
    make().start();
    await flush();
    expect(logins).toBe(1);
    expect(saved?.accessToken).toBe('token-1');
    last().opened();
    expect(last().sent).toEqual(['hello']);
    expect(last().tokens).toEqual(['token-1']);
    expect(statuses).toEqual(['connecting', 'open']);
  });

  it('有沒過期的 token 就不登入；快過期的不用', async () => {
    saved = { accessToken: 'kept', expiresAt: UNIX + 600, wsUrl: 'v1/ws' };
    make().start();
    last().opened();
    expect(logins).toBe(0);
    expect(last().tokens).toEqual(['kept']);
    saved = { accessToken: 'old', expiresAt: UNIX + 30, wsUrl: 'v1/ws' };
    make().start();
    await flush();
    expect(logins).toBe(1);
  });

  it('Ping：開頭連續 5 次、間隔 150 ms，之後每 2 秒', async () => {
    make().start();
    await flush();
    last().opened();
    await advance(760);
    expect(last().sent.filter((c) => c === 'ping')).toHaveLength(5);
    await advance(1_000);
    expect(last().sent.filter((c) => c === 'ping')).toHaveLength(5);
    await advance(1_100);
    expect(last().sent.filter((c) => c === 'ping')).toHaveLength(6);
  });
});

describe('斷線', () => {
  it('退避 0.5、1、2、4、8、8 秒；收到快照就從頭算', async () => {
    make().start();
    await flush();
    for (const wait of [500, 1_000, 2_000, 4_000, 8_000, 8_000]) {
      const n = sockets.length;
      last().drop(1006);
      await advance(wait - 1);
      expect(sockets).toHaveLength(n);
      await advance(1);
      expect(sockets).toHaveLength(n + 1);
    }
    last().opened();
    last().snapshot();
    const n = sockets.length;
    last().drop(1001);
    await advance(500);
    expect(sockets).toHaveLength(n + 1);
  });

  it('登入失敗也退避重試', async () => {
    loginFails = true;
    make().start();
    await flush();
    expect(statuses).toEqual(['connecting', 'reconnecting']);
    loginFails = false;
    await advance(500);
    expect(sockets).toHaveLength(1);
  });

  it('4001：清掉 token 馬上重新登入；又被拒就照退避', async () => {
    saved = { accessToken: 'stale', expiresAt: UNIX + 600, wsUrl: 'v1/ws' };
    make().start();
    last().opened();
    last().drop(4001);
    await flush();
    expect(logins).toBe(1);
    expect(sockets).toHaveLength(2);
    last().opened();
    expect(last().tokens).toEqual(['token-1']);
    last().drop(4001);
    await flush();
    expect(sockets).toHaveLength(2);
    await advance(1_000);
    expect(sockets).toHaveLength(3);
  });

  it('4002（握手逾時）：保留憑證照退避重連，仍是同一位玩家', async () => {
    saved = { accessToken: 'mine', expiresAt: UNIX + 600, wsUrl: 'v1/ws' };
    make().start();
    last().opened();
    last().drop(4002);
    await flush();
    expect(saved).not.toBeNull();
    expect(sockets).toHaveLength(1);
    await advance(500);
    expect(sockets).toHaveLength(2);
    last().opened();
    expect(last().tokens).toEqual(['mine']);
    expect(logins).toBe(0);
  });

  it('4009：不重連，等玩家按繼續', async () => {
    const s = make();
    s.start();
    await flush();
    last().opened();
    last().drop(4009);
    await advance(60_000);
    expect(statuses.at(-1)).toBe('replaced');
    expect(sockets).toHaveLength(1);
    s.start();
    await flush();
    expect(sockets).toHaveLength(2);
  });

  it('15 秒沒收到任何訊息就自己斷線重連', async () => {
    make().start();
    await flush();
    last().opened();
    last().snapshot();
    const first = last();
    await advance(15_000);
    expect(first.closed).toBe(false);
    await advance(3_000);
    expect(first.closed).toBe(true);
    expect(sockets).toHaveLength(2);
  });

  it('重新領積分：換一個新的訪客', async () => {
    const s = make();
    s.start();
    await flush();
    last().opened();
    const first = last();
    s.renew();
    await flush();
    expect(first.closed).toBe(true);
    expect(logins).toBe(2);
    expect(saved?.accessToken).toBe('token-2');
  });
});
