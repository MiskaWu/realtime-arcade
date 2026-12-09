// 量測函式：從頁面取樣序列算凍結、跳變、恢復時間（05「F0 地基」PR 4 的量測項目）。
import { describe, expect, test } from 'vitest';
import {
  countJumps,
  countStalls,
  frameIntervals,
  percentile,
  perMinute,
  recoveryMs,
  type Sample,
} from './metrics';

/** 每 16 ms 一筆；render 依給定的函式前進。 */
function series(
  ms: number,
  render: (t: number) => number,
  extra: (t: number) => object = () => ({}),
): Sample[] {
  const out: Sample[] = [];
  for (let t = 0; t <= ms; t += 16) out.push({ t, render: render(t), ...extra(t) });
  return out;
}

describe('countStalls（畫面凍結：值超過門檻時間沒前進）', () => {
  test('一直前進：0 次', () => {
    const s = series(5000, (t) => t / 50);
    expect(countStalls(s, 'render', 100).count).toBe(0);
  });

  test('一段 300 ms 停住算 1 次，最長 300 左右', () => {
    const s = series(5000, (t) => (t >= 1000 && t < 1300 ? 1000 / 50 : t / 50));
    const r = countStalls(s, 'render', 100);
    expect(r.count).toBe(1);
    expect(r.longestMs).toBeGreaterThanOrEqual(288);
    expect(r.longestMs).toBeLessThanOrEqual(320);
  });

  test('只停 80 ms 不算', () => {
    const s = series(5000, (t) => (t >= 1000 && t < 1080 ? 1000 / 50 : t / 50));
    expect(countStalls(s, 'render', 100).count).toBe(0);
  });

  test('非進行中的樣本不算（例如結算後畫面本來就不動）', () => {
    const s = series(
      5000,
      (t) => (t >= 3000 ? 60 : t / 50),
      (t) => ({ active: t < 3000 }),
    );
    expect(countStalls(s, 'render', 100, (x) => x['active'] === true).count).toBe(0);
  });

  test('畫面之間隔超過門檻、但每一畫都有前進：0 次（測試主機掉幀不是遊戲凍結）', () => {
    const s: Sample[] = [];
    for (let t = 0; t <= 3000; t += 150) s.push({ t, render: t / 50 });
    expect(countStalls(s, 'render', 100).count).toBe(0);
  });

  test('畫面隔很久、下一畫的值還是一樣：算（畫出來的畫面確實停住）', () => {
    const s: Sample[] = [
      { t: 0, render: 0 },
      { t: 16, render: 1 },
      { t: 170, render: 1 },
      { t: 186, render: 2 },
    ];
    const r = countStalls(s, 'render', 100);
    expect(r.count).toBe(1);
    expect(r.longestMs).toBe(154);
  });

  test('欄位不是數字時直接失敗，不會默默算成 0 次', () => {
    const s: Sample[] = [
      { t: 0, render: 1 },
      { t: 16, render: 'x' },
    ];
    expect(() => countStalls(s, 'render', 100)).toThrow(/render/);
  });
});

describe('frameIntervals（畫面間隔：判斷測試主機畫得夠不夠快）', () => {
  test('相鄰兩筆的時間差；非進行中的樣本切斷，不跨過去算', () => {
    const s: Sample[] = [
      { t: 0, on: true },
      { t: 20, on: true },
      { t: 70, on: true },
      { t: 500, on: false },
      { t: 900, on: true },
      { t: 930, on: true },
    ];
    expect(frameIntervals(s, (x) => x['on'] === true)).toEqual([20, 50, 30]);
  });
});

describe('countJumps（時鐘跳變：相鄰兩筆差超過門檻）', () => {
  test('平滑靠攏（每畫面 0.5 ms）不算', () => {
    const s = series(
      5000,
      () => 0,
      (t) => ({ offset: t * (0.5 / 16) }),
    );
    expect(countJumps(s, 'offset', 100).count).toBe(0);
  });

  test('一次跳 150 ms 算 1 次', () => {
    const s = series(
      5000,
      () => 0,
      (t) => ({ offset: t >= 2000 ? 150 : 0 }),
    );
    expect(countJumps(s, 'offset', 100).count).toBe(1);
  });
});

describe('recoveryMs（恢復時間：從某時刻起，值第一次前進要多久）', () => {
  test('恢復後 400 ms 才前進', () => {
    const s = series(5000, (t) => (t < 2400 ? 10 : 10 + (t - 2400) / 50));
    expect(recoveryMs(s, 'render', 2000)).toBeGreaterThanOrEqual(400);
    expect(recoveryMs(s, 'render', 2000)).toBeLessThanOrEqual(416);
  });

  test('之後都沒前進：null', () => {
    const s = series(5000, () => 10);
    expect(recoveryMs(s, 'render', 2000)).toBeNull();
  });
});

describe('percentile 與 perMinute', () => {
  test('最近秩法', () => {
    expect(percentile([5, 1, 3, 2, 4], 0.95)).toBe(5);
    expect(percentile([5, 1, 3, 2, 4], 0.5)).toBe(3);
    expect(() => percentile([], 0.5)).toThrow();
  });

  test('每分鐘次數', () => {
    expect(perMinute(3, 90_000)).toBeCloseTo(2);
    expect(() => perMinute(1, 0)).toThrow();
  });
});
