// 入口：建立 DOM 骨架、場景與 Game；測試建置才載入 test hook（正式建置整段被 tree-shake）。
import '../ui/styles.css';
import type { Scheduler } from '../net/connection';
import { realClock } from './clock';
import { Game } from './game';
import { log } from './log';
import { ErrorReporter } from './report';

const BUILD = import.meta.env.VITE_BUILD_ID ?? 'dev';

async function main(): Promise<void> {
  const app = document.getElementById('app');
  if (app === null) throw new Error('找不到 #app');
  const stage = document.createElement('div');
  stage.id = 'stage';
  const overlay = document.createElement('div');
  overlay.id = 'overlay';
  const rotate = document.createElement('div');
  rotate.className = 'rotate-hint';
  rotate.textContent = '請把手機轉成橫向';
  app.append(stage, overlay, rotate);
  // 直式手機：請轉橫向，並暫停輸入（frontend §10）。看得到提示和暫停輸入是同一件事，條件只寫在這裡。
  const portrait = window.matchMedia('(orientation: portrait) and (max-width: 900px)');
  rotate.hidden = !portrait.matches;

  const sched: Scheduler = {
    now: () => realClock.now(),
    setTimeout: (fn, ms) => window.setTimeout(fn, ms),
    clearTimeout: (h) => {
      window.clearTimeout(h);
    },
    random: () => Math.random(),
  };
  const testBuild = import.meta.env.VITE_TEST_HOOK === '1';
  const game = new Game(overlay, {
    clock: realClock,
    fetchFn: (input, init) => fetch(input, init),
    // 頁面所在的目錄：在 /memory-rush/ 底下時就是 https://<網域>/memory-rush/（protocol.md §4「網址的基準」）
    serviceRoot: document.baseURI,
    socketFactory: (url) => new WebSocket(url),
    sched,
    build: BUILD,
    reducedMotion: window.matchMedia('(prefers-reduced-motion: reduce)').matches,
    showDebug: import.meta.env.DEV || testBuild,
    recordHashes: testBuild,
  });
  game.setInputPaused(portrait.matches);
  portrait.addEventListener('change', () => {
    rotate.hidden = !portrait.matches;
    game.setInputPaused(portrait.matches);
  });
  const reporter = new ErrorReporter(
    BUILD,
    () => ({ tick: game.mirror.state.tick, seat: game.seat }),
    () => realClock.now(),
  );
  reporter.install(window, null);
  await game.init(stage, Math.min(window.devicePixelRatio || 1, 2));
  reporter.install(window, game.view?.app.canvas ?? null);

  if (import.meta.env.VITE_TEST_HOOK === '1') {
    const { installTestHook } = await import('./test-hook');
    installTestHook(game, reporter);
    if (new URLSearchParams(location.search).get('gallery') === '1') game.showGallery();
  }
  document.body.dataset['ready'] = '1';
}

main().catch((e: unknown) => {
  log.error('啟動失敗', e);
});
