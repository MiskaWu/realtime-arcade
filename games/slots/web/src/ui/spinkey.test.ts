import { expect, test } from 'vitest';
import { REARM_MS, SpinKey } from './spinkey';

const clock = () => {
  let t = 0;
  return { now: () => t, wait: (ms: number) => (t += ms) };
};

// 介面審查 B1：連點「略過播放」，第二下落在換回來的「旋轉」上開了新局、扣了分。
test('鍵換了意思之後半秒內不收：連點的第二下不會落到新的意思上', () => {
  const c = clock();
  const k = new SpinKey(c.now);
  c.wait(5000);
  expect(k.ready()).toBe(true);
  k.set('skip'); // 基本局停好，鍵變成略過
  expect(k.ready()).toBe(false); // 觸發那一刻按不到略過
  c.wait(REARM_MS - 1);
  expect(k.ready()).toBe(false);
  c.wait(1);
  expect(k.ready()).toBe(true);
  k.set('spin'); // 略過之後鍵換回旋轉
  c.wait(120); // 連點的第二下
  expect(k.ready()).toBe(false);
  k.set('restart');
  c.wait(REARM_MS);
  expect(k.ready()).toBe(true);
});

test('意思沒變就照常收：一般的局連續按旋轉不受影響', () => {
  const c = clock();
  const k = new SpinKey(c.now);
  expect(k.ready()).toBe(true); // 剛載入的旋轉鍵不用等
  for (let i = 0; i < 5; i++) {
    k.set('spin');
    expect(k.ready()).toBe(true);
    c.wait(10);
  }
});
