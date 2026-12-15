import { create, toBinary } from '@bufbuild/protobuf';
import { describe, expect, test } from 'vitest';
import { ServerMessageSchema } from '../gen/slots/v1/game_pb';
import type { ServerMsg } from '../shared/domain';
import { Connection } from './connection';
import type { FatalReason, LinkStatus, SocketLike } from './connection';
import { NEON_ORCHARD } from '../shared/titles/neon-orchard';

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
  const links: LinkStatus[] = [];
  const conn = new Connection({
    title: NEON_ORCHARD,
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
    onLink: (l) => links.push(l),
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
  return { conn, sockets, got, fatal, links, advance, downs: () => downs };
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
      // 款式不存在或沒有在這個部署環境開放（game-rules 協定表的 Hello 列）：重連也一樣，不重連
      [4005, 'closed'],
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

describe('連線狀態四級（game-rules §12.1 條件 2、§2.4；#85 U2）', () => {
  test('正常 → 不穩 → 正常：連著但 8 秒以上沒收到任何訊息就是不穩，再收到就回正常', () => {
    const t = setup();
    t.conn.connect();
    t.sockets[0]!.open();
    t.sockets[0]!.pong();
    t.advance(5000); // 5 秒的檢查：沒到門檻
    expect(t.links).toEqual([]);
    t.advance(5000); // 10 秒的檢查：10 秒沒收到
    expect(t.links).toEqual(['unstable']);
    t.sockets[0]!.pong();
    expect(t.links).toEqual(['unstable', 'ok']);
    expect(t.downs()).toBe(0);
  });

  test('不穩 → 重連中：12 秒沒收到就重建，交給斷線處理', () => {
    const t = setup();
    t.conn.connect();
    t.sockets[0]!.open();
    t.advance(10_000);
    expect(t.links).toEqual(['unstable']);
    t.advance(5000);
    expect(t.downs()).toBe(1);
    expect(t.sockets[0]!.closed).toBe(true);
  });

  test('重連中 → 離線：自動重連 5 次都沒接上就停，不再自動退避', () => {
    const t = setup();
    t.conn.connect();
    for (let i = 0; i < 5; i++) {
      t.sockets[i]!.drop(1006);
      expect(t.links).toEqual([]);
      t.advance(8000);
    }
    t.sockets[5]!.drop(1006);
    expect(t.links).toEqual(['offline']);
    expect(t.downs()).toBe(6);
    t.advance(60_000);
    expect(t.sockets).toHaveLength(6);
  });

  test('離線後按重新連線（或網路恢復）：馬上試一次；沒接上就回到離線，接上就重新算次數', () => {
    const t = setup();
    t.conn.connect();
    for (let i = 0; i < 6; i++) {
      t.sockets[i]!.drop(1006);
      t.advance(8000);
    }
    t.conn.nudge();
    expect(t.sockets).toHaveLength(7);
    t.sockets[6]!.drop(1006);
    expect(t.links).toEqual(['offline', 'offline']);
    t.conn.nudge();
    t.sockets[7]!.open();
    t.sockets[7]!.pong();
    t.sockets[7]!.drop(1006);
    t.advance(500);
    expect(t.sockets).toHaveLength(9); // 接上過：又有 5 次自動重連
  });
});
