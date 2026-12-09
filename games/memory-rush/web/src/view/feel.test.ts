// 打擊回饋的時間曲線：數字從 art-direction §6（時長、縮放、震幅）與 §8（閃爍 < 3 Hz）推出來。
import { describe, expect, it } from 'vitest';
import { TICK_MS } from '../shared/rules';
import {
  HALO_FRAMES,
  HALO_FRAME_MS,
  HIT_FLASH_TICKS,
  JACKPOT_MS,
  SHAKE_PX,
  ScreenFlash,
  canFlash,
  flashAlpha,
  floatAlpha,
  haloFrame,
  hitScale,
  jackpotFlashAlpha,
  popRise,
  popScale,
  shakeOffset,
} from './feel';

/** 用 scene 的規則模擬：每一次命中，距離上次閃白夠久才開始新的一次閃白。 */
function flashStarts(hitTicks: readonly number[]): number[] {
  const starts: number[] = [];
  let last = Number.NEGATIVE_INFINITY;
  for (const t of hitTicks) {
    if (canFlash(t - last)) {
      starts.push(t);
      last = t;
    }
  }
  return starts;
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
  it('閃白長 120 ms，第一幀全白，結束時歸零', () => {
    expect(HIT_FLASH_TICKS * TICK_MS).toBe(120);
    expect(flashAlpha(0)).toBe(1);
    expect(flashAlpha(0.3)).toBe(1);
    expect(flashAlpha(1)).toBeGreaterThan(0);
    expect(flashAlpha(1)).toBeLessThan(1);
    expect(flashAlpha(HIT_FLASH_TICKS)).toBe(0);
    expect(flashAlpha(-0.1)).toBe(0);
  });

  it('每個 tick 都被打中（四人連射同一隻），閃白頻率仍低於 3 Hz', () => {
    const hits = Array.from({ length: 400 }, (_, i) => i);
    const starts = flashStarts(hits);
    const seconds = (hits.length * TICK_MS) / 1000;
    expect(starts.length / seconds).toBeLessThan(3);
    for (let i = 1; i < starts.length; i++) {
      const gapMs = ((starts[i] ?? 0) - (starts[i - 1] ?? 0)) * TICK_MS;
      expect(1000 / gapMs).toBeLessThan(3);
    }
  });

  it('單發連射（233 ms 一發）時，每隔一發閃一次以內', () => {
    const hits = Array.from({ length: 20 }, (_, i) => (i * 233) / TICK_MS);
    const starts = flashStarts(hits);
    expect(starts.length).toBeGreaterThanOrEqual(10);
    expect(starts.length).toBeLessThan(hits.length);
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
