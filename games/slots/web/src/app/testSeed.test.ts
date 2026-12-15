// L4 的固定玩家種子：只在測試建置（VITE_TEST_HOOK=1）由 main.ts 呼叫，正式建置整段拿掉。
import { describe, expect, test } from 'vitest';
import { testClientSeed } from './testSeed';

describe('網址帶的固定玩家種子', () => {
  const seed = '0123456789abcdef0123456789abcdef';
  test('32 位小寫十六進位才收', () => {
    expect(testClientSeed(`?test_seed=${seed}`)).toBe(seed);
    expect(testClientSeed(`?title=neon-orchard&test_seed=${seed}`)).toBe(seed);
  });
  test('沒帶、長度不對、大寫或不是十六進位都當沒帶，照舊用隨機的', () => {
    for (const q of [
      '',
      '?title=neon-orchard',
      '?test_seed=abc',
      `?test_seed=${seed.toUpperCase()}`,
      `?test_seed=${'z'.repeat(32)}`,
    ]) {
      expect(testClientSeed(q), q).toBeNull();
    }
  });
});
