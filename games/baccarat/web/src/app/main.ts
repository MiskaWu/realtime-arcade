// 組裝：狀態、連線、畫面。事件一律走 reduce → viewOf → render。
import '../ui/style.css';
import { guestLogin } from '../net/api';
import { Session } from '../net/session';
import type { GameEvent, GameState } from '../state/game';
import { initialState, outgoingBets, reduce } from '../state/game';
import { selectedRecord } from '../state/panel';
import { verifyRound } from '../state/verify';
import { viewOf } from '../state/view';
import type { Intent } from '../ui/table';
import { TableUi } from '../ui/table';
import { browserTokenStore } from './store';

const TICK_MS = 100;

const now = (): number => performance.now();

/** 一注的編號：128 位元亂數，32 個十六進位字元。 */
function randomId(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

function boot(root: HTMLElement): void {
  let state: GameState = initialState;

  const dispatch = (ev: GameEvent): void => {
    state = reduce(state, ev);
    ui.render(viewOf(state, now()));
  };

  const session = new Session({
    serviceRoot: document.baseURI,
    clientBuild: import.meta.env.VITE_BUILD_ID ?? 'dev',
    socket: (url) => new WebSocket(url),
    login: () => guestLogin((input, init) => fetch(input, init), document.baseURI),
    store: browserTokenStore(),
    sched: {
      now,
      unixNow: () => Date.now() / 1_000,
      setTimeout: (fn, ms) => window.setTimeout(fn, ms),
      clearTimeout: (handle) => {
        window.clearTimeout(handle);
      },
    },
    onMessage: (msg) => {
      dispatch({ type: 'msg', msg, now: now() });
    },
    onStatus: (conn, note) => {
      dispatch({ type: 'conn', conn, note, now: now() });
    },
  });

  const confirm = (): void => {
    const at = now();
    const ids = { P: randomId(), B: randomId(), T: randomId() };
    const bets = outgoingBets(state, ids, at);
    dispatch({ type: 'confirm', ids, now: at });
    for (const bet of bets) {
      if (!session.placeBet(bet)) dispatch({ type: 'unsent', betId: bet.id, now: now() });
    }
  };

  /** 驗算打開的那一局：先標成驗算中，算完把結果連同當時的紀錄送回去（紀錄之後變了，結果就不算數）。 */
  const verify = async (): Promise<void> => {
    const record = selectedRecord(state);
    if (record === null) return;
    dispatch({ type: 'panel', ev: { type: 'run', record } });
    try {
      const report = await verifyRound(record);
      dispatch({ type: 'panel', ev: { type: 'done', record, report } });
    } catch {
      // 不是 https（或 localhost）開的頁面沒有 Web Crypto：crypto.subtle 是 undefined。
      const why = window.isSecureContext ? 'error' : 'no-crypto';
      dispatch({ type: 'panel', ev: { type: 'failed', record, why } });
    }
  };

  const onIntent = (i: Intent): void => {
    switch (i.type) {
      case 'place':
        dispatch({ type: 'place', area: i.area, now: now() });
        break;
      case 'chip':
        dispatch({ type: 'chip', value: i.value });
        break;
      case 'clear':
        dispatch({ type: 'clear' });
        break;
      case 'again':
        dispatch({ type: 'again', now: now() });
        break;
      case 'confirm':
        confirm();
        break;
      case 'refill':
        session.renew();
        break;
      case 'resume':
        session.start();
        break;
      case 'reload':
        window.location.reload();
        break;
      case 'panel':
        dispatch({ type: 'panel', ev: i.ask });
        break;
      case 'verify':
        void verify();
        break;
      case 'skip':
        dispatch({ type: 'skip', now: now() });
        break;
      case 'squeeze':
        dispatch({ type: 'squeeze', act: i.act, now: now() });
        break;
    }
  };

  const ui = new TableUi(root, onIntent);
  if (import.meta.env.VITE_TEST_HOOK === '1') {
    void import('./test-hook').then(({ installTestHook }) => {
      installTestHook(() => state, now);
    });
  }
  window.setInterval(() => {
    dispatch({ type: 'tick', now: now() });
  }, TICK_MS);
  session.start();
}

const root = document.getElementById('app');
if (root !== null) boot(root);
