// 組裝：狀態、連線、畫面。事件一律走 reduce → viewOf → render。
import '../ui/style.css';
import { guestLogin } from '../net/api';
import { Session } from '../net/session';
import type { GameEvent, GameState } from '../state/game';
import { initialState, outgoingBets, reduce } from '../state/game';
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
    }
  };

  const ui = new TableUi(root, onIntent);
  window.setInterval(() => {
    dispatch({ type: 'tick', now: now() });
  }, TICK_MS);
  session.start();
}

const root = document.getElementById('app');
if (root !== null) boot(root);
