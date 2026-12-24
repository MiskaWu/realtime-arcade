// 規則數值：games/memory-rush/docs/spec/game-rules.md 的前端鏡像（Go 端是 games/memory-rush/internal/sim/rules/rules.go）。
// 規格是唯一來源；這裡只是引用，rules.test.ts 會解析 rules.go 逐項比對，兩邊不一致就失敗。

/** game-rules §13 */
export const RULES_VERSION = 1;
/** protocol.md §2 */
export const PROTOCOL_VERSION = 1;

// §2 時間與一局流程
export const TICK_MS = 50;
export const ROUND_TICKS = 1800;
export const BOSS_TICK = 1200;
export const COUNTDOWN_TICKS = 60;
export const SNAPSHOT_INTERVAL = 20;

// §4、§10 座位與帳本
export const SEATS = 4;
export const STARTING_CHIPS = 1000;
export const TOTAL_CHIPS = SEATS * STARTING_CHIPS;

// §3 座標與定點
export const FP = 256;
export const FIELD_W_PX = 1600;
export const FIELD_H_PX = 900;
export const FIELD_W = FIELD_W_PX * FP;
export const FIELD_H = FIELD_H_PX * FP;
export const ANGLE_UNITS = 4096;
export const TRIG_SCALE = 16384;

// §4 子彈
export const BULLET_SPEED = 45 * FP;
export const BULLET_LIFETIME = 160;
export const BULLET_HIT_PAD_PX = 6;
export const FIRE_COOLDOWN = 4;
export const BETS: readonly number[] = [1, 2, 5];

// §5 路徑與生成
export const PATH_SEGMENTS = 32;
export const NORMAL_PATHS = 24;
export const BOSS_PATHS = 4;
export const TOTAL_PATHS = NORMAL_PATHS + BOSS_PATHS;
export const WAVE_INTERVAL = 10;
export const MAX_MEMBER_OFFSET = 24;
export const BOSS_TICKS: readonly number[] = [1200, 1400, 1600];

// §7 翻新貨
export const REFURB_FAKE_PPM = 200_000;

/** 目標種類；數值與 proto TargetKind 相同，索引 = kind − 1。 */
export const Kind = {
  MemoryCard: 1,
  MemoryModule: 2,
  SSD: 3,
  Refurb: 4,
  GPUBoss: 5,
} as const;
export type Kind = (typeof Kind)[keyof typeof Kind];
export const NUM_KINDS = 5;

/** §5 表格的一列。 */
export interface KindSpec {
  readonly name: string;
  readonly short: string;
  readonly multiplier: number;
  readonly killPPM: number;
  readonly radiusPx: number;
  readonly pathTicks: number;
  readonly weight: number;
  readonly minCount: number;
  readonly maxCount: number;
  readonly interval: number;
}

/** 以 kind − 1 為索引。 */
export const KINDS: readonly KindSpec[] = [
  {
    name: '記憶卡',
    short: '卡',
    multiplier: 2,
    killPPM: 480_000,
    radiusPx: 22,
    pathTicks: 280,
    weight: 40,
    minCount: 3,
    maxCount: 5,
    interval: 6,
  },
  {
    name: '記憶體',
    short: '憶',
    multiplier: 5,
    killPPM: 192_000,
    radiusPx: 30,
    pathTicks: 240,
    weight: 30,
    minCount: 1,
    maxCount: 2,
    interval: 12,
  },
  {
    name: 'SSD',
    short: 'SSD',
    multiplier: 10,
    killPPM: 96_000,
    radiusPx: 26,
    pathTicks: 120,
    weight: 18,
    minCount: 1,
    maxCount: 1,
    interval: 0,
  },
  {
    name: '翻新貨',
    short: '翻',
    multiplier: 30,
    killPPM: 40_000,
    radiusPx: 28,
    pathTicks: 200,
    weight: 12,
    minCount: 1,
    maxCount: 1,
    interval: 0,
  },
  {
    name: '顯示卡',
    short: '顯',
    multiplier: 100,
    killPPM: 9_600,
    radiusPx: 70,
    pathTicks: 400,
    weight: 0,
    minCount: 1,
    maxCount: 1,
    interval: 0,
  },
];

/** kind（1..5）對應的規格；超出範圍時丟錯，呼叫端應先以 isKind 檢查。 */
export function kindSpec(kind: number): KindSpec {
  const spec = KINDS[kind - 1];
  if (spec === undefined) throw new RangeError(`未知的目標種類 ${String(kind)}`);
  return spec;
}

export function isKind(v: number): v is Kind {
  return Number.isInteger(v) && v >= 1 && v <= NUM_KINDS;
}

/** §4 砲口位置（像素），以座位為索引。 */
export const MUZZLE_PX: readonly (readonly [number, number])[] = [
  [400, 870],
  [1200, 870],
  [400, 30],
  [1200, 30],
];

/** §4 合法角度範圍（含兩端），以座位為索引。 */
export const ANGLE_RANGE: readonly (readonly [number, number])[] = [
  [2162, 3982],
  [2162, 3982],
  [114, 1934],
  [114, 1934],
];

// §6 PRF 串流
export const Stream = {
  Spawn: 1,
  Fake: 2,
  Roll: 3,
  MarketNoise: 4,
  MarketEvent: 5,
  Boss: 6,
} as const;

// §8 行情
export const MARKET_BASE = 100_000_000;
export const MARKET_RAMP_TICKS = 40;
export const PRICE_MIN = 2000;
export const PRICE_MAX = 80000;
export const PRICE_ONE = 10000;
export const MARKET_MIN_EVENTS = 3;
export const MARKET_EVENT_SPAN = 3;
export const EVENT_START_MIN = 200;
export const EVENT_START_SPAN = 1400;
export const EVENT_CUT_PPM = 600_000;
export const CUT_MAGNITUDE_MIN = 3000;
export const CUT_MAGNITUDE_SPAN = 5001;
export const CXL_MAGNITUDE_MIN = 2000;
export const CXL_MAGNITUDE_SPAN = 2001;
/** 以 kind − 1 為索引（ppm／tick）。 */
export const MARKET_DRIFT: readonly number[] = [150, 320, 260, 80, 380];
export const MARKET_AMP: readonly number[] = [1000, 1500, 2000, 4000, 1200];

/** 房間階段；數值與 proto RoomPhase 相同。 */
export const Phase = {
  Unspecified: 0,
  Waiting: 1,
  Countdown: 2,
  Playing: 3,
  Boss: 4,
  Settling: 5,
  Closed: 6,
} as const;
export type Phase = (typeof Phase)[keyof typeof Phase];

export function isPlayingPhase(p: number): boolean {
  return p === Phase.Playing || p === Phase.Boss;
}

/** 開火被拒原因；數值與 proto RejectReason 相同。 */
export const RejectReason = {
  Unspecified: 0,
  RateLimited: 1,
  InsufficientChips: 2,
  InvalidBet: 3,
  InvalidAngle: 4,
  NotPlaying: 5,
  StaleSeq: 6,
} as const;
export type RejectReason = (typeof RejectReason)[keyof typeof RejectReason];

/** 行情事件種類；數值與 proto NewsKind 相同。 */
export const NewsKind = {
  Unspecified: 0,
  ProductionCut: 1,
  OrderCancel: 2,
} as const;
export type NewsKind = (typeof NewsKind)[keyof typeof NewsKind];

/** 應用層錯誤碼；數值與 proto ErrorCode 相同（protocol.md §6）。 */
export const ErrorCode = {
  Unspecified: 0,
  Unauthenticated: 1,
  InvalidArgument: 2,
  UnsupportedVersion: 3,
  RoomNotFound: 4,
  RoomFull: 5,
  RateLimited: 6,
  ServerBusy: 7,
  SlowConsumer: 8,
  Replaced: 9,
  ShuttingDown: 10,
  NotFound: 11,
  Internal: 12,
} as const;
export type ErrorCode = (typeof ErrorCode)[keyof typeof ErrorCode];
