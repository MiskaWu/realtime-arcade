// 期望值由 game-rules.md §2 的對映手算。
import { describe, expect, it } from 'vitest';
import { handPoint, pointOf, rankOf, suitOf } from './rules';

describe('牌的編號 → 牌面（game-rules §2）', () => {
  const cases: [number, number, number, number][] = [
    // [編號, 花色, 牌面, 點數]
    [0, 0, 1, 1], // 黑桃 A
    [8, 0, 9, 9], // 黑桃 9
    [9, 0, 10, 0], // 黑桃 10
    [12, 0, 13, 0], // 黑桃 K
    [13, 1, 1, 1], // 紅心 A
    [26, 2, 1, 1], // 方塊 A
    [39, 3, 1, 1], // 梅花 A
    [51, 3, 13, 0], // 梅花 K
    [52, 0, 1, 1], // 第二副的黑桃 A
    [415, 3, 13, 0], // 第八副的梅花 K
  ];
  it.each(cases)('%d', (card, suit, rank, point) => {
    expect([suitOf(card), rankOf(card), pointOf(card)]).toEqual([suit, rank, point]);
  });
});

it('手牌點數是總和的個位數', () => {
  expect(handPoint([])).toBe(0);
  expect(handPoint([8, 7])).toBe(7); // 9 + 8 = 17
  expect(handPoint([4, 4 + 13, 12])).toBe(0); // 5 + 5 + K
});
