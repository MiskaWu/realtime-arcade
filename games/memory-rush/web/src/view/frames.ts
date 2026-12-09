// 圖集格子名稱（art/tools/memrush.py 產生 src/assets/atlas@*.json；art-direction §9）。
// 程式只從這裡拿名稱；frames.test.ts 檢查兩份圖集都有這些格子、邏輯尺寸一致。

/** 目標物本體，以 kind − 1 為索引（A01–A05）。 */
export const TARGET_FRAMES = ['card', 'module', 'ssd', 'refurb', 'boss'] as const;

export const FRAME = {
  bossDamaged: 'boss-damaged',
  ssdGhost: 'ssd-ghost',
  refurbDash: 'refurb-dash',
  fan: 'fan',
  turretSelf: 'turret-self',
  barrel: 'barrel',
} as const;

export const FRAME_GROUPS = {
  /** 受擊白，以 kind − 1 為索引。 */
  targetsWhite: TARGET_FRAMES.map((n) => `${n}-white`),
  refurbHalo: ['refurb-halo-1', 'refurb-halo-2', 'refurb-halo-3', 'refurb-halo-4'],
  /** 以座位為索引。 */
  turret: ['turret-0', 'turret-1', 'turret-2', 'turret-3'],
  muzzle: ['flash-1', 'flash-2'],
  sparks: ['spark-1', 'spark-2', 'spark-3', 'spark-4'],
  shards: ['shard-1', 'shard-2', 'shard-3', 'shard-4', 'shard-5', 'shard-6'],
  coins: ['coin-1', 'coin-2', 'coin-3', 'coin-4', 'coin-5', 'coin-6'],
} as const;

/** 程式用到的全部格子。 */
export function allFrameNames(): string[] {
  return [...TARGET_FRAMES, ...Object.values(FRAME), ...Object.values(FRAME_GROUPS).flat()];
}

/**
 * Boss 風扇孔的中心（相對於 Boss 中心，邏輯像素）。由 boss 那一格的透明孔量得（孔徑 79–81 px，風扇 80 px）；
 * 換 Boss 素材時要重量。
 */
export const BOSS_FAN_POS: readonly (readonly [number, number])[] = [
  [-45, -11],
  [70, -11],
];
