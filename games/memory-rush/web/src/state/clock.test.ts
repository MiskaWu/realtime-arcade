// 時鐘同步與渲染延遲（netcode §4、§5），以假時間測試。
import { describe, expect, it } from 'vitest';
import { ClockSync, RENDER_DELAY_MAX, RENDER_DELAY_MIN, RenderDelay } from './clock';

/** 伺服器時鐘比本地快 offset 毫秒、單程延遲 owd 的理想樣本。 */
function sample(c: ClockSync, t0: number, offset: number, owdUp: number, owdDown: number) {
  const serverMs = t0 + owdUp + offset;
  const t1 = t0 + owdUp + owdDown;
  c.addSample(t0, t1, Math.floor(serverMs / 50), serverMs % 50);
}

describe('ClockSync', () => {
  it('對稱延遲下估計值等於真實偏移', () => {
    const c = new ClockSync();
    for (let i = 0; i < 5; i++) sample(c, 1000 + i * 150, 12345, 20, 20);
    expect(c.offsetMs).toBeCloseTo(12345, 6);
    expect(c.rttMs).toBe(40);
    expect(c.serverTick(2000)).toBeCloseTo((2000 + 12345) / 50, 6);
  });

  it('丟棄 rtt 離群值，取中位數', () => {
    const c = new ClockSync();
    for (let i = 0; i < 8; i++) sample(c, i * 150, 5000, 20, 20);
    sample(c, 2000, 5000, 20, 400); // rtt 420 → 離群，若採用會偏 190 ms
    expect(c.offsetMs).toBeCloseTo(5000, 6);
  });

  it('只保留最近 9 筆樣本', () => {
    const c = new ClockSync();
    for (let i = 0; i < 9; i++) sample(c, i * 100, 1000, 10, 10);
    for (let i = 0; i < 5; i++) sample(c, 2000 + i * 100, 1060, 10, 10);
    expect(c.targetMs).toBeCloseTo(1060, 6);
  });

  it('小差距每畫面最多調 0.5 ms；超過 100 ms 直接跳並計數', () => {
    const c = new ClockSync();
    for (let i = 0; i < 9; i++) sample(c, i * 100, 1000, 10, 10);
    for (let i = 0; i < 9; i++) sample(c, 1000 + i * 100, 1010, 10, 10);
    expect(c.targetMs).toBeCloseTo(1010, 6);
    expect(c.offsetMs).toBeCloseTo(1000, 6);
    c.update();
    expect(c.offsetMs).toBeCloseTo(1000.5, 6);
    for (let i = 0; i < 30; i++) c.update();
    expect(c.offsetMs).toBeCloseTo(1010, 6);
    for (let i = 0; i < 9; i++) sample(c, 3000 + i * 100, 1300, 10, 10);
    expect(c.offsetMs).toBeCloseTo(1300, 6);
    expect(c.snapCount).toBe(1);
  });

  it('Frame 防呆：Frame 比估計新 0.5 tick 以上就補上差額', () => {
    const c = new ClockSync();
    for (let i = 0; i < 5; i++) sample(c, i * 100, 0, 10, 10);
    // 本地 1000 時估計伺服器 tick = 20；收到 tick 25 → 偏移估低了 250 ms
    c.onFrame(25, 1000);
    expect(c.serverTick(1000)).toBeCloseTo(25, 9);
    expect(c.frameBumps).toBe(1);
    c.onFrame(25, 1010); // 不再更新
    expect(c.frameBumps).toBe(1);
  });

  it('沒有樣本時以 Frame 到達時間當起點；第一個真樣本直接跳過去', () => {
    const c = new ClockSync();
    c.onFrame(0, 5000);
    expect(c.serverTick(5000)).toBe(0);
    sample(c, 5100, -5000 + 30, 10, 10);
    expect(c.offsetMs).toBeCloseTo(-4970, 6);
    expect(c.snapCount).toBe(0);
  });
});

describe('RenderDelay', () => {
  it('依 rtt 與抖動決定 D，夾在 [2, 6]', () => {
    const d = new RenderDelay();
    d.update(0, 20);
    expect(d.ticks).toBe(RENDER_DELAY_MIN);
    for (let i = 0; i < 40; i++) d.onFrameLag(i % 10 === 0 ? 400 : 10);
    let now = 0;
    for (let i = 0; i < 10; i++) {
      now += 2000;
      d.update(now, 500);
    }
    expect(d.ticks).toBe(RENDER_DELAY_MAX);
  });

  it('每 2 秒最多變動 1，變動時 500 ms 平滑過渡', () => {
    const d = new RenderDelay();
    d.update(10_000, 200); // 目標 ceil(100/50)+1 = 3
    expect(d.ticks).toBe(3);
    expect(d.value(10_000)).toBeCloseTo(2, 9);
    expect(d.value(10_250)).toBeCloseTo(2.5, 9);
    expect(d.value(10_500)).toBe(3);
    d.update(10_500, 1000); // 目標更大，但 2 秒內不再變
    expect(d.ticks).toBe(3);
    d.update(12_000, 1000);
    expect(d.ticks).toBe(4);
  });
});
