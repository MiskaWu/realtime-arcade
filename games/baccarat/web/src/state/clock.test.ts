import { expect, it } from 'vitest';
import type { Clock } from './clock';
import { addSample, initialClock, leadMs, serverNow, startClock } from './clock';

/** 真正的時差是 1,000,000；每次往返 rtt，兩個方向對稱。 */
function feed(clock: Clock, rtts: readonly number[]): Clock {
  return rtts.reduce((c, rtt, i) => {
    const t0 = i * 1_000;
    return addSample(c, t0, t0 + rtt, 1_000_000 + t0 + rtt / 2);
  }, clock);
}

it('快照先給起點，樣本來了就以往返最短的為準', () => {
  const started = startClock(1_000_500, 400);
  expect(serverNow(started, 400)).toBe(1_000_500);
  expect(serverNow(feed(started, [80, 40, 200]), 5_000)).toBe(1_005_000);
});

it('提前量：樣本不足 500 ms；之後是 rtt / 2 + 2 × 平均偏差，夾在 100 到 1000', () => {
  expect(leadMs(initialClock)).toBe(500);
  expect(leadMs(feed(initialClock, [40, 40]))).toBe(500);
  expect(leadMs(feed(initialClock, [40, 40, 40]))).toBe(100); // 20 → 夾到 100
  expect(leadMs(feed(initialClock, [300, 400, 500]))).toBeCloseTo(200 + (2 * 200) / 3, 6);
  expect(leadMs(feed(initialClock, [100, 100, 4_000]))).toBe(1_000);
});

it('只留最近 9 個樣本', () => {
  const c = feed(initialClock, [10, 400, 400, 400, 400, 400, 400, 400, 400, 400]);
  expect(c.samples).toHaveLength(9);
  expect(leadMs(c)).toBe(200);
});
