// 版面的選法（design-brief「手機橫向雙拇指」、#79）：由規則推導，不看 fit() 的寫法。
import { describe, expect, it } from 'vitest';
import { layoutOf } from './layout';

describe('layoutOf：只有觸控為主的裝置直拿時轉 90 度', () => {
  const cases: readonly [string, number, number, boolean, { desk: boolean; upright: boolean }][] = [
    ['手機直拿', 390, 844, true, { desk: false, upright: true }],
    ['手機橫拿', 844, 390, true, { desk: false, upright: false }],
    ['桌機半螢幕（滑鼠）', 960, 1080, false, { desk: true, upright: false }],
    ['桌機窄視窗（滑鼠）', 500, 900, false, { desk: false, upright: false }],
    ['桌機全螢幕', 1920, 1080, false, { desk: true, upright: false }],
    ['平板直拿', 820, 1180, true, { desk: true, upright: true }],
  ];
  it.each(cases)('%s', (_, w, h, touch, want) => {
    expect(layoutOf(w, h, touch)).toEqual(want);
  });
});
