// 圖集與程式的接線：程式要的格子兩份圖集都有、@0.5x 換算回邏輯尺寸後和 @1x 一樣、尺寸合乎 §9。
import { describe, expect, it } from 'vitest';
import atlas05 from '../assets/atlas-0.5x.json';
import atlas1x from '../assets/atlas-1x.json';
import { TARGET_FRAMES, allFrameNames } from './frames';

interface Frame {
  frame: { x: number; y: number; w: number; h: number };
}
interface Atlas {
  frames: Record<string, Frame | undefined>;
  meta: { scale: string; size: { w: number; h: number } };
}

const sheets: readonly (readonly [string, Atlas])[] = [
  ['@1x', atlas1x],
  ['@0.5x', atlas05],
];

function logical(a: Atlas, name: string): [number, number] {
  const f = a.frames[name];
  if (f === undefined) throw new Error(`缺少格子 ${name}`);
  const s = Number(a.meta.scale);
  return [f.frame.w / s, f.frame.h / s];
}

describe('圖集', () => {
  it.each(sheets)('%s 有程式用到的每一格', (_tag, a) => {
    const missing = allFrameNames().filter((n) => a.frames[n] === undefined);
    expect(missing).toEqual([]);
  });

  it('@0.5x 換算回邏輯尺寸後與 @1x 相同（低階裝置換圖集時版面不動）', () => {
    for (const n of allFrameNames()) expect(logical(atlas05, n)).toEqual(logical(atlas1x, n));
  });

  it('目標物尺寸照 art-direction §9', () => {
    const want: Record<(typeof TARGET_FRAMES)[number], [number, number]> = {
      card: [56, 56],
      module: [128, 40],
      ssd: [112, 40],
      refurb: [120, 44],
      boss: [300, 136],
    };
    for (const n of TARGET_FRAMES) expect(logical(atlas1x, n)).toEqual(want[n]);
  });

  it('圖集單張 ≤ 2048²（frontend §7）', () => {
    for (const [, a] of sheets) {
      expect(a.meta.size.w).toBeLessThanOrEqual(2048);
      expect(a.meta.size.h).toBeLessThanOrEqual(2048);
    }
  });
});
