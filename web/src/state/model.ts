// 權威鏡像的資料形狀：與 Go sim.State 的公開欄位一一對應（netcode §7 的雜湊輸入）。
// 連線狀態與顯示名稱不屬於模擬狀態，放在 SeatState 但不進雜湊。
import { NUM_KINDS, Phase, SEATS, STARTING_CHIPS } from '../shared/rules';

export interface SeatState {
  chips: number;
  wagered: number;
  paidOut: number;
  /** 庫存單位，索引 = kind − 1，長度 5。 */
  inventory: number[];
  lastClientSeq: number;
  nextFireTick: number;
  isBot: boolean;
  // 以下不進雜湊
  connected: boolean;
  displayName: string;
}

export interface TargetState {
  id: number;
  kind: number;
  pathId: number;
  spawnTick: number;
}

export interface BulletState {
  id: number;
  seat: number;
  bet: number;
  angle: number;
  fireTick: number;
  clientSeq: number;
}

export interface MirrorState {
  tick: number;
  phase: number;
  seats: SeatState[];
  /** 依 id 遞增。 */
  targets: TargetState[];
  /** 依 id 遞增。 */
  bullets: BulletState[];
  /** 索引 = kind − 1。 */
  prices: number[];
  nextTargetId: number;
  nextBulletId: number;
}

export function newSeat(): SeatState {
  const inventory: number[] = [];
  for (let k = 0; k < NUM_KINDS; k++) inventory.push(0);
  return {
    chips: STARTING_CHIPS,
    wagered: 0,
    paidOut: 0,
    inventory,
    lastClientSeq: 0,
    nextFireTick: 0,
    isBot: false,
    connected: false,
    displayName: '',
  };
}

export function newMirrorState(): MirrorState {
  const seats: SeatState[] = [];
  for (let i = 0; i < SEATS; i++) seats.push(newSeat());
  const prices: number[] = [];
  for (let k = 0; k < NUM_KINDS; k++) prices.push(10000);
  return {
    tick: 0,
    phase: Phase.Unspecified,
    seats,
    targets: [],
    bullets: [],
    prices,
    nextTargetId: 1,
    nextBulletId: 1,
  };
}

/** 飛行中子彈押注總和（帳本的 escrow）。 */
export function escrowOf(s: MirrorState): number {
  let sum = 0;
  for (const b of s.bullets) sum += b.bet;
  return sum;
}
