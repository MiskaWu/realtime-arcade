// window.__BACCARAT_TEST__：只在 VITE_TEST_HOOK=1 的測試建置由 main.ts 動態載入；正式建置的條件是常數 false，整段不打包
// （scripts/check-dist.sh 擋）。只讀，不改狀態。
import type { GameState } from '../state/game';
import { msToCutoff } from '../state/game';

export interface BaccaratTestHook {
  /** 距離介面截止還有幾 ms（table.md §6：本機時間 closes_at − θ − lead），≤ 0 是已截止。和按確認時的判斷同一個算法。 */
  cutoffInMs(): number;
}

declare global {
  interface Window {
    __BACCARAT_TEST__?: BaccaratTestHook;
  }
}

export function installTestHook(state: () => GameState, now: () => number): void {
  const hook: BaccaratTestHook = { cutoffInMs: () => msToCutoff(state(), now()) };
  Object.defineProperty(window, '__BACCARAT_TEST__', {
    value: Object.freeze(hook),
    configurable: true,
  });
}
