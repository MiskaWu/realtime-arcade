// 連線的生命週期：訪客登入、WebSocket、Hello、Ping 節奏、斷線判定與退避重連（table.md §9）。
// 時間、計時器、儲存、fetch 與 WebSocket 都由呼叫端注入，測試用假的。
import type { OutgoingBet, ServerMsg } from '../shared/domain';
import { resolveWsUrl } from './api';
import type { GuestLogin } from './api';
import { decodeServerMessage, encodeHello, encodePing, encodePlaceBet } from './codec';

/** 用到的 WebSocket 子集。 */
export interface SocketLike {
  binaryType: BinaryType;
  readonly readyState: number;
  send(data: Uint8Array<ArrayBuffer>): void;
  close(code?: number, reason?: string): void;
  onopen: ((ev: Event) => void) | null;
  onmessage: ((ev: MessageEvent) => void) | null;
  onclose: ((ev: CloseEvent) => void) | null;
}

export interface Scheduler {
  /** 本機單調毫秒。 */
  now(): number;
  /** Unix 秒（只用來看 token 過期了沒）。 */
  unixNow(): number;
  setTimeout(fn: () => void, ms: number): number;
  clearTimeout(handle: number): void;
}

export interface TokenStore {
  load(): GuestLogin | null;
  save(login: GuestLogin): void;
  clear(): void;
}

export type SessionStatus = 'connecting' | 'open' | 'reconnecting' | 'replaced' | 'outdated';

export interface SessionOptions {
  readonly serviceRoot: string;
  readonly clientBuild: string;
  readonly socket: (url: string) => SocketLike;
  readonly login: () => Promise<GuestLogin>;
  readonly store: TokenStore;
  readonly sched: Scheduler;
  readonly onMessage: (msg: ServerMsg) => void;
  readonly onStatus: (status: SessionStatus, note: string) => void;
}

const BACKOFF_MS: readonly number[] = [500, 1_000, 2_000, 4_000, 8_000];
const PING_BURST = 5;
const PING_BURST_INTERVAL_MS = 150;
const PING_INTERVAL_MS = 2_000;
/** 這麼久沒收到任何訊息就自己斷線重連；伺服器每 2 秒至少會回一個 Pong。 */
const SILENT_MS = 15_000;
/** 剩不到這麼久就過期的 token 不用了。 */
const TOKEN_MARGIN_SEC = 60;
const OPEN = 1;

/**
 * 收到關線碼之後要做什麼（protocol.md §6.2 的「用戶端」欄）：
 * retry 保留憑證照退避重連；full 同 retry 並說明牌桌滿了；renew 清掉憑證換新訪客；
 * outdated 不重連、提示重新整理；replaced 不重連、等玩家按繼續。
 */
export type CloseAction = 'retry' | 'full' | 'renew' | 'outdated' | 'replaced';

/** 只列不是 retry 的關線碼；表外的（含瀏覽器自己產生的 1006、握手逾時 4002）一律 retry，保留憑證。 */
const CLOSE_ACTION: Readonly<Partial<Record<number, CloseAction>>> = {
  4001: 'renew',
  4004: 'outdated',
  4005: 'full',
  4009: 'replaced',
};

export function closeAction(code: number): CloseAction {
  return CLOSE_ACTION[code] ?? 'retry';
}

/** 表裡列出的關線碼，給測試比對 protocol.md。 */
export const CLOSE_CODES: readonly number[] = Object.keys(CLOSE_ACTION).map(Number);

export class Session {
  private ws: SocketLike | null = null;
  private attempt = 0;
  private timer = 0;
  private pingTimer = 0;
  private pingsSent = 0;
  private lastHeardAt = 0;
  /** 每次重新開始就加一：晚到的登入回覆與舊連線的事件靠它認出來。 */
  private epoch = 0;

  constructor(private readonly o: SessionOptions) {}

  /** 開始，或在「在這裡繼續」之後重新開始。 */
  start(): void {
    this.reset();
    this.attempt = 0;
    this.o.onStatus('connecting', '');
    this.connect();
  }

  /** 換一個新的訪客（重新領積分）。 */
  renew(): void {
    this.o.store.clear();
    this.start();
  }

  /** 回 false 表示沒有送出去。 */
  placeBet(bet: OutgoingBet): boolean {
    return this.send(encodePlaceBet(bet));
  }

  private connect(): void {
    const saved = this.o.store.load();
    if (saved !== null && saved.expiresAt - TOKEN_MARGIN_SEC > this.o.sched.unixNow()) {
      this.open(saved);
      return;
    }
    const epoch = this.epoch;
    this.o.login().then(
      (login) => {
        if (epoch !== this.epoch) return;
        this.o.store.save(login);
        this.open(login);
      },
      () => {
        if (epoch === this.epoch) this.retry('連不上伺服器，自動再試');
      },
    );
  }

  private open(login: GuestLogin): void {
    let ws: SocketLike;
    try {
      ws = this.o.socket(resolveWsUrl(login.wsUrl, this.o.serviceRoot));
    } catch {
      this.retry('連不上伺服器，自動再試');
      return;
    }
    ws.binaryType = 'arraybuffer';
    this.ws = ws;
    this.lastHeardAt = this.o.sched.now();
    ws.onopen = () => {
      this.lastHeardAt = this.o.sched.now();
      ws.send(encodeHello(login.accessToken, this.o.clientBuild));
      this.o.onStatus('open', '');
    };
    ws.onmessage = (ev) => {
      this.onData(ev.data);
    };
    ws.onclose = (ev) => {
      this.onClosed(ev.code);
    };
    // 一直沒有快照（握手卡住）也會在這裡被發現。
    this.pingsSent = 0;
    this.armPing(PING_BURST_INTERVAL_MS);
  }

  private onData(data: unknown): void {
    if (!(data instanceof ArrayBuffer)) return;
    this.lastHeardAt = this.o.sched.now();
    const msg = decodeServerMessage(new Uint8Array(data));
    if (msg === null) return;
    if (msg.type === 'snapshot') this.attempt = 0;
    this.o.onMessage(msg);
  }

  private onClosed(code: number): void {
    this.reset();
    switch (closeAction(code)) {
      case 'renew':
        // token 過期或伺服器重開：換一個新的訪客。馬上試一次，再失敗就照退避。
        this.o.store.clear();
        if (this.attempt === 0) {
          this.attempt = 1;
          this.o.onStatus('reconnecting', '');
          this.connect();
          return;
        }
        this.retry('');
        return;
      case 'replaced':
        this.o.onStatus('replaced', '');
        return;
      case 'outdated':
        this.o.onStatus('outdated', '');
        return;
      case 'full':
        this.retry('牌桌滿了，等有空位');
        return;
      case 'retry':
        this.retry('');
    }
  }

  private retry(note: string): void {
    this.reset();
    const delay = BACKOFF_MS[Math.min(this.attempt, BACKOFF_MS.length - 1)] ?? 8_000;
    this.attempt++;
    this.o.onStatus('reconnecting', note);
    this.timer = this.o.sched.setTimeout(() => {
      this.timer = 0;
      this.connect();
    }, delay);
  }

  private armPing(delay: number): void {
    this.pingTimer = this.o.sched.setTimeout(() => {
      this.pingTimer = 0;
      if (this.o.sched.now() - this.lastHeardAt > SILENT_MS) {
        this.retry('');
        return;
      }
      if (this.send(encodePing(this.o.sched.now()))) this.pingsSent++;
      this.armPing(this.pingsSent < PING_BURST ? PING_BURST_INTERVAL_MS : PING_INTERVAL_MS);
    }, delay);
  }

  private send(bytes: Uint8Array<ArrayBuffer>): boolean {
    if (this.ws?.readyState !== OPEN) return false;
    this.ws.send(bytes);
    return true;
  }

  /** 丟掉目前的連線與計時器；之後它們的事件都不算數。 */
  private reset(): void {
    this.epoch++;
    if (this.timer !== 0) this.o.sched.clearTimeout(this.timer);
    if (this.pingTimer !== 0) this.o.sched.clearTimeout(this.pingTimer);
    this.timer = 0;
    this.pingTimer = 0;
    const ws = this.ws;
    this.ws = null;
    if (ws === null) return;
    ws.onopen = null;
    ws.onmessage = null;
    ws.onclose = null;
    ws.close();
  }
}
