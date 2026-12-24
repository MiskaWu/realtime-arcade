import { describe, expect, it } from 'vitest';
import { formatCountdown, formatInt, formatPrice, startCountdownDigit } from './format';

describe('format', () => {
  it.each([
    [0, '0'],
    [999, '999'],
    [1000, '1,000'],
    [1234567, '1,234,567'],
    [-4200, '-4,200'],
  ])('formatInt(%d) = %s', (n, want) => {
    expect(formatInt(n)).toBe(want);
  });

  it('formatPrice', () => {
    expect(formatPrice(10000)).toBe('1.00');
    expect(formatPrice(11234)).toBe('1.12');
    expect(formatPrice(2000)).toBe('0.20');
  });

  // 開局倒數的大字（版面稿 §5.2）：3、2、1 各一秒，到 0 之前一直是 1，不會出現 0 或 4
  it.each([
    [3000, 3],
    [2001, 3],
    [2000, 2],
    [1001, 2],
    [1000, 1],
    [1, 1],
    [0, 1],
  ])('startCountdownDigit(%i) = %i', (ms, want) => {
    expect(startCountdownDigit(ms)).toBe(want);
  });

  it('formatCountdown：向上取整到秒', () => {
    expect(formatCountdown(1800)).toBe('01:30');
    expect(formatCountdown(1441)).toBe('01:13');
    expect(formatCountdown(1)).toBe('00:01');
    expect(formatCountdown(0)).toBe('00:00');
    expect(formatCountdown(-5)).toBe('00:00');
  });
});
