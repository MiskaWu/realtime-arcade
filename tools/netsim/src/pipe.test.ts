// 單一方向的傳送管：用假時鐘驗送達時刻、保序、斷網時扣住、恢復後依序送出。
import { describe, expect, test } from 'vitest';
import { Pipe, type Clock } from './pipe';
import { Lane } from './shaper';
import { PROFILES, type NetProfile } from './profiles';

class FakeClock implements Clock {
  t = 0;
  private seq = 0;
  private readonly timers = new Map<number, { at: number; fn: () => void }>();
  now(): number {
    return this.t;
  }
  setTimeout(fn: () => void, ms: number): number {
    const id = ++this.seq;
    this.timers.set(id, { at: this.t + Math.max(0, ms), fn });
    return id;
  }
  clearTimeout(h: number): void {
    this.timers.delete(h);
  }
  /** 往前推到 to，依時間順序觸發到期的計時器。 */
  advance(to: number): void {
    for (;;) {
      let next: [number, { at: number; fn: () => void }] | undefined;
      for (const e of this.timers)
        if (e[1].at <= to && (next === undefined || e[1].at < next[1].at)) next = e;
      if (next === undefined) break;
      this.timers.delete(next[0]);
      this.t = next[1].at;
      next[1].fn();
    }
    this.t = to;
  }
}

function setup(p: NetProfile, rand: () => number = () => 0.5) {
  const clock = new FakeClock();
  const got: { item: string; at: number }[] = [];
  const pipe = new Pipe<string>(new Lane(() => p, rand), clock, (item) => {
    got.push({ item, at: clock.now() });
  });
  return { clock, got, pipe };
}

describe('Pipe', () => {
  test('基準條件：當下就送（同一個計時器回合，不是同步呼叫）', () => {
    const { clock, got, pipe } = setup(PROFILES.baseline);
    pipe.push('a');
    expect(got).toEqual([]);
    clock.advance(0);
    expect(got).toEqual([{ item: 'a', at: 0 }]);
  });

  test('中等條件、亂數取中間值：每則延後半個往返（75 ms）', () => {
    const { clock, got, pipe } = setup(PROFILES.medium, () => 0.5);
    pipe.push('a');
    clock.advance(10);
    pipe.push('b');
    clock.advance(1000);
    expect(got).toEqual([
      { item: 'a', at: 75 },
      { item: 'b', at: 85 },
    ]);
  });

  test('斷網期間扣住，恢復後依原順序送出，而且不早於恢復時刻加單程延遲', () => {
    const { clock, got, pipe } = setup(PROFILES.light, () => 0.5);
    pipe.push('a');
    pipe.hold();
    clock.advance(100);
    pipe.push('b');
    clock.advance(5000);
    expect(got).toEqual([]);
    pipe.release();
    clock.advance(6000);
    expect(got).toEqual([
      { item: 'a', at: 5040 },
      { item: 'b', at: 5040 },
    ]);
  });

  test('clear 丟掉還沒送出的', () => {
    const { clock, got, pipe } = setup(PROFILES.medium);
    pipe.push('a');
    pipe.clear();
    clock.advance(1000);
    expect(got).toEqual([]);
    expect(pipe.pending).toBe(0);
  });
});
