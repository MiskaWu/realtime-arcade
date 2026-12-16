// 入口：登入、連線、狀態機與畫面接在一起。
import '../ui/styles.css';
import { Connection } from '../net/connection';
import type { FatalReason, Scheduler, SocketLike } from '../net/connection';
import { LoginFailed, guestLogin, wsUrl } from '../net/login';
import { meterOf } from '../shared/meter';
import { pickTitle } from '../shared/title';
import { LOBBY_HREF } from '../ui/lobby';
import { INITIAL, inflightChange, resume, step } from '../state/game';
import type { HistoryEntry } from '../shared/domain';
import type { Effect, Event, Fresh, State } from '../state/game';
import { reseedEvent } from '../ui/historyCopy';
import { View } from '../ui/view';
import { testClientSeed } from './testSeed';
import type { HistoryData } from '../ui/history';
import {
  clearLogin,
  loadFlagged,
  loadInflight,
  loadLogin,
  loadMeter,
  loadPresented,
  loadSeedRecord,
  loadSent,
  saveFlagged,
  saveInflight,
  saveLogin,
  saveMeter,
  savePresented,
  saveSeedRecord,
  saveSent,
} from './storage';

/** 頁面所在的目錄：部署在 /slots/ 底下時就是 https://<網域>/slots/。 */
const root = document.baseURI;
/** 這一頁玩的款式：網址的 ?title=<id>。 */
const title = pickTitle(location.search);
const LOGIN_RETRY_MS = 3000;
/** 紀錄頁一次讀幾局（game-rules §16 的上限）；送出後等多久還沒有回應就顯示讀不到。 */
const HISTORY_LIMIT = 50;
const HISTORY_WAIT_MS = 8000;

/** 純積分聲明的文字只寫在 index.html；拿不到就不啟動，不讓畫面少了聲明。 */
function pointsOnlyNotice(): string {
  const t = document.getElementById('points-only');
  const text = t instanceof HTMLTemplateElement ? t.content.textContent.trim() : '';
  if (text === '') throw new Error('index.html 沒有 #points-only');
  return text;
}

const sched: Scheduler = {
  now: () => performance.now(),
  setTimeout: (fn, ms) => window.setTimeout(fn, ms),
  clearTimeout: (h) => {
    window.clearTimeout(h);
  },
};

function hex(bytes: number): string {
  const b = crypto.getRandomValues(new Uint8Array(bytes));
  return Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');
}

// 測試建置才讀網址的固定玩家種子（L4）；正式建置的條件是常數 false，testSeed 不會打包進去。
const pinned = import.meta.env.VITE_TEST_HOOK === '1' ? testClientSeed(location.search) : null;

const fresh: Fresh = {
  clientSeed: () => pinned ?? hex(16),
  // UUID v4。不用 crypto.randomUUID：它在沒有 https 的區網網址上不存在。
  roundId: () => {
    const h = hex(16);
    const variant = ((parseInt(h.charAt(16), 16) & 0x3) | 0x8).toString(16);
    return `${h.slice(0, 8)}-${h.slice(8, 12)}-4${h.slice(13, 16)}-${variant}${h.slice(17, 20)}-${h.slice(20)}`;
  },
};

class App {
  /** 收集條的參數跟著款式，整頁不變（§9.4 的當場核對用）。 */
  private state: State = { ...INITIAL, meterRule: meterOf(title) };
  private token = '';
  private timer = 0;
  private relogin = true;
  private histTimer = 0;
  private readonly conn: Connection;
  private readonly view: View;

  constructor(el: HTMLElement) {
    this.view = new View(
      el,
      title,
      {
        spin: () => {
          this.dispatch({ type: 'spin' });
        },
        bet: (lineBet) => {
          this.dispatch({ type: 'bet', lineBet });
        },
        landed: () => {
          this.dispatch({ type: 'landed' });
        },
        reload: () => {
          location.reload();
        },
        lobby: () => {
          location.assign(LOBBY_HREF);
        },
        restart: () => {
          clearLogin();
          location.reload();
        },
        reconnect: () => {
          this.nudge();
        },
        history: () => {
          this.loadHistory();
        },
        reseed: (custom) => {
          this.dispatch(reseedEvent(custom));
        },
      },
      pointsOnlyNotice(),
    );
    const url = wsUrl(root);
    this.conn = new Connection({
      title,
      factory: (): SocketLike => new WebSocket(url),
      sched,
      hello: () => ({ type: 'hello', token: this.token, presented: this.state.presented }),
      onMessage: (m) => {
        // 紀錄頁的回應不經過局的狀態機（game-rules §2.1 事件清單）。
        if (m.type === 'historyPage') this.historyPage(m.entries);
        else this.dispatch(m);
      },
      onDown: () => {
        this.dispatch({ type: 'down' });
      },
      onFatal: (r) => {
        this.fatal(r);
      },
      onLink: (l) => {
        this.dispatch({ type: 'link', status: l });
      },
    });
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') this.nudge();
    });
    window.addEventListener('online', () => {
      this.nudge();
    });
    this.view.render(this.state);
  }

  async start(): Promise<void> {
    this.token = await this.login();
    // 登入之後才讀：換了訪客，上一個訪客的紀錄與待決的局已經清掉。
    this.state = {
      ...this.state,
      record: loadSeedRecord(title.id),
      sent: loadSent(),
      flagged: loadFlagged(title.id),
      presented: loadPresented(title.id),
      meterSeen: loadMeter(title.id),
    };
    // 重新整理前送出的局（§2.2 第 2、3 步）：Welcome 帶回就核對後呈現，沒有就以同一局號重送。
    const p = this.state.request === null ? loadInflight(title.id) : null;
    if (p !== null) this.state = resume(this.state, p);
    this.view.render(this.state);
    this.conn.connect();
  }

  private async login(): Promise<string> {
    const saved = loadLogin(Date.now() / 1000);
    if (saved !== null) return saved.token;
    for (;;) {
      try {
        const l = await guestLogin(root);
        saveLogin(l);
        if (this.state.loginError !== '') this.dispatch({ type: 'loginError', reason: '' });
        return l.token;
      } catch (e) {
        // 沒網路、登入太頻繁或伺服器的問題：訊息列說原因，過一下自己再試（#85 U2）。
        this.dispatch({
          type: 'loginError',
          reason: e instanceof LoginFailed ? e.reason : 'server',
        });
        await new Promise((r) => setTimeout(r, LOGIN_RETRY_MS));
      }
    }
  }

  /** 讀紀錄頁：沒連上就直接說讀不到，玩家連上後按重新載入。 */
  private loadHistory(): void {
    sched.clearTimeout(this.histTimer);
    if (this.state.link !== 'ok') {
      this.showHistory({ status: 'error', entries: [], limit: HISTORY_LIMIT });
      return;
    }
    this.showHistory({ status: 'loading', entries: [], limit: HISTORY_LIMIT });
    this.conn.send({ type: 'history', limit: HISTORY_LIMIT });
    this.histTimer = sched.setTimeout(() => {
      this.showHistory({ status: 'error', entries: [], limit: HISTORY_LIMIT });
    }, HISTORY_WAIT_MS);
  }

  private historyPage(entries: readonly HistoryEntry[]): void {
    sched.clearTimeout(this.histTimer);
    this.showHistory({ status: 'ready', entries, limit: HISTORY_LIMIT });
  }

  private showHistory(d: HistoryData): void {
    this.view.renderHistory(d);
  }

  /** 切回這一頁、網路恢復、按重新連線：沒接上就馬上試一次。離線時先回到重連中，畫面才不會停在「已離線」。 */
  private nudge(): void {
    if (this.token === '' || this.state.phase === 'halted') return;
    if (this.state.link === 'offline') this.dispatch({ type: 'down' });
    this.conn.nudge();
  }

  /** 伺服器不認得憑證（過期、換了密鑰）：重新登入一次；其他情況停下來等玩家重新整理。 */
  private fatal(r: FatalReason): void {
    if (r !== 'unauthenticated') {
      this.dispatch({ type: 'halt', reason: r });
      return;
    }
    clearLogin();
    if (!this.relogin || this.state.seed !== null) {
      this.dispatch({ type: 'halt', reason: 'reset' });
      return;
    }
    this.relogin = false;
    this.dispatch({ type: 'down' });
    void this.start();
  }

  private dispatch(e: Event): void {
    const before = this.state;
    const next = step(before, e, fresh);
    this.state = next.state;
    // 存的東西跟著狀態走，而且在送出這一步的訊息之前（§2.3 第 2 點：先寫紀錄再送 ActivateSeed）。
    if (this.state.record !== before.record) saveSeedRecord(title.id, this.state.record);
    if (this.state.sent !== before.sent) saveSent(this.state.sent);
    if (this.state.flagged !== before.flagged) saveFlagged(title.id, this.state.flagged);
    if (this.state.presented !== before.presented) savePresented(title.id, this.state.presented);
    // 最後看到的收集條：Welcome 帶來的與停輪換成的局後（§9.4）
    if (this.state.meter !== before.meter && this.state.meter !== null)
      saveMeter(title.id, this.state.meter);
    const p = inflightChange(before, this.state);
    if (p !== undefined) saveInflight(title.id, p);
    if (this.state.request === null) sched.clearTimeout(this.timer);
    for (const f of next.effects) this.run(f);
    if (this.state.phase === 'halted' && before.phase !== 'halted') this.conn.stop();
    if (this.state !== before) this.view.render(this.state);
  }

  private run(f: Effect): void {
    switch (f.type) {
      case 'send':
        this.conn.send(f.msg);
        return;
      case 'timeoutIn':
        sched.clearTimeout(this.timer);
        this.timer = sched.setTimeout(() => {
          this.dispatch({ type: 'timeout' });
        }, f.ms);
        return;
      case 'reconnect':
        this.conn.connect();
        return;
    }
  }
}

const el = document.getElementById('app');
if (el === null) throw new Error('找不到 #app');
document.title = title.name;
el.dataset['title'] = title.id; // 主題（ui/themes/<id>.css）照這個切換
void new App(el).start();
