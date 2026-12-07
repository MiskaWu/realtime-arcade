// 與 Go 共用的資料檔（shared/paths.json、shared/trig.json）。Go 以 go:embed 讀同一份檔案；
// 內容雜湊屬於 rules_version（game-rules §5、§3），這裡只做格式檢查後轉成型別化陣列。
import pathsJson from '../../../shared/paths.json';
import trigJson from '../../../shared/trig.json';
import { ANGLE_UNITS, PATH_SEGMENTS, TOTAL_PATHS } from './rules';

function toInt32(values: readonly number[], expected: number, what: string): Int32Array {
  if (values.length !== expected) {
    throw new Error(`${what} 長度 ${String(values.length)}，預期 ${String(expected)}`);
  }
  return Int32Array.from(values);
}

/** cosQ14[a]、sinQ14[a]：round(cos × 16384)，a = 0..4095。 */
export const COS_Q14 = toInt32(trigJson.cosQ14, ANGLE_UNITS, 'trig.json cosQ14');
export const SIN_Q14 = toInt32(trigJson.sinQ14, ANGLE_UNITS, 'trig.json sinQ14');

/** 每條路徑的航點數（K + 1）。 */
export const WAYPOINTS = PATH_SEGMENTS + 1;

/**
 * 全部路徑的航點（子單位），攤平成一維：索引 = (pathId × WAYPOINTS + i) × 2 + {0: x, 1: y}。
 */
export const PATH_XY: Int32Array = (() => {
  if (pathsJson.segments !== PATH_SEGMENTS || pathsJson.paths.length !== TOTAL_PATHS) {
    throw new Error('paths.json 格式不符（segments 或路徑數）');
  }
  const out = new Int32Array(TOTAL_PATHS * WAYPOINTS * 2);
  pathsJson.paths.forEach((path, p) => {
    if (path.length !== WAYPOINTS) throw new Error(`paths.json 路徑 ${String(p)} 航點數不符`);
    path.forEach((wp, i) => {
      const x = wp[0];
      const y = wp[1];
      if (x === undefined || y === undefined) throw new Error('paths.json 航點格式不符');
      const o = (p * WAYPOINTS + i) * 2;
      out[o] = x;
      out[o + 1] = y;
    });
  });
  return out;
})();
