// 對局 WebSocket（protocol.md §3、netcode §4、§9）：Hello、Ping 節奏、斷線判定、退避重連。
// 時間來源、計時器、亂數與 WebSocket 都由呼叫端注入，Vitest 以假實作測試。
import type { ServerMsg } from '../shared/domain';
import { ErrorCode } from '../shared/rules';
import { decodeServerMessage, encodeFire, encodeHello, encodePing } from './codec';

/** 我們用到的 WebSocket 子集。 */
export interface SocketLike {
  binaryType: BinaryType;
  readonly readyState: number;
  send(data: Uint8Array<ArrayBuffer>): void;
  close(code?: number, reason?: string): void;
  onopen: ((ev: Event) => void) | null;
  onmessage: ((ev: MessageEvent) => void) | null;
  onclose: ((ev: CloseEvent) => void) | null;
  onerror: ((ev: Event) => void) | null;
}

export type SocketFactory = (url: string) => SocketLike;

export interface Scheduler {
  now(): number;
  setTimeout(fn: () => void, ms: number): number;
  clearTimeout(handle: number): void;
  /** [0, 1) 均勻亂數（退避抖動）。 */
  random(): number;
}

export type ConnStatus = 'connecting' | 'open' | 'reconnecting' | 'closed' | 'failed';

export interface ConnectionOptions {
  readonly url: string;
  readonly roomToken: string;
  readonly clientBuild: string;
  readonly factory: SocketFactory;
  readonly sched: Scheduler;
  /** 重連時 Hello.last_seen_tick 用。 */
  readonly lastSeenTick: () => number;
  readonly onMessage: (msg: ServerMsg, recvAt: number) => void;
  readonly onStatus: (status: ConnStatus, detail: string) => void;
}

/** netcode §9：退避 250 ms、500 ms、1 s、2 s（各加 ±20% 抖動），同一局最多 5 次。 */
export const BACKOFF_MS: readonly number[] = [250, 500, 1000, 2000];
export const MAX_RECONNECTS = 5;
/** 1 秒沒收到任何 Frame 判定斷線。 */
const FRAME_TIMEOUT_MS = 1000;
/** Ping 節奏：開局（PLAYING 開始、重連）連續 5 次、間隔 150 ms；之後每 2 秒。 */
export const PING_BURST = 5;
const PING_BURST_INTERVAL_MS = 150;
const PING_INTERVAL_MS = 2000;
const WATCHDOG_CHECK_MS = 100;

export function backoffDelay(attempt: number, random: number): number {
  const base = BACKOFF_MS[Math.min(attempt, BACKOFF_MS.length - 1)] ?? 2000;
  return base * (0.8 + 0.4 * random);
}

/** 不重連的關線碼（protocol.md §6）。 */
const FATAL_CLOSE: Readonly<Record<number, string>> = {
  1000: '對局結束',
  4001: '驗證失敗（4001）',
  4003: '協定錯誤（4003）',
  4004: '協定版本不支援，請重新整理頁面（4004）',
  4005: '房間不存在或已滿（4005）',
  4009: '同一座位已有新連線（4009）',
};

export class Connection {
  private ws: SocketLike | null = null;
  private status: ConnStatus = 'connecting';
  private reconnects = 0;
  /** 成功接回的次數：重連後的新連線收到第一份快照才算（第一次連上不算）。 */
  private resumes = 0;
  private backoffIndex = 0;
  private pingTimer = 0;
  private burstLeft = 0;
  private watchdogTimer = 0;
  private reconnectTimer = 0;
  private watchdogOn = false;
  private lastFrameAt = 0;
  private lastErrorCode = 0;
  private stopped = false;
  /** 這條連線的快照到了：上一條連線還沒有結果的開火已經照它收掉（netcode §6「重連後」）。 */
  private synced = false;

  constructor(private readonly o: ConnectionOptions) {}

  /** 排過幾次重連（含沒接上就又斷的那幾次）；同一局的額度看這個。 */
  get reconnectCount(): number {
    return this.reconnects;
  }

  /** 成功接回的次數（測試鉤子用）：一次斷線重試幾次都只算一次。 */
  get resumeCount(): number {
    return this.resumes;
  }

  get state(): ConnStatus {
    return this.status;
  }

  start(): void {
    this.open();
  }

  /** 主動關閉（離開房間）；之後不再重連。 */
  close(): void {
    this.stopped = true;
    this.clearTimers();
    const ws = this.ws;
    this.ws = null;
    if (ws !== null) {
      detach(ws);
      ws.close(1000, 'client leaving');
    }
    this.setStatus('closed', '已離開');
  }

  sendFire(clientSeq: number, angle: number, bet: number, clientTick: number): boolean {
    return this.send(encodeFire(clientSeq, angle, bet, Math.max(0, Math.floor(clientTick))));
  }

  /** PLAYING 開始、重連後：連續 5 次 Ping、間隔 150 ms，之後回到每 2 秒。 */
  pingBurst(): void {
    this.burstLeft = PING_BURST;
    this.schedulePing(0);
  }

  /** 對局進行中（PLAYING／BOSS）才啟用「1 秒沒有 Frame 就斷線」的判定；開局前與結算後不會每 tick 送 Frame。 */
  setFrameWatchdog(on: boolean): void {
    this.watchdogOn = on;
    this.lastFrameAt = this.o.sched.now();
  }

  /**
   * 連線可疑（例如連續 ack 逾時）：主動斷線並重連。這條連線接上、快照也到了才算數：在那之前逾時的
   * 多半是上一條連線送出的開火，還沒照快照對過帳，理了會跳過退避把同一局的重連額度用完（lessons L-702）。
   */
  reconnectNow(reason: string): void {
    if (this.status === 'open' && this.synced) this.restart(reason);
  }

  private restart(reason: string): void {
    if (this.stopped) return;
    const ws = this.ws;
    this.ws = null;
    if (ws !== null) {
      detach(ws);
      ws.close(4000, reason);
    }
    this.scheduleReconnect(0, reason);
  }

  private open(): void {
    if (this.stopped) return;
    this.synced = false;
    this.setStatus(this.reconnects === 0 ? 'connecting' : 'reconnecting', '連線中');
    let ws: SocketLike;
    try {
      ws = this.o.factory(this.o.url);
    } catch (e: unknown) {
      this.scheduleReconnect(undefined, e instanceof Error ? e.message : '無法建立連線');
      return;
    }
    ws.binaryType = 'arraybuffer';
    this.ws = ws;
    this.lastErrorCode = 0;
    ws.onopen = () => {
      ws.send(encodeHello(this.o.roomToken, this.o.lastSeenTick(), this.o.clientBuild));
      this.setStatus('open', '已連線');
      this.lastFrameAt = this.o.sched.now();
      this.pingBurst();
      this.armWatchdog();
    };
    ws.onmessage = (ev) => {
      this.onData(ev.data);
    };
    ws.onclose = (ev) => {
      this.onClosed(ws, ev.code);
    };
    ws.onerror = () => {
      // close 事件一定隨後到；在那裡統一處理。
    };
  }

  private onData(data: unknown): void {
    if (!(data instanceof ArrayBuffer)) return;
    const now = this.o.sched.now();
    const msg = decodeServerMessage(new Uint8Array(data));
    if (msg === null) return;
    if (msg.type === 'frame') this.lastFrameAt = now;
    if (msg.type === 'welcome') this.backoffIndex = 0;
    if (msg.type === 'snapshot') {
      if (!this.synced && this.reconnects > 0) this.resumes++;
      this.synced = true;
    }
    if (msg.type === 'error') this.lastErrorCode = msg.error.code;
    this.o.onMessage(msg, now);
  }

  private onClosed(ws: SocketLike, code: number): void {
    if (ws !== this.ws) return;
    this.ws = null;
    this.clearTimers();
    if (this.stopped) return;
    if (this.lastErrorCode === ErrorCode.SlowConsumer || code === 4008) {
      // 慢用戶端：立刻重連，以快照追上（netcode §9）。
      this.scheduleReconnect(0, '連線落後，重新連線（4008）');
      return;
    }
    const fatal = FATAL_CLOSE[code];
    if (fatal !== undefined) {
      this.stopped = true;
      this.setStatus(code === 1000 ? 'closed' : 'failed', fatal);
      return;
    }
    this.scheduleReconnect(undefined, `連線中斷（${String(code)}）`);
  }

  private scheduleReconnect(delayMs: number | undefined, reason: string): void {
    this.clearTimers();
    if (this.reconnects >= MAX_RECONNECTS) {
      this.stopped = true;
      this.setStatus('failed', `重連 ${String(MAX_RECONNECTS)} 次仍失敗：${reason}`);
      return;
    }
    const delay = delayMs ?? backoffDelay(this.backoffIndex++, this.o.sched.random());
    this.reconnects++;
    this.setStatus('reconnecting', reason);
    this.reconnectTimer = this.o.sched.setTimeout(() => {
      this.reconnectTimer = 0;
      this.open();
    }, delay);
  }

  private schedulePing(delay: number): void {
    if (this.pingTimer !== 0) this.o.sched.clearTimeout(this.pingTimer);
    this.pingTimer = this.o.sched.setTimeout(() => {
      this.pingTimer = 0;
      this.send(encodePing(this.o.sched.now()));
      if (this.burstLeft > 0) this.burstLeft--;
      this.schedulePing(this.burstLeft > 0 ? PING_BURST_INTERVAL_MS : PING_INTERVAL_MS);
    }, delay);
  }

  private armWatchdog(): void {
    this.watchdogTimer = this.o.sched.setTimeout(() => {
      this.watchdogTimer = 0;
      if (this.ws === null) return;
      if (this.watchdogOn && this.o.sched.now() - this.lastFrameAt > FRAME_TIMEOUT_MS) {
        this.restart('1 秒沒有收到 Frame');
        return;
      }
      this.armWatchdog();
    }, WATCHDOG_CHECK_MS);
  }

  private send(bytes: Uint8Array<ArrayBuffer>): boolean {
    const ws = this.ws;
    if (ws?.readyState !== 1) return false;
    ws.send(bytes);
    return true;
  }

  private clearTimers(): void {
    for (const h of [this.pingTimer, this.watchdogTimer, this.reconnectTimer]) {
      if (h !== 0) this.o.sched.clearTimeout(h);
    }
    this.pingTimer = 0;
    this.watchdogTimer = 0;
    this.reconnectTimer = 0;
    this.burstLeft = 0;
  }

  private setStatus(s: ConnStatus, detail: string): void {
    this.status = s;
    this.o.onStatus(s, detail);
  }
}

function detach(ws: SocketLike): void {
  ws.onopen = null;
  ws.onmessage = null;
  ws.onclose = null;
  ws.onerror = null;
}
