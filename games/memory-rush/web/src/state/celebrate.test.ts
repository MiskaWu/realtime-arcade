// 擊破分級與金幣時刻（art-direction §6.1）：表格逐列核對，狀態層的加分時刻與顯示層的金幣到達是同一組數字。
import fc from 'fast-check';
import { describe, expect, it } from 'vitest';
import { KINDS, ROUND_TICKS } from '../shared/rules';
import { KILL_TIERS, coinArrive, coinGo, coinWindow, coinsArrived, killTier } from './celebrate';

describe('擊破分級', () => {
  it('和 art-direction §6.1 的表格逐列相同', () => {
    const table = KILL_TIERS.map((t) => [
      t.level,
      t.minMultiplier,
      t.coins,
      t.multText,
      t.waitTicks,
      t.flyTicks,
      t.gapTicks,
    ]);
    expect(table).toEqual([
      [1, 2, 3, false, 4, 8, 1],
      [2, 5, 5, false, 5, 9, 1],
      [3, 10, 8, true, 5, 9, 1],
      [4, 30, 12, true, 6, 9, 1],
      [5, 100, 28, true, 14, 10, 0.7],
    ]);
  });

  it('五種目標各落在自己的一級：記憶卡 1、記憶體 2、SSD 3、翻新貨 4、Boss 5', () => {
    expect(KINDS.map((k) => killTier(k.multiplier).level)).toEqual([1, 2, 3, 4, 5]);
  });

  it('門檻之間取低的那一級；低於最低門檻算第 1 級', () => {
    expect(killTier(1).level).toBe(1);
    expect(killTier(29).level).toBe(3);
    expect(killTier(30).level).toBe(4);
    expect(killTier(99).level).toBe(4);
    expect(killTier(1000).level).toBe(5);
  });

  it('級數越高演出越多：金幣、圓環不減少；倍率字從第 3 級起；滿版、座位提示、噴泉只在高的級', () => {
    for (let i = 1; i < KILL_TIERS.length; i++) {
      const a = KILL_TIERS[i - 1];
      const b = KILL_TIERS[i];
      if (a === undefined || b === undefined) throw new Error('表格不足');
      expect(b.minMultiplier).toBeGreaterThan(a.minMultiplier);
      expect(b.coins).toBeGreaterThan(a.coins);
      expect(b.rings).toBeGreaterThanOrEqual(a.rings);
    }
    expect(KILL_TIERS.map((t) => t.seatBadge)).toEqual([false, false, false, true, true]);
    expect(KILL_TIERS.map((t) => t.fullscreen)).toEqual([false, false, false, false, true]);
    expect(KILL_TIERS.map((t) => t.fountain)).toEqual([false, false, false, false, true]);
    expect(KILL_TIERS.map((t) => t.gold)).toEqual([false, false, false, true, true]);
  });
});

describe('金幣時刻', () => {
  const tier = killTier(30);

  it('第 i 枚在 擊殺 + 等待 + 飛行 + i × 間隔 到達，開始飛的時刻早一段飛行', () => {
    const t0 = 100.5;
    for (let i = 0; i < tier.coins; i++) {
      expect(coinArrive(t0, tier, i)).toBeCloseTo(t0 + 6 + 9 + i, 9);
      expect(coinGo(t0, tier, i)).toBeCloseTo(t0 + 6 + i, 9);
    }
    const w = coinWindow(t0, tier);
    expect(w.first).toBeCloseTo(t0 + 15, 9);
    expect(w.last).toBeCloseTo(t0 + 15 + 11, 9);
  });

  it('到了幾枚：第一枚之前 0，每到一枚加一，最後一枚之後全部', () => {
    const t0 = 50;
    const w = coinWindow(t0, tier);
    expect(coinsArrived(t0, tier, w.first - 0.01)).toBe(0);
    expect(coinsArrived(t0, tier, w.first)).toBe(1);
    expect(coinsArrived(t0, tier, w.first + 2.5)).toBe(3);
    expect(coinsArrived(t0, tier, w.last - 0.01)).toBe(tier.coins - 1);
    expect(coinsArrived(t0, tier, w.last)).toBe(tier.coins);
    expect(coinsArrived(t0, tier, 1e9)).toBe(tier.coins);
  });

  it('局尾的擊殺整串壓在 tick 1800 之內，結算前一定加完', () => {
    const boss = killTier(100);
    const t0 = ROUND_TICKS - 3.5;
    const w = coinWindow(t0, boss);
    expect(w.last).toBeLessThanOrEqual(ROUND_TICKS);
    expect(w.first).toBeGreaterThanOrEqual(t0);
    expect(coinsArrived(t0, boss, ROUND_TICKS)).toBe(boss.coins);
    for (let i = 0; i < boss.coins; i++) {
      expect(coinArrive(t0, boss, i)).toBeLessThanOrEqual(ROUND_TICKS);
      expect(coinGo(t0, boss, i)).toBeLessThanOrEqual(coinArrive(t0, boss, i));
    }
  });

  it('任意擊殺時刻與級數：到達依序、不早於擊殺、不晚於 1800，數到的枚數和逐枚比對一致', () => {
    fc.assert(
      fc.property(
        fc.double({ min: 0, max: ROUND_TICKS - 0.5, noNaN: true }),
        fc.integer({ min: 0, max: KILL_TIERS.length - 1 }),
        fc.double({ min: 0, max: ROUND_TICKS, noNaN: true }),
        (t0, li, rt) => {
          const t = KILL_TIERS[li];
          if (t === undefined) throw new Error('表格不足');
          let prev = t0;
          let n = 0;
          for (let i = 0; i < t.coins; i++) {
            const a = coinArrive(t0, t, i);
            expect(a).toBeGreaterThanOrEqual(prev);
            expect(a).toBeLessThanOrEqual(ROUND_TICKS);
            prev = a;
            if (a <= rt) n++;
          }
          expect(coinsArrived(t0, t, rt)).toBe(n);
        },
      ),
    );
  });
});
