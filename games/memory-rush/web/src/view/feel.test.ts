// 打擊回饋的時間曲線：數字從 art-direction §6（時長、縮放、震幅）與 §8（閃爍 < 3 Hz）推出來。
import { describe, expect, it } from 'vitest';
import { TICK_MS } from '../shared/rules';
import {
  HALO_FRAMES,
  HALO_FRAME_MS,
  HIT_FLASH_MS,
  HIT_FLASH_TICKS,
  HitFlash,
  JACKPOT_MS,
  SHAKE_PX,
  ScreenFlash,
  flashAlpha,
  floatAlpha,
  haloFrame,
  hitScale,
  jackpotFlashAlpha,
  popRise,
  popScale,
  shakeOffset,
} from './feel';

/** 照 scene 的用法：每一次命中在畫面上第一次畫出來的時刻（ms）叫一次 hit()，回傳真的開始閃白的時刻。 */
function flashStarts(seenMs: readonly number[]): number[] {
  const f = new HitFlash();
  return seenMs.filter((t) => f.hit(t));
}

/** 任何 1 秒內最多幾次（以每次開始為起點往後數 1 秒）。 */
function maxPerSecond(starts: readonly number[]): number {
  let max = 0;
  for (const s of starts) max = Math.max(max, starts.filter((t) => t >= s && t < s + 1000).length);
  return max;
}

describe('大獎全畫面閃光（§8 < 3 Hz；WCAG 2.3.1 一秒內最多 3 次）', () => {
  /** 每 everyMs 來一次大獎、模擬 totalMs，回傳真的開始閃光的時刻。 */
  function screenFlashStarts(everyMs: number, totalMs: number): number[] {
    const f = new ScreenFlash();
    const starts: number[] = [];
    for (let t = 0; t <= totalMs; t += 10) {
      if (t % everyMs === 0 && f.trigger()) starts.push(t);
      f.advance(10);
    }
    return starts;
  }

  it.each([50, 100, 250, 340])(
    '每 %i ms 一次大獎：相鄰兩次閃光至少隔 350 ms、任何 1 秒內不超過 3 次',
    (every) => {
      const starts = screenFlashStarts(every, 4000);
      expect(starts.length).toBeGreaterThan(1);
      for (let i = 1; i < starts.length; i++) {
        expect((starts[i] ?? 0) - (starts[i - 1] ?? 0)).toBeGreaterThanOrEqual(350);
      }
      for (const s of starts)
        expect(starts.filter((x) => x >= s && x < s + 1000).length).toBeLessThanOrEqual(3);
    },
  );

  it('隔得夠久的大獎每次都閃；被擋下的那次不重播、照原本的進度淡出', () => {
    expect(screenFlashStarts(600, 3000)).toEqual([0, 600, 1200, 1800, 2400, 3000]);
    const f = new ScreenFlash();
    expect(f.trigger()).toBe(true);
    f.advance(200);
    expect(f.trigger()).toBe(false);
    expect(f.elapsedMs).toBe(200);
    f.advance(JACKPOT_MS);
    expect(f.elapsedMs).toBe(-1);
  });
});

describe('命中閃白（§6 120 ms；§8 < 3 Hz）', () => {
  it('閃白長 120 ms（以畫面時間計），第一幀全白，結束時歸零', () => {
    expect(HIT_FLASH_MS).toBe(120);
    expect(HIT_FLASH_TICKS * TICK_MS).toBe(HIT_FLASH_MS);
    expect(flashAlpha(0)).toBe(1);
    expect(flashAlpha(15)).toBe(1);
    expect(flashAlpha(50)).toBeGreaterThan(0);
    expect(flashAlpha(50)).toBeLessThan(1);
    expect(flashAlpha(HIT_FLASH_MS)).toBe(0);
    expect(flashAlpha(-5)).toBe(0);
  });

  it('每 50 ms 被打中一次（四人連射同一隻），閃白頻率仍低於 3 Hz', () => {
    const seen = Array.from({ length: 400 }, (_, i) => i * TICK_MS);
    const starts = flashStarts(seen);
    expect(starts.length / ((seen.length * TICK_MS) / 1000)).toBeLessThan(3);
    for (let i = 1; i < starts.length; i++) {
      expect(1000 / ((starts[i] ?? 0) - (starts[i - 1] ?? 0))).toBeLessThan(3);
    }
  });

  it('單發連射（233 ms 一發）時，每隔一發閃一次以內', () => {
    const seen = Array.from({ length: 20 }, (_, i) => i * 233);
    const starts = flashStarts(seen);
    expect(starts.length).toBeGreaterThanOrEqual(10);
    expect(starts.length).toBeLessThan(seen.length);
  });

  it('間隔用畫面上畫出來的時間算：網路卡住後補畫的命中和下一發只差 100 ms，不閃第二次', () => {
    // 遊戲時間相隔 7 tick（350 ms）的兩次命中：第一次被卡在網路上，300 ms 才畫出來；第二次 400 ms 準時畫出來。
    // 照遊戲時間算會兩次都閃，眼睛看到的是 100 ms 內閃兩次。
    expect(flashStarts([300, 400])).toEqual([300]);
    expect(flashStarts([300, 650])).toEqual([300, 650]);
  });

  it('性質：任意畫出時刻的命中，相鄰兩次閃白至少隔 350 ms、1 秒內最多 3 次，夠久的命中一定閃', () => {
    const seeds = [1, 2, 3, 42, 1234, Math.floor(Math.random() * 2 ** 31)];
    for (const seed of seeds) {
      let x = seed;
      const next = (n: number): number => {
        x = (Math.imul(x, 1103515245) + 12345) >>> 0;
        return x % n;
      };
      const seen: number[] = [];
      let t = next(500);
      for (let i = 0; i < 300; i++) {
        seen.push(t);
        t += next(5) === 0 ? 0 : next(400);
      }
      const starts = flashStarts(seen);
      const ctx = `seed=${String(seed)}`;
      for (let i = 1; i < starts.length; i++) {
        expect((starts[i] ?? 0) - (starts[i - 1] ?? 0), ctx).toBeGreaterThanOrEqual(350);
      }
      expect(maxPerSecond(starts), ctx).toBeLessThanOrEqual(3);
      let last = Number.NEGATIVE_INFINITY;
      for (const s of seen) {
        if (s - last >= 350) {
          expect(starts, ctx).toContain(s);
          last = s;
        }
      }
    }
  });

  it('reset 之後下一次命中馬上閃，沒閃過時疊圖是透明的', () => {
    const f = new HitFlash();
    expect(f.alpha(1000)).toBe(0);
    expect(f.hit(1000)).toBe(true);
    expect(f.alpha(1000)).toBe(1);
    expect(f.hit(1100)).toBe(false);
    f.reset();
    expect(f.hit(1100)).toBe(true);
  });

  it('縮放 0.92 → 1', () => {
    expect(hitScale(0)).toBeCloseTo(0.92);
    expect(hitScale(HIT_FLASH_TICKS / 2)).toBeCloseTo(0.96);
    expect(hitScale(HIT_FLASH_TICKS)).toBe(1);
    expect(hitScale(-1)).toBe(1);
  });
});

describe('派彩數字彈跳', () => {
  it('從小彈到最大、過頭回彈，最後停在 1', () => {
    const samples = Array.from({ length: 50 }, (_, i) => popScale(i * 10));
    const peak = Math.max(...samples);
    expect(popScale(0)).toBeLessThan(0.5);
    expect(peak).toBeGreaterThan(1.3);
    // 過頭：最大之後有一段小於 1 的回彈
    expect(Math.min(...samples.slice(samples.indexOf(peak)))).toBeLessThan(0.95);
    expect(popScale(600)).toBe(1);
  });

  it('先往上跳、再慢慢上飄；尾段淡出', () => {
    expect(popRise(0)).toBeCloseTo(0);
    expect(popRise(250)).toBeCloseTo(-26);
    expect(popRise(600)).toBeLessThan(popRise(250));
    expect(floatAlpha(0.5)).toBe(1);
    expect(floatAlpha(1)).toBe(0);
  });
});

describe('大獎（§6：全畫面金色閃光＋震動 6 px，500 ms）', () => {
  it('震幅不超過 6 px，500 ms 後歸零，同一時刻位置固定', () => {
    expect(JACKPOT_MS).toBe(500);
    let max = 0;
    for (let ms = 0; ms < JACKPOT_MS; ms += 4) {
      max = Math.max(max, Math.abs(shakeOffset(ms, 0)), Math.abs(shakeOffset(ms, 1)));
    }
    expect(max).toBeLessThanOrEqual(SHAKE_PX);
    expect(max).toBeGreaterThan(SHAKE_PX * 0.8);
    expect(shakeOffset(JACKPOT_MS, 0)).toBe(0);
    expect(shakeOffset(123, 1)).toBe(shakeOffset(123, 1));
  });

  it('閃光一開始最亮，結束時歸零', () => {
    expect(jackpotFlashAlpha(0)).toBeGreaterThan(jackpotFlashAlpha(250));
    expect(jackpotFlashAlpha(JACKPOT_MS)).toBe(0);
  });
});

describe('翻新貨光暈（§5 每 0.6 秒明滅一次；§8 < 3 Hz）', () => {
  it('一圈 600 ms，約 1.7 Hz', () => {
    const cycleMs = HALO_FRAMES * HALO_FRAME_MS;
    expect(cycleMs).toBe(600);
    expect(1000 / cycleMs).toBeLessThan(3);
    expect(haloFrame(0)).toBe(0);
    expect(haloFrame(cycleMs)).toBe(0);
    expect(haloFrame(HALO_FRAME_MS * 3)).toBe(3);
  });
});
