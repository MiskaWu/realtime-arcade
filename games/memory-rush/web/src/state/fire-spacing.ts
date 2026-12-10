// 本地開火間隔（netcode §6）。獨立成檔是為了 L4 也 import 得到：predict.ts 會連帶載入 JSON 資料，Playwright 載不動。

/**
 * 本地開火間隔下限。伺服器以 tick 計冷卻（4 tick = 200 ms）；本地多留 25 ms 吸收網路抖動，
 * 避免兩發在伺服器端落在相距不到 4 tick 的 tick 而被拒。
 */
export const FIRE_SPACING_MS = 225;
