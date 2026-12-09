// Playwright 接線：用官方的 routeWebSocket 與 route 攔下頁面的 WebSocket 與一般請求，照網路條件延後送出（README）。
// 為什麼不用 Chromium 的網路模擬（CDP Network.emulateNetworkConditions）：實測它只延後一般請求，WebSocket 不受影響（README「查證」）。
import type { BrowserContext, Page, Route, WebSocketRoute } from '@playwright/test';
import { Pipe, type Clock } from './pipe';
import { resolveProfile, type NetProfile, type ProfileName } from './profiles';
import { Lane, mulberry32 } from './shaper';

/** WebSocket 的一則訊息（字串或二進位），原樣轉送、不解讀。 */
export type WsMessage = Parameters<WebSocketRoute['send']>[0];

/** 伺服器那一端。預設是 Playwright 的 connectToServer；netsim 自己的測試換成假的回音伺服器。 */
export interface Upstream {
  send(message: WsMessage): void;
  close(code?: number, reason?: string): void;
  onMessage(cb: (message: WsMessage) => void): void;
  onClose(cb: (code: number | undefined, reason: string | undefined) => void): void;
}
export type Connector = (ws: WebSocketRoute) => Upstream;

export interface NetsimOptions {
  /** 起始條件，預設基準。 */
  readonly profile?: ProfileName | NetProfile;
  /** 亂數種子；不給就隨機，用過的種子在 netsim.seed（失敗時印出來才能重現）。 */
  readonly seed?: number;
  /** 一般請求（HTML、JS、API）也延後，預設要。 */
  readonly http?: boolean;
  /** 替換「連到伺服器」；只給 netsim 自己的測試用。 */
  readonly connect?: Connector;
}

export interface NetsimStats {
  wsOpened: number;
  wsUp: number;
  wsDown: number;
  httpRequests: number;
  /** 因掉包而多等（重傳）的訊息數。 */
  retransmitted: number;
  cuts: number;
}

type Event =
  | { readonly kind: 'msg'; readonly data: WsMessage }
  | {
      readonly kind: 'close';
      readonly code: number | undefined;
      readonly reason: string | undefined;
    };

interface Link {
  readonly page: WebSocketRoute;
  readonly server: Upstream;
  readonly up: Pipe<Event>;
  readonly down: Pipe<Event>;
}

const realClock: Clock = {
  now: () => Date.now(),
  setTimeout: (fn, ms) => setTimeout(fn, ms),
  clearTimeout: (h) => {
    clearTimeout(h);
  },
};

const sleep = (ms: number): Promise<void> =>
  new Promise((resolve) => setTimeout(resolve, Math.max(0, ms)));

function closeOpts(
  code: number | undefined,
  reason: string | undefined,
): { code?: number; reason?: string } {
  return { ...(code === undefined ? {} : { code }), ...(reason === undefined ? {} : { reason }) };
}

/** 連線已經關掉時，Playwright 的 send／close 會丟錯；那是預期中的競態，只吞掉這一種。 */
function ignoreClosed(fn: () => void): void {
  try {
    fn();
  } catch (e: unknown) {
    if (!(e instanceof Error) || !/closed|close/i.test(e.message)) throw e;
  }
}

const connectToServer: Connector = (ws) => {
  const s = ws.connectToServer();
  return {
    send: (m) => {
      s.send(m);
    },
    close: (code, reason) => {
      void s.close(closeOpts(code, reason));
    },
    onMessage: (cb) => {
      s.onMessage(cb);
    },
    onClose: (cb) => {
      s.onClose(cb);
    },
  };
};

export class Netsim {
  readonly seed: number;
  readonly stats: NetsimStats = {
    wsOpened: 0,
    wsUp: 0,
    wsDown: 0,
    httpRequests: 0,
    retransmitted: 0,
    cuts: 0,
  };
  private profile: NetProfile;
  private readonly rand: () => number;
  private readonly links = new Set<Link>();
  private gate: { readonly promise: Promise<void>; readonly open: () => void } | null = null;
  private readonly connect: Connector;

  private constructor(opts: NetsimOptions) {
    this.profile = resolveProfile(opts.profile ?? 'baseline');
    this.seed = opts.seed ?? Math.floor(Math.random() * 2 ** 31);
    this.rand = mulberry32(this.seed);
    this.connect = opts.connect ?? connectToServer;
  }

  /**
   * 掛到一個頁面或一整個瀏覽器情境（一位玩家一個情境，各自的網路）。要在頁面開 WebSocket 之前掛上。
   * 一般請求的攔截會關掉 HTTP 快取（Playwright 的 route 本來就是這樣），測的是沒有快取的首次載入。
   */
  static async attach(target: Page | BrowserContext, opts: NetsimOptions = {}): Promise<Netsim> {
    const sim = new Netsim(opts);
    await target.routeWebSocket(
      () => true,
      (ws) => sim.onSocket(ws),
    );
    if (opts.http ?? true) {
      await target.route('**/*', (route) => sim.onRequest(route));
    }
    return sim;
  }

  /** 目前的條件。 */
  get current(): NetProfile {
    return this.profile;
  }

  /** 中途切換條件：下一則訊息起生效，已經排好的不重排。 */
  setProfile(p: ProfileName | NetProfile): void {
    this.profile = resolveProfile(p);
  }

  /** 進行中的 WebSocket 數。 */
  get openSockets(): number {
    return this.links.size;
  }

  /**
   * 斷網：進行中的連線停住（訊息扣住，不關線，像訊號消失時的 TCP）；新的連線停在「連線中」、一般請求停住，直到恢復。
   */
  startOutage(): void {
    if (this.gate !== null) return;
    let open = (): void => undefined;
    const promise = new Promise<void>((resolve) => {
      open = resolve;
    });
    this.gate = { promise, open };
    for (const l of this.links) {
      l.up.hold();
      l.down.hold();
    }
  }

  /** 恢復網路，回傳恢復的時刻（Date.now()）。 */
  endOutage(): number {
    const at = Date.now();
    const g = this.gate;
    this.gate = null;
    for (const l of this.links) {
      l.up.release();
      l.down.release();
    }
    g?.open();
    return at;
  }

  /** 斷網 ms 毫秒後恢復。 */
  async outage(ms: number): Promise<{ start: number; end: number }> {
    const start = Date.now();
    this.startOutage();
    await sleep(ms);
    return { start, end: this.endOutage() };
  }

  /** 切斷所有進行中的 WebSocket：頁面收到異常關閉（預設 1006），伺服器那端也關掉。還沒送出的訊息丟掉。 */
  cut(code = 1006): void {
    for (const l of [...this.links]) {
      l.up.clear();
      l.down.clear();
      ignoreClosed(() => {
        void l.page.close({ code });
      });
      ignoreClosed(() => {
        l.server.close();
      });
      this.links.delete(l);
      this.stats.cuts++;
    }
  }

  private async waitGate(): Promise<void> {
    while (this.gate !== null) await this.gate.promise;
  }

  private lane(): Lane {
    return new Lane(() => this.profile, this.rand);
  }

  private count(lane: Lane): void {
    if (lane.lastPenaltyMs > 0) this.stats.retransmitted++;
  }

  private async onRequest(route: Route): Promise<void> {
    await this.waitGate();
    // 一次請求＋回應 = 一個往返（假設連線重用，不另算 TCP 握手）
    const up = this.lane();
    const down = this.lane();
    const now = Date.now();
    const at = down.schedule(up.schedule(now));
    this.count(up);
    this.count(down);
    await sleep(at - now);
    await this.waitGate();
    this.stats.httpRequests++;
    try {
      await route.fallback();
    } catch (e: unknown) {
      // 頁面在等待途中關掉：請求已經沒有人要了
      if (!(e instanceof Error) || !/closed|already handled/i.test(e.message)) throw e;
    }
  }

  private async onSocket(ws: WebSocketRoute): Promise<void> {
    const up = this.lane();
    const down = this.lane();
    await this.waitGate();
    // 建立連線：TCP 握手一個往返＋WebSocket 升級一個往返；handler 還沒結束前，頁面上的 WebSocket 停在「連線中」
    const now = Date.now();
    const ready = down.schedule(up.schedule(down.schedule(up.schedule(now))));
    await sleep(ready - now);
    await this.waitGate();

    const server = this.connect(ws);
    this.stats.wsOpened++;
    const link: Link = {
      page: ws,
      server,
      up: new Pipe<Event>(up, realClock, (e) => {
        this.deliver(link, e, 'up');
      }),
      down: new Pipe<Event>(down, realClock, (e) => {
        this.deliver(link, e, 'down');
      }),
    };
    this.links.add(link);
    ws.onMessage((data) => {
      this.stats.wsUp++;
      link.up.push({ kind: 'msg', data });
      this.count(up);
    });
    server.onMessage((data) => {
      this.stats.wsDown++;
      link.down.push({ kind: 'msg', data });
      this.count(down);
    });
    // 關線也照順序：排在還沒送出的訊息後面
    ws.onClose((code, reason) => {
      link.up.push({ kind: 'close', code, reason });
    });
    server.onClose((code, reason) => {
      link.down.push({ kind: 'close', code, reason });
    });
  }

  private deliver(link: Link, e: Event, dir: 'up' | 'down'): void {
    if (!this.links.has(link)) return;
    if (e.kind === 'close') {
      this.links.delete(link);
      link.up.clear();
      link.down.clear();
      ignoreClosed(() => {
        if (dir === 'up') link.server.close(e.code, e.reason);
        else void link.page.close(closeOpts(e.code, e.reason));
      });
      return;
    }
    ignoreClosed(() => {
      if (dir === 'up') link.server.send(e.data);
      else link.page.send(e.data);
    });
  }
}
