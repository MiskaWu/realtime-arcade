// window.__MR_TEST__（netcode §12、frontend §11）：只在 VITE_TEST_HOOK=1 建置時由 main.ts 動態載入。
// 讀取型成員一律回傳深拷貝的純 JSON，Playwright 改不到狀態。
import { ANGLE_RANGE } from '../shared/rules';
import type { CheckpointView } from '../state/checkpoints';
import { toHex } from '../state/prf';
import { poolStats } from '../view/pool';
import type { Game } from './game';
import type { ErrorReporter } from './report';

function json<T>(v: T): T {
  return JSON.parse(JSON.stringify(v)) as T;
}

export interface MrTestHook {
  tick(): number;
  stateHash(): string;
  hashAt(tick: number): string | null;
  publicState(): unknown;
  desyncCount(): number;
  clock(): { offsetMs: number; rttMs: number; renderDelayTicks: number };
  fire(angle: number, bet: number): number;
  result(): unknown;
  roomId(): string;
  seat(): number;
  phase(): number;
  renderTick(): number;
  spendableChips(): number;
  predictions(): {
    clientSeq: number;
    bet: number;
    status: string;
    bulletId: number;
    reason: number;
    pressedAt: number;
  }[];
  fireUnchecked(angle: number, bet: number): number;
  /** 排過幾次重連（含沒接上的那幾次）。 */
  reconnectCount(): number;
  /** 成功接回幾次：重連後收到第一份快照才算，一次斷線重試幾次都只算一次。 */
  resumeCount(): number;
  /** 整局每個快照點的帳與斷線區間（lessons L-902）；一局結束後讀一次，用 auditCheckpoints 對帳。 */
  checkpoints(): CheckpointView;
  /** 扳機靜下來了：沒有按著，也沒有記住要補開的那一發。 */
  triggerIdle(): boolean;
  dropConnection(): void;
  connStatus(): string;
  aimRange(): [number, number];
  aimAngle(): number;
  verify(): { key: string; ok: boolean; summary: string }[];
  errorCount(): number;
  /** 物件池成長總次數（pool_grow_total，frontend §6）。 */
  poolGrowTotal(): number;
  /** gallery 上播一次打擊回饋：hit／kill／fake／jackpot，kind 1..5。 */
  demoFx(what: string, kind: number): void;
  /** 換成 @0.5x 圖集（和低階裝置判定後一樣）。 */
  useLowRes(): void;
  /** 各座位名牌在螢幕上的外框（CSS px）：畫布內容 uicheck 量不到，回大廳膠囊的讓位靠它檢查。 */
  plateRects(): { seat: number; x: number; y: number; w: number; h: number }[];
}

declare global {
  interface Window {
    __MR_TEST__?: MrTestHook;
  }
}

export function installTestHook(game: Game, reporter: ErrorReporter): void {
  const hook: MrTestHook = {
    tick: () => game.mirror.state.tick,
    stateHash: () => game.mirror.hash(),
    hashAt: (t) => game.hashes.at(t),
    publicState: () => json(game.mirror.state),
    desyncCount: () => game.mirror.desyncCount,
    clock: () => ({
      offsetMs: game.clockSync.offsetMs,
      rttMs: game.clockSync.rttMs,
      renderDelayTicks: game.delay.value(game.now()),
    }),
    fire: (angle, bet) => game.requestFire(angle, bet, false),
    result: () => {
      const r = game.result;
      return r === null ? null : json({ ...r, seed: toHex(r.seed) });
    },
    roomId: () => game.roomId,
    seat: () => game.seat,
    phase: () => game.mirror.state.phase,
    renderTick: () => game.renderTick,
    spendableChips: () => game.spendableChips(),
    predictions: () => json(game.predictor.history),
    fireUnchecked: (angle, bet) => game.requestFire(angle, bet, true),
    reconnectCount: () => game.connection()?.reconnectCount ?? 0,
    resumeCount: () => game.connection()?.resumeCount ?? 0,
    checkpoints: () => json(game.checkpoints.view()),
    triggerIdle: () => game.triggerIdle,
    dropConnection: () => {
      game.connection()?.reconnectNow('測試：主動斷線');
    },
    connStatus: () => game.connStatus,
    aimRange: () => {
      const r = ANGLE_RANGE[game.seat] ?? [0, 0];
      return [r[0], r[1]];
    },
    aimAngle: () => game.aimAngle,
    verify: () => json(game.lastVerify.map((i) => ({ key: i.key, ok: i.ok, summary: i.summary }))),
    errorCount: () => reporter.count,
    poolGrowTotal: () => poolStats.growTotal,
    demoFx: (what, kind) => {
      game.demoFx(what, kind);
    },
    useLowRes: () => {
      game.useLowResAssets();
    },
    plateRects: () => json(game.view?.plateRects() ?? []),
  };
  Object.defineProperty(window, '__MR_TEST__', { value: Object.freeze(hook), configurable: true });
}
