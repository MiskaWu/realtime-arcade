// window.__MR_TEST__（netcode §12、frontend §11）：只在 VITE_TEST_HOOK=1 建置時由 main.ts 動態載入。
// 讀取型成員一律回傳深拷貝的純 JSON，Playwright 改不到狀態。
import { Rectangle } from 'pixi.js';
import { ANGLE_RANGE } from '../shared/rules';
import type { CheckpointView } from '../state/checkpoints';
import { toHex } from '../state/prf';
import { poolStats } from '../view/pool';
import type { GameView } from '../view/scene';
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
  /** gallery 上播一次演出：hit／kill／fake／warning，kind 1..5，seat 是擊殺者（預設自己）。 */
  demoFx(what: string, kind: number, seat?: number): void;
  /** 畫面上的演出現在是什麼狀態。 */
  fxStats(): FxStats;
  /** gallery 上停下畫面時鐘、以固定步長逐幀播一段演出，回傳每個區域每幀的平均相對亮度（閃光量測，art-direction §8）。 */
  fxProbe(plan: FxProbePlan): number[][];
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

/** 演出的狀態：粒子、金幣、浮動文字、座位提示各幾個，壓暗多深，警告條、滿版、震動有沒有在播。 */
export interface FxStats {
  particles: number;
  coins: number;
  floaters: number;
  badges: number;
  dim: number;
  warning: boolean;
  bossShow: boolean;
  shaking: boolean;
}

const NO_FX: FxStats = {
  particles: 0,
  coins: 0,
  floaters: 0,
  badges: 0,
  dim: 0,
  warning: false,
  bossShow: false,
  shaking: false,
};

/**
 * 閃光量測的一段：frames 幀、每幀 stepMs；events 在第幾幀播哪個 demoFx；
 * regions 是要量的區域：q0..q3 是場地的四等分（左上、右上、左下、右下），t1..t5 是該種目標本體的外框。
 */
export interface FxProbePlan {
  frames: number;
  stepMs: number;
  events: { frame: number; what: string; kind: number; seat: number }[];
  regions: string[];
}

interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

/** 讀像素的解析度：量的是區域平均，半解析度夠用、每幀快四倍。 */
const PROBE_RES = 0.5;

/** sRGB 0..255 換成線性亮度（WCAG 2 的相對亮度公式）。 */
const LINEAR = Array.from({ length: 256 }, (_, i) => {
  const c = i / 255;
  return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
});

function regionRect(view: GameView, name: string): Rect {
  if (name.startsWith('t')) {
    const r = view.targetRect(Number(name.slice(1)));
    if (r === null) throw new Error(`gallery 沒有這種目標：${name}`);
    return r;
  }
  const f = view.fieldRect();
  const q = Number(name.slice(1));
  const w = f.w / 2;
  const h = f.h / 2;
  return { x: f.x + (q % 2) * w, y: f.y + Math.floor(q / 2) * h, w, h };
}

function meanLuma(px: Uint8ClampedArray, width: number, r: Rect): number {
  const x0 = Math.max(0, Math.floor(r.x * PROBE_RES));
  const y0 = Math.max(0, Math.floor(r.y * PROBE_RES));
  const x1 = Math.min(width, Math.ceil((r.x + r.w) * PROBE_RES));
  const y1 = Math.min(px.length / 4 / width, Math.ceil((r.y + r.h) * PROBE_RES));
  let sum = 0;
  let n = 0;
  for (let y = y0; y < y1; y++) {
    for (let x = x0; x < x1; x++) {
      const i = (y * width + x) * 4;
      sum +=
        0.2126 * (LINEAR[px[i] ?? 0] ?? 0) +
        0.7152 * (LINEAR[px[i + 1] ?? 0] ?? 0) +
        0.0722 * (LINEAR[px[i + 2] ?? 0] ?? 0);
      n++;
    }
  }
  return n === 0 ? 0 : sum / n;
}

/**
 * 停下畫面時鐘，以固定步長逐幀播 plan，每幀讀一次畫面；量完把時鐘接回去。
 * 讀像素時 extract 自己以 PROBE_RES 把舞台畫一次，不另外畫到畫布上：全解析度那一次量測用不到，
 * 軟體繪圖（CI）下它占掉大半時間，840 幀超過測試的等待上限（lessons L-918）。
 */
function probe(game: Game, plan: FxProbePlan): number[][] {
  const view = game.view;
  if (view === null) return [];
  const app = view.app;
  app.ticker.stop();
  try {
    const rects = plan.regions.map((r) => regionRect(view, r));
    const out = rects.map((): number[] => []);
    const frame = new Rectangle(0, 0, app.screen.width, app.screen.height);
    let now = game.now();
    for (let f = 0; f < plan.frames; f++) {
      for (const e of plan.events) if (e.frame === f) game.demoFx(e.what, e.kind, e.seat);
      now += plan.stepMs;
      view.idle(plan.stepMs, now);
      const { pixels, width } = app.renderer.extract.pixels({
        target: app.stage,
        frame,
        resolution: PROBE_RES,
      });
      rects.forEach((r, i) => out[i]?.push(meanLuma(pixels, width, r)));
    }
    return out;
  } finally {
    app.ticker.start();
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
    demoFx: (what, kind, seat) => {
      game.demoFx(what, kind, seat);
    },
    fxStats: () => json(game.view?.fxStats() ?? NO_FX),
    fxProbe: (plan) => json(probe(game, plan)),
    useLowRes: () => {
      game.useLowResAssets();
    },
    plateRects: () => json(game.view?.plateRects() ?? []),
  };
  Object.defineProperty(window, '__MR_TEST__', { value: Object.freeze(hook), configurable: true });
}
