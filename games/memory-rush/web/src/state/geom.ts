// game-rules §3–§5 的純函式幾何：子彈位置（鏡射摺疊）、目標路徑。
// 整數版與 Go（games/memory-rush/internal/sim/geom）逐位元相同，以 games/memory-rush/shared/testdata 的向量測試；
// 浮點版給顯示層代入小數 tick（netcode §5），寫進呼叫端提供的 out，不配置記憶體。
import { COS_Q14, PATH_XY, SIN_Q14, WAYPOINTS } from '../shared/data';
import {
  ANGLE_RANGE,
  ANGLE_UNITS,
  BULLET_SPEED,
  FIELD_H,
  FIELD_W,
  FP,
  MUZZLE_PX,
  PATH_SEGMENTS,
  TRIG_SCALE,
  kindSpec,
} from '../shared/rules';

/** 可重複使用的二維點。 */
export interface Vec {
  x: number;
  y: number;
}

/** 鏡射摺疊：m = u mod 2L（歐幾里得餘數）；m ≤ L ? m : 2L − m。浮點輸入同樣適用。 */
export function fold(u: number, l: number): number {
  const twoL = 2 * l;
  let m = u % twoL;
  if (m < 0) m += twoL;
  return m <= l ? m : twoL - m;
}

function trigAt(table: Int32Array, angle: number): number {
  return table[angle % ANGLE_UNITS] ?? 0;
}

/** 角度 a 的子彈每 tick 位移 x 分量（子單位，向零截斷）。 */
function velocityX(angle: number): number {
  return Math.trunc((BULLET_SPEED * trigAt(COS_Q14, angle)) / TRIG_SCALE);
}

function velocityY(angle: number): number {
  return Math.trunc((BULLET_SPEED * trigAt(SIN_Q14, angle)) / TRIG_SCALE);
}

function muzzle(seat: number): readonly [number, number] {
  const m = MUZZLE_PX[seat];
  if (m === undefined) throw new RangeError(`座位 ${String(seat)} 不存在`);
  return m;
}

/** 年齡 n tick 的子彈位置（子單位，已摺疊）；n 為整數時與 Go 逐位元相同。 */
export function bulletPos(seat: number, angle: number, n: number, out: Vec): Vec {
  const m = muzzle(seat);
  out.x = fold(m[0] * FP + velocityX(angle) * n, FIELD_W);
  out.y = fold(m[1] * FP + velocityY(angle) * n, FIELD_H);
  return out;
}

/** 顯示用：年齡 n（可為小數）的子彈位置，單位為像素。 */
export function bulletPosPx(seat: number, angle: number, n: number, out: Vec): Vec {
  bulletPos(seat, angle, n, out);
  out.x /= FP;
  out.y /= FP;
  return out;
}

/** 角度是否在座位的合法範圍內（含兩端）。 */
export function angleValid(seat: number, angle: number): boolean {
  const r = ANGLE_RANGE[seat];
  return r !== undefined && Number.isInteger(angle) && angle >= r[0] && angle <= r[1];
}

/** 把任意角度（一圈 4096）夾到座位合法範圍內；範圍外時取圓周上較近的一端。 */
export function clampAngle(seat: number, angle: number): number {
  const r = ANGLE_RANGE[seat];
  if (r === undefined) return angle;
  const a = ((Math.round(angle) % ANGLE_UNITS) + ANGLE_UNITS) % ANGLE_UNITS;
  if (a >= r[0] && a <= r[1]) return a;
  const toLo = (r[0] - a + ANGLE_UNITS) % ANGLE_UNITS;
  const toHi = (a - r[1] + ANGLE_UNITS) % ANGLE_UNITS;
  return toLo <= toHi ? r[0] : r[1];
}

function wp(pathId: number, i: number, axis: 0 | 1): number {
  return PATH_XY[(pathId * WAYPOINTS + i) * 2 + axis] ?? 0;
}

/** 年齡 n tick 的目標位置（子單位），game-rules §5；n 夾在 [0, D]。 */
export function targetPos(pathId: number, kind: number, n: number, out: Vec): Vec {
  const d = kindSpec(kind).pathTicks;
  const age = Math.min(Math.max(n, 0), d);
  const s = age * PATH_SEGMENTS;
  const i = Math.trunc(s / d);
  const r = s % d;
  const ax = wp(pathId, i, 0);
  const ay = wp(pathId, i, 1);
  if (r === 0) {
    out.x = ax;
    out.y = ay;
    return out;
  }
  out.x = ax + Math.trunc(((wp(pathId, i + 1, 0) - ax) * r) / d);
  out.y = ay + Math.trunc(((wp(pathId, i + 1, 1) - ay) * r) / d);
  return out;
}

/** 顯示用：年齡 n（可為小數）的目標位置，單位為像素。 */
export function targetPosPx(pathId: number, kind: number, n: number, out: Vec): Vec {
  const d = kindSpec(kind).pathTicks;
  const age = Math.min(Math.max(n, 0), d);
  const s = (age * PATH_SEGMENTS) / d;
  const i = Math.min(Math.floor(s), PATH_SEGMENTS - 1);
  const f = s - i;
  const ax = wp(pathId, i, 0);
  const ay = wp(pathId, i, 1);
  out.x = (ax + (wp(pathId, i + 1, 0) - ax) * f) / FP;
  out.y = (ay + (wp(pathId, i + 1, 1) - ay) * f) / FP;
  return out;
}
