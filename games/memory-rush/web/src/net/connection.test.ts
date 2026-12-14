// 連線生命週期：Hello、Ping 節奏、斷線判定、退避重連（netcode §4、§9），以假 WebSocket 與假時鐘測試。
import { create, fromBinary, toBinary } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import { ErrorCode } from '../gen/memoryrush/v1/common_pb';
import { ClientMessageSchema, ServerMessageSchema } from '../gen/memoryrush/v1/realtime_pb';
import type { ServerMsg } from '../shared/domain';
import { BACKOFF_MS, Connection, MAX_RECONNECTS, PING_BURST, backoffDelay } from './connection';
import type { ConnStatus, Scheduler, SocketLike } from './connection';

class FakeScheduler implements Scheduler {
  t = 0;
  private seq = 0;
  private readonly timers = new Map<number, { at: number; fn: () => void }>();
  now(): number {
    return this.t;
  }
  setTimeout(fn: () => void, ms: number): number {
    this.seq++;
    this.timers.set(this.seq, { at: this.t + ms, fn });
    return this.seq;
  }
  clearTimeout(h: number): void {
    this.timers.delete(h);
  }
  random(): number {
    return 0.5;
  }
  /** 把時間往前推，依序觸發到期的計時器。 */
  advance(ms: number): void {
    const end = this.t + ms;
    for (;;) {
      let next: [number, { at: number; fn: () => void }] | undefined;
      for (const e of this.timers)
        if (e[1].at <= end && (next === undefined || e[1].at < next[1].at)) next = e;
      if (next === undefined) break;
      this.timers.delete(next[0]);
      this.t = next[1].at;
      next[1].fn();
    }
    this.t = end;
  }
}

class FakeSocket implements SocketLike {
  binaryType: BinaryType = 'blob';
  readyState = 0;
  sent: Uint8Array[] = [];
  closedWith: number | null = null;
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  constructor(readonly url: string) {}
  send(data: Uint8Array): void {
    this.sent.push(data);
  }
  close(code?: number): void {
    this.closedWith = code ?? 1000;
    this.readyState = 3;
  }
  // 測試端操作
  open(): void {
    this.readyState = 1;
    this.onopen?.({} as Event);
  }
  serverClose(code: number): void {
    this.readyState = 3;
    this.onclose?.({ code } as CloseEvent);
  }
  deliver(init: Parameters<typeof create<typeof ServerMessageSchema>>[1]): void {
    const bytes = toBinary(ServerMessageSchema, create(ServerMessageSchema, init));
    this.onmessage?.({ data: bytes.slice().buffer } as MessageEvent);
  }
  kinds(): (string | undefined)[] {
    return this.sent.map((b) => fromBinary(ClientMessageSchema, b).payload.case);
  }
}

function setup() {
  const sched = new FakeScheduler();
  const sockets: FakeSocket[] = [];
  const msgs: ServerMsg[] = [];
  const statuses: [ConnStatus, string][] = [];
  const conn = new Connection({
    url: 'ws://x/v1/ws',
    roomToken: 'tok',
    clientBuild: 'test',
    factory: (url) => {
      const s = new FakeSocket(url);
      sockets.push(s);
      return s;
    },
    sched,
    lastSeenTick: () => 42,
    onMessage: (m) => msgs.push(m),
    onStatus: (s, d) => statuses.push([s, d]),
  });
  conn.start();
  const last = () => {
    const s = sockets[sockets.length - 1];
    if (s === undefined) throw new Error('沒有 socket');
    return s;
  };
  return { sched, sockets, msgs, statuses, conn, last };
}

describe('Connection', () => {
  it('連上就送 Hello，接著連續 5 次 Ping（150 ms 間隔），之後每 2 秒', () => {
    const { sched, last } = setup();
    last().open();
    const hello = fromBinary(ClientMessageSchema, last().sent[0] ?? new Uint8Array());
    expect(hello.payload).toMatchObject({
      case: 'hello',
      value: { roomToken: 'tok', lastSeenTick: 42 },
    });
    sched.advance(600);
    expect(
      last()
        .kinds()
        .filter((k) => k === 'ping'),
    ).toHaveLength(PING_BURST);
    sched.advance(1999);
    expect(
      last()
        .kinds()
        .filter((k) => k === 'ping'),
    ).toHaveLength(PING_BURST);
    sched.advance(1);
    expect(
      last()
        .kinds()
        .filter((k) => k === 'ping'),
    ).toHaveLength(PING_BURST + 1);
  });

  it('解碼後把訊息交給上層', () => {
    const { last, msgs } = setup();
    last().open();
    last().deliver({ payload: { case: 'frame', value: { tick: 3, prices: [1, 1, 1, 1, 1] } } });
    expect(msgs[0]).toMatchObject({ type: 'frame', frame: { tick: 3 } });
  });

  it('對局中 1 秒沒有 Frame → 斷線並以退避重連；開局前不判定', () => {
    const { sched, sockets, conn, last } = setup();
    last().open();
    sched.advance(5000);
    expect(sockets).toHaveLength(1); // 看門狗未啟用
    conn.setFrameWatchdog(true);
    sched.advance(900);
    last().deliver({ payload: { case: 'frame', value: { tick: 1 } } });
    sched.advance(900);
    expect(sockets).toHaveLength(1);
    sched.advance(300);
    expect(sockets[0]?.closedWith).toBe(4000);
    // 第一次重連立刻開始（主動斷線不等退避）
    sched.advance(1);
    expect(sockets).toHaveLength(2);
    expect(conn.reconnectCount).toBe(1);
  });

  it('連線中斷：退避 250、500、1000、2000 ms（±20%），同一局最多 5 次', () => {
    const { sched, sockets, statuses, last } = setup();
    last().open();
    const waits: number[] = [];
    for (let i = 0; i < MAX_RECONNECTS; i++) {
      const before = sockets.length;
      last().serverClose(1006);
      let waited = 0;
      while (sockets.length === before) {
        sched.advance(10);
        waited += 10;
      }
      waits.push(waited);
    }
    expect(waits).toEqual([250, 500, 1000, 2000, 2000].map((ms) => Math.ceil(ms / 10) * 10));
    last().serverClose(1006);
    expect(statuses[statuses.length - 1]?.[0]).toBe('failed');
  });

  it('升級之前就被拒（429／503，瀏覽器只看到 error 與 1006、沒有 open）：照樣退避 250、500、1000、2000 ms，同一局最多 5 次', () => {
    const { sched, sockets, statuses, last } = setup();
    const waits: number[] = [];
    for (let i = 0; i < MAX_RECONNECTS; i++) {
      const before = sockets.length;
      last().onerror?.({} as Event);
      last().serverClose(1006);
      let waited = 0;
      while (sockets.length === before) {
        sched.advance(10);
        waited += 10;
      }
      waits.push(waited);
    }
    expect(waits).toEqual([250, 500, 1000, 2000, 2000].map((ms) => Math.ceil(ms / 10) * 10));
    expect(sockets.every((s) => s.sent.length === 0)).toBe(true);
    last().onerror?.({} as Event);
    last().serverClose(1006);
    expect(statuses[statuses.length - 1]?.[0]).toBe('failed');
  });

  it('已經在重連時再說連線可疑：不多用一次額度、不跳過退避', () => {
    const { conn, sched, sockets, last } = setup();
    last().open();
    // 斷線前這條連線已經收過快照，才分得出是哪一道檢查擋下的
    last().deliver({ payload: { case: 'snapshot', value: {} } });
    last().serverClose(1006);
    for (let i = 0; i < MAX_RECONNECTS * 2; i++) conn.reconnectNow('連續沒有收到開火確認');
    expect(conn.state).toBe('reconnecting');
    expect(conn.reconnectCount).toBe(1);
    sched.advance(100);
    expect(sockets).toHaveLength(1);
    sched.advance(300);
    expect(sockets).toHaveLength(2);
    // 新的連線還沒接上也一樣
    conn.reconnectNow('連續沒有收到開火確認');
    expect(conn.reconnectCount).toBe(1);
    last().open();
    expect(conn.state).toBe('open');
  });

  it('重連剛接上、快照還沒到：舊的開火逾時不算連線可疑', () => {
    const { conn, sched, sockets, last } = setup();
    last().open();
    // 斷線前這條連線已經收過快照，才分得出是哪一道檢查擋下的
    last().deliver({ payload: { case: 'snapshot', value: {} } });
    last().serverClose(1006);
    sched.advance(400);
    expect(sockets).toHaveLength(2);
    last().open();
    expect(conn.state).toBe('open');
    conn.reconnectNow('連續沒有收到開火確認');
    last().deliver({ payload: { case: 'welcome', value: {} } });
    conn.reconnectNow('連續沒有收到開火確認');
    expect(conn.reconnectCount).toBe(1);
    expect(conn.state).toBe('open');
    // 快照到了：舊的開火已經照快照收掉，之後的逾時才是這條連線的
    last().deliver({ payload: { case: 'snapshot', value: {} } });
    conn.reconnectNow('連續沒有收到開火確認');
    expect(conn.reconnectCount).toBe(2);
  });

  it('一次斷線重試兩次才接上：重連次數 2，成功接回 1；第一次連上不算接回', () => {
    const { conn, sched, sockets, last } = setup();
    last().open();
    last().deliver({ payload: { case: 'snapshot', value: {} } });
    expect(conn.resumeCount).toBe(0);
    last().serverClose(1006);
    sched.advance(400);
    expect(sockets).toHaveLength(2);
    last().serverClose(1006); // 還沒接上又斷
    sched.advance(800);
    expect(sockets).toHaveLength(3);
    last().open();
    expect(conn.resumeCount).toBe(0); // 接上但快照還沒到
    last().deliver({ payload: { case: 'snapshot', value: {} } });
    last().deliver({ payload: { case: 'snapshot', value: {} } }); // 同一條連線後續的快照不再算
    expect(conn.reconnectCount).toBe(2);
    expect(conn.resumeCount).toBe(1);
  });

  it('接上之後快照一直不來：看門狗照樣重連', () => {
    const { conn, sched, sockets, last } = setup();
    last().open();
    conn.setFrameWatchdog(true);
    sched.advance(1300);
    expect(sockets[0]?.closedWith).toBe(4000);
    expect(conn.reconnectCount).toBe(1);
  });

  it('退避抖動在 ±20% 內', () => {
    for (let i = 0; i < 4; i++) {
      const base = BACKOFF_MS[i] ?? 0;
      expect(backoffDelay(i, 0)).toBeCloseTo(base * 0.8, 9);
      expect(backoffDelay(i, 0.999999)).toBeLessThan(base * 1.2);
      expect(backoffDelay(i, 0.999999)).toBeGreaterThan(base * 1.199);
    }
  });

  it('SLOW_CONSUMER（4008）立刻重連；REPLACED（4009）不重連', () => {
    const a = setup();
    a.last().open();
    a.last().deliver({
      payload: { case: 'error', value: { code: ErrorCode.SLOW_CONSUMER, message: 'slow' } },
    });
    a.last().serverClose(4008);
    a.sched.advance(0);
    expect(a.sockets).toHaveLength(2);

    const b = setup();
    b.last().open();
    b.last().serverClose(4009);
    b.sched.advance(10_000);
    expect(b.sockets).toHaveLength(1);
    expect(b.statuses[b.statuses.length - 1]?.[0]).toBe('failed');
  });

  it('對局結束（1000）就關閉，不重連', () => {
    const { sched, sockets, statuses, last } = setup();
    last().open();
    last().serverClose(1000);
    sched.advance(10_000);
    expect(sockets).toHaveLength(1);
    expect(statuses[statuses.length - 1]?.[0]).toBe('closed');
  });

  it('送開火：只有 socket 開著時才送', () => {
    const { conn, last } = setup();
    expect(conn.sendFire(1, 3000, 2, 10)).toBe(false);
    last().open();
    expect(conn.sendFire(1, 3000, 2, 10)).toBe(true);
    expect(last().kinds()).toContain('fire');
  });
});
