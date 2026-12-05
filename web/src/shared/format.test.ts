import { describe, expect, it } from 'vitest';
import { formatCountdown, formatInt, formatPrice } from './format';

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

  it('formatCountdown：向上取整到秒', () => {
    expect(formatCountdown(1800)).toBe('01:30');
    expect(formatCountdown(1441)).toBe('01:13');
    expect(formatCountdown(1)).toBe('00:01');
    expect(formatCountdown(0)).toBe('00:00');
    expect(formatCountdown(-5)).toBe('00:00');
  });
});
