// 遊戲的 WebSocket：連上先送 Hello、定時 Ping、太久沒收到訊息就重建、斷線後退避重連。
// 時間與 WebSocket 由呼叫端注入，測試用假的。
import type { ClientMsg, ServerMsg, TitleView } from '../shared/domain';
import { decode, encode } from './codec';

/** 用到的 WebSocket 子集。 */
export interface SocketLike {
  binaryType: BinaryType;
  send(data: Uint8Array<ArrayBuffer>): void;
  close(): void;
  onopen: ((ev: Event) => void) | null;
  onmessage: ((ev: MessageEvent) => void) | null;
  onclose: ((ev: CloseEvent) => void) | null;
}

export interface Scheduler {
  now(): number;
  setTimeout(fn: () => void, ms: number): number;
  clearTimeout(handle: number): void;
}

export type FatalReason = 'unauthenticated' | 'replaced' | 'outdated';

export interface ConnectionOptions {
  /** 這一頁玩的款式：Hello、Spin 帶它的 id，盤面照它的大小檢查。 */
  readonly title: Pick<TitleView, 'id' | 'reels' | 'rows'>;
  readonly factory: () => SocketLike;
  readonly sched: Scheduler;
  readonly hello: () => ClientMsg;
  readonly onMessage: (m: ServerMsg) => void;
  /** 斷線，會自己重連。 */
  readonly onDown: () => void;
  /** 不會自己重連的斷線。 */
  readonly onFatal: (r: FatalReason) => void;
}

const BACKOFF_MS = [500, 1000, 2000, 4000, 8000] as const;
const PING_MS = 5000;
const SILENCE_MS = 12_000;

/** 不自動重連的關線碼。其餘（含伺服器重啟、限流）退避重連。 */
const FATAL: Readonly<Record<number, FatalReason>> = {
  4001: 'unauthenticated',
  4003: 'outdated',
  4004: 'outdated',
  4005: 'outdated',
  4008: 'replaced',
};

export class Connection {
  private ws: SocketLike | null = null;
  private isOpen = false;
  private attempts = 0;
  private heardAt = 0;
  private timer = 0;

  constructor(private readonly o: ConnectionOptions) {}

  /** 立刻連線；已經有連線就丟掉重建。 */
  connect(): void {
    this.drop();
    const ws = this.o.factory();
    this.ws = ws;
    ws.binaryType = 'arraybuffer';
    this.heardAt = this.o.sched.now();
    ws.onopen = () => {
      this.isOpen = true;
      this.send(this.o.hello());
    };
    ws.onmessage = (ev) => {
      if (!(ev.data instanceof ArrayBuffer)) return;
      this.heardAt = this.o.sched.now();
      this.attempts = 0;
      const m = decode(new Uint8Array(ev.data), this.o.title);
      if (m !== null) this.o.onMessage(m);
    };
    ws.onclose = (ev) => {
      const fatal = FATAL[ev.code];
      if (fatal === undefined) {
        this.retry();
        return;
      }
      this.drop();
      this.o.onFatal(fatal);
    };
    this.tick();
  }

  /** 玩家切回這一頁、網路恢復：沒接上就馬上重連，不等退避。 */
  nudge(): void {
    if (this.ws === null) this.connect();
    else this.send({ type: 'ping' });
  }

  /** 沒接上就丟掉，由呼叫端的重送處理。 */
  send(m: ClientMsg): void {
    if (this.ws !== null && this.isOpen) this.ws.send(encode(m, this.o.title));
  }

  /** 不再連線。 */
  stop(): void {
    this.drop();
  }

  /** 定時 Ping；太久沒收到任何訊息（含一直連不上）就重建。 */
  private tick(): void {
    this.timer = this.o.sched.setTimeout(() => {
      if (this.o.sched.now() - this.heardAt >= SILENCE_MS) {
        this.retry();
        return;
      }
      this.send({ type: 'ping' });
      this.tick();
    }, PING_MS);
  }

  private retry(): void {
    this.drop();
    this.o.onDown();
    const ms = BACKOFF_MS[Math.min(this.attempts, BACKOFF_MS.length - 1)] ?? 0;
    this.attempts++;
    this.timer = this.o.sched.setTimeout(() => {
      this.connect();
    }, ms);
  }

  private drop(): void {
    this.o.sched.clearTimeout(this.timer);
    const ws = this.ws;
    this.ws = null;
    this.isOpen = false;
    if (ws === null) return;
    ws.onopen = ws.onmessage = ws.onclose = null;
    ws.close();
  }
}
