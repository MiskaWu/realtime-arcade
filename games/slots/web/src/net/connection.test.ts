import { create, toBinary } from '@bufbuild/protobuf';
import { describe, expect, test } from 'vitest';
import { ServerMessageSchema } from '../gen/slots/v1/game_pb';
import type { ServerMsg } from '../shared/domain';
import { Connection } from './connection';
import type { FatalReason, SocketLike } from './connection';

class FakeSocket implements SocketLike {
  binaryType: BinaryType = 'blob';
  sent: Uint8Array[] = [];
  closed = false;
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  send(d: Uint8Array): void {
    this.sent.push(d);
  }
  close(): void {
    this.closed = true;
  }
  open(): void {
    this.onopen?.({} as Event);
  }
  pong(): void {
    const b = toBinary(
      ServerMessageSchema,
      create(ServerMessageSchema, { payload: { case: 'pong', value: {} } }),
    );
    this.onmessage?.({ data: b.buffer } as MessageEvent);
  }
  drop(code: number): void {
    this.onclose?.({ code } as CloseEvent);
  }
}

function setup() {
  let now = 0;
  const timers = new Map<number, { at: number; fn: () => void }>();
  let next = 1;
  const sockets: FakeSocket[] = [];
  const got: ServerMsg[] = [];
  const fatal: FatalReason[] = [];
  let downs = 0;
  const conn = new Connection({
    title: { id: 'neon-orchard', reels: 5, rows: 3 },
    factory: () => {
      const s = new FakeSocket();
      sockets.push(s);
      return s;
    },
    sched: {
      now: () => now,
      setTimeout: (fn, ms) => {
        timers.set(next, { at: now + ms, fn });
        return next++;
      },
      clearTimeout: (h) => timers.delete(h),
    },
    hello: () => ({ type: 'hello', token: 't', presented: '' }),
    onMessage: (m) => got.push(m),
    onDown: () => downs++,
    onFatal: (r) => fatal.push(r),
  });
  const advance = (ms: number) => {
    const end = now + ms;
    for (;;) {
      const due = [...timers.entries()]
        .filter(([, t]) => t.at <= end)
        .sort((a, b) => a[1].at - b[1].at)[0];
      if (due === undefined) break;
      timers.delete(due[0]);
      now = due[1].at;
      due[1].fn();
    }
    now = end;
  };
  return { conn, sockets, got, fatal, advance, downs: () => downs };
}

describe('Connection', () => {
  test('連上先送 Hello；之後定時 Ping', () => {
    const t = setup();
    t.conn.connect();
    t.sockets[0]!.open();
    expect(t.sockets[0]!.sent).toHaveLength(1);
    t.sockets[0]!.pong();
    expect(t.got).toEqual([{ type: 'pong' }]);
    t.advance(5000);
    expect(t.sockets[0]!.sent).toHaveLength(2);
  });

  test('斷線後退避重連，連上之後退避歸零', () => {
    const t = setup();
    t.conn.connect();
    t.sockets[0]!.drop(1006);
    expect(t.downs()).toBe(1);
    t.advance(499);
    expect(t.sockets).toHaveLength(1);
    t.advance(1);
    expect(t.sockets).toHaveLength(2);
    t.sockets[1]!.drop(1006);
    t.advance(999);
    expect(t.sockets).toHaveLength(2);
    t.advance(1);
    t.sockets[2]!.open();
    t.sockets[2]!.pong();
    t.sockets[2]!.drop(1001);
    t.advance(500);
    expect(t.sockets).toHaveLength(4);
  });

  test('太久沒收到任何訊息（12 秒後的第一次檢查）就重建連線', () => {
    const t = setup();
    t.conn.connect();
    t.sockets[0]!.open();
    t.advance(14_999);
    expect(t.sockets[0]!.closed).toBe(false);
    t.advance(1);
    expect(t.sockets[0]!.closed).toBe(true);
    expect(t.downs()).toBe(1);
  });

  test('不重連的關線碼交給呼叫端', () => {
    for (const [code, reason] of [
      [4001, 'unauthenticated'],
      [4004, 'outdated'],
      [4008, 'replaced'],
    ] as const) {
      const t = setup();
      t.conn.connect();
      t.sockets[0]!.drop(code);
      t.advance(60_000);
      expect(t.fatal).toEqual([reason]);
      expect(t.sockets).toHaveLength(1);
    }
  });

  test('沒接上時送出的訊息直接丟掉，由狀態機的重送處理', () => {
    const t = setup();
    t.conn.connect();
    t.conn.send({ type: 'ack', roundId: 'x' });
    expect(t.sockets[0]!.sent).toHaveLength(0);
  });
});
