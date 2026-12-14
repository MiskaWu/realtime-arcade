// 扳機（art-direction §8、netcode §6 第 1 步）：按住連射、冷卻中的點擊補開一發、條件不對就停。
// 以假時間逐幀模擬 Game：每幀 poll 一次，開火走 Predictor 的預檢與建立（不含網路）。
import fc from 'fast-check';
import { describe, expect, it } from 'vitest';
import { FIRE_COOLDOWN, Phase, RejectReason, TICK_MS } from '../shared/rules';
import { FIRE_SPACING_MS } from './fire-spacing';
import { Predictor } from './predict';
import { Trigger, TriggerSource } from './trigger';

const FRAME_MS = 1000 / 60;
const SEAT = 0;
const ANGLE = 3072;
/** 按下到開火最久等多久：冷卻剩下的時間，加上等到下一幀。 */
const MAX_WAIT_MS = FIRE_SPACING_MS + FRAME_MS;

class Rig {
  readonly predictor = new Predictor();
  readonly trigger = new Trigger();
  phase: number = Phase.Playing;
  chips = 1000;
  bet = 1;
  /** 模擬連線不在：預檢通過也送不出去（Game.requestFire 回傳 0）。 */
  offline = false;
  now = 0;
  readonly shots: number[] = [];
  /** 每次嘗試開火的回傳值（client_seq、−RejectReason 或 0）。 */
  readonly attempts: number[] = [];

  private readonly attempt = (): number => {
    const r = this.fire();
    this.attempts.push(r);
    return r;
  };

  private fire(): number {
    const pre = this.predictor.precheck({
      phase: this.phase,
      seat: SEAT,
      angle: ANGLE,
      bet: this.bet,
      spendableChips: this.chips - this.predictor.pendingBets(),
      now: this.now,
    });
    if (pre !== 0) return -pre;
    if (this.offline) return 0;
    const p = this.predictor.create(this.now, SEAT, ANGLE, this.bet, 0, 200);
    this.shots.push(this.now);
    return p.clientSeq;
  }

  poll(): number {
    return this.trigger.poll(this.now, this.predictor.readyAt(), this.attempt);
  }

  /** 按下：和 Game 一樣，按下的當下就 poll 一次。 */
  press(src: TriggerSource = TriggerSource.Pointer): number {
    this.trigger.press(src);
    return this.poll();
  }

  release(src: TriggerSource = TriggerSource.Pointer): void {
    this.trigger.release(src);
  }

  /** 點一下：按下、立刻放開。 */
  click(): void {
    this.press();
    this.release();
  }

  /** 逐幀走到 t：幀落在 FRAME_MS 的整數倍，每幀 poll 一次。 */
  runUntil(t: number): void {
    for (let k = Math.floor(this.now / FRAME_MS) + 1; k * FRAME_MS <= t; k++) {
      this.now = k * FRAME_MS;
      this.poll();
    }
    this.now = t;
  }

  gaps(): number[] {
    return this.shots.slice(1).map((s, i) => s - (this.shots[i] ?? 0));
  }
}

describe('按住連射', () => {
  it('按下當下開第一發；按住期間每次冷卻一到再開一發，1 秒 5 發', () => {
    const r = new Rig();
    expect(r.press()).toBeGreaterThan(0);
    expect(r.shots).toEqual([0]);
    r.runUntil(1000);
    expect(r.shots).toHaveLength(5);
    for (const g of r.gaps()) {
      // 伺服器的冷卻是 4 tick：本地間隔不能比它短，也不能比本地冷卻多等超過一幀
      expect(g).toBeGreaterThanOrEqual(FIRE_COOLDOWN * TICK_MS);
      expect(g).toBeGreaterThanOrEqual(FIRE_SPACING_MS);
      expect(g).toBeLessThanOrEqual(MAX_WAIT_MS);
    }
  });

  it('按住 3 秒：間隔一路穩定，不會越拖越慢', () => {
    const r = new Rig();
    r.press();
    r.runUntil(3000);
    expect(r.shots.length).toBeGreaterThanOrEqual(Math.floor(3000 / MAX_WAIT_MS) + 1);
    for (const g of r.gaps()) expect(g).toBeLessThanOrEqual(MAX_WAIT_MS);
  });

  it('放開就停', () => {
    const r = new Rig();
    r.press();
    r.runUntil(500);
    const n = r.shots.length;
    expect(n).toBe(3);
    r.release();
    r.runUntil(3000);
    expect(r.shots).toHaveLength(n);
  });

  it('伺服器以冷卻退回後，從退回的時間重新計時再接著連射', () => {
    const r = new Rig();
    r.press();
    r.runUntil(100);
    r.predictor.reject(1, RejectReason.RateLimited, 100);
    r.runUntil(1000);
    expect(r.shots[1]).toBeGreaterThanOrEqual(100 + FIRE_SPACING_MS);
    expect(r.shots.length).toBeGreaterThanOrEqual(4);
  });
});

describe('冷卻中的點擊', () => {
  it('冷卻中點 3 下只補開 1 發，在冷卻一到的那一幀', () => {
    const r = new Rig();
    r.click();
    for (const t of [40, 80, 120]) {
      r.runUntil(t);
      r.click();
    }
    r.runUntil(2000);
    expect(r.shots).toHaveLength(2);
    expect(r.shots[1]).toBeGreaterThanOrEqual(FIRE_SPACING_MS);
    expect(r.shots[1]).toBeLessThanOrEqual(MAX_WAIT_MS);
  });

  it('一秒點 10 下：1 秒內打出 5 發，最後一下也有回應', () => {
    const r = new Rig();
    for (let i = 0; i < 10; i++) {
      r.runUntil(i * 100);
      r.click();
    }
    r.runUntil(1000);
    expect(r.shots).toHaveLength(5);
    r.runUntil(3000);
    // 最後一下（900 ms）在冷卻加一幀內有一發；記住的最多一發，不會事後連開好幾發
    expect(r.shots.some((s) => s >= 900 && s <= 900 + MAX_WAIT_MS)).toBe(true);
    expect(r.shots.length).toBeLessThanOrEqual(6);
    for (const g of r.gaps()) expect(g).toBeGreaterThanOrEqual(FIRE_SPACING_MS);
  });

  it('任意按放序列：每一下都在冷卻加一幀內有一發；沒按著也沒剛按過就不開；間隔不小於冷卻（性質）', () => {
    const ev = fc.record({
      dt: fc.integer({ min: 0, max: 400 }),
      src: fc.constantFrom(TriggerSource.Pointer, TriggerSource.Key),
      down: fc.boolean(),
    });
    const prop = fc.property(fc.array(ev, { minLength: 1, maxLength: 40 }), (list) => {
      const r = new Rig();
      const presses: number[] = [];
      /** 每段「有來源按著」的區間。 */
      const heldSpans: [number, number][] = [];
      const downAt = new Map<TriggerSource, number>();
      let t = 0;
      for (const e of list) {
        t += e.dt;
        r.runUntil(t);
        if (e.down) {
          if (!downAt.has(e.src)) downAt.set(e.src, t);
          presses.push(t);
          r.press(e.src);
        } else {
          const d = downAt.get(e.src);
          if (d !== undefined) heldSpans.push([d, t]);
          downAt.delete(e.src);
          r.release(e.src);
        }
      }
      const end = t + 2000;
      r.runUntil(end);
      for (const d of downAt.values()) heldSpans.push([d, end]);

      for (const g of r.gaps()) expect(g).toBeGreaterThanOrEqual(FIRE_SPACING_MS);
      for (const p of presses) {
        expect(r.shots.some((s) => s >= p && s <= p + MAX_WAIT_MS)).toBe(true);
      }
      for (const s of r.shots) {
        const held = heldSpans.some(([a, b]) => s >= a && s <= b);
        const recent = presses.some((p) => s >= p && s <= p + MAX_WAIT_MS);
        expect(held || recent).toBe(true);
      }
    });
    // 固定種子清單加一輪隨機種子（失敗時 fast-check 會印出種子）
    for (const seed of [1, 42, 20261209]) fc.assert(prop, { seed, numRuns: 200 });
    fc.assert(prop, { numRuns: 200 });
  });
});

describe('條件不對就停', () => {
  it('籌碼不夠：只試一次、不每幀重試；籌碼回來也要重新按下', () => {
    const r = new Rig();
    r.chips = 3;
    r.press();
    r.runUntil(2000);
    expect(r.shots).toHaveLength(3);
    // 3 發成功 + 1 次被擋，之後不再嘗試
    expect(r.attempts).toHaveLength(4);
    expect(r.attempts.at(-1)).toBe(-RejectReason.InsufficientChips);
    r.chips += 10;
    r.runUntil(4000);
    expect(r.shots).toHaveLength(3);
    expect(r.attempts).toHaveLength(4);
    r.release();
    r.press();
    expect(r.shots).toHaveLength(4);
  });

  it('不在對局中：按下不開也不記住；開局後要重新按下', () => {
    const r = new Rig();
    r.phase = Phase.Countdown;
    expect(r.press()).toBe(-RejectReason.NotPlaying);
    r.runUntil(100);
    r.phase = Phase.Playing;
    r.runUntil(2000);
    expect(r.shots).toHaveLength(0);
    expect(r.attempts).toHaveLength(1);
    r.release();
    r.press();
    expect(r.shots).toEqual([2000]);
  });

  it('冷卻中按下、冷卻到時對局已結束：補的那一發不開，也不重試', () => {
    const r = new Rig();
    r.click();
    r.runUntil(50);
    r.click();
    r.phase = Phase.Settling;
    r.runUntil(2000);
    expect(r.shots).toEqual([0]);
    expect(r.attempts.at(-1)).toBe(-RejectReason.NotPlaying);
    expect(r.attempts).toHaveLength(2);
  });

  it('送不出去（連線不在）：只試一次就停', () => {
    const r = new Rig();
    r.offline = true;
    expect(r.press()).toBe(0);
    r.runUntil(2000);
    expect(r.attempts).toEqual([0]);
  });
});

describe('兩個來源', () => {
  it('滑鼠與空白鍵都按著時，放開其中一個照樣連射；兩個都放開才停', () => {
    const r = new Rig();
    r.press(TriggerSource.Pointer);
    r.runUntil(50);
    r.press(TriggerSource.Key);
    r.runUntil(300);
    r.release(TriggerSource.Pointer);
    r.runUntil(1000);
    expect(r.shots).toHaveLength(5);
    r.release(TriggerSource.Key);
    r.runUntil(3000);
    expect(r.shots).toHaveLength(5);
  });

  it('全部放開（視窗失焦）：連記住的那一發也丟掉', () => {
    const r = new Rig();
    r.press();
    r.runUntil(50);
    r.press(TriggerSource.Key);
    r.trigger.releaseAll();
    r.runUntil(3000);
    expect(r.shots).toEqual([0]);
  });
});

describe('靜下來（idle）：按著的都放開、記住的那一發也開完或丟掉（lessons L-902）', () => {
  it('一開始是靜的；按住時不是；放開且沒有記住的那一發才是', () => {
    const r = new Rig();
    expect(r.trigger.idle).toBe(true);
    r.press();
    expect(r.trigger.idle).toBe(false);
    r.runUntil(300);
    r.release();
    expect(r.trigger.idle).toBe(true);
  });

  it('冷卻中點一下：放開了還不靜，補開的那一發開出去才靜；之後不會再開', () => {
    const r = new Rig();
    r.click();
    r.runUntil(40);
    r.click();
    expect(r.trigger.idle).toBe(false);
    while (!r.trigger.idle) r.runUntil(r.now + FRAME_MS);
    const n = r.shots.length;
    expect(n).toBe(2);
    r.runUntil(r.now + 3000);
    expect(r.shots).toHaveLength(n);
  });

  it('被擋下（籌碼不夠）：手指還按著也算靜，因為不重新按就不會再開', () => {
    const r = new Rig();
    r.chips = 0;
    r.press();
    expect(r.shots).toEqual([]);
    expect(r.trigger.idle).toBe(true);
  });

  it('全部放開：連記住的那一發也丟掉，立刻是靜的', () => {
    const r = new Rig();
    r.click();
    r.runUntil(40);
    r.press();
    r.trigger.releaseAll();
    expect(r.trigger.idle).toBe(true);
  });
});
