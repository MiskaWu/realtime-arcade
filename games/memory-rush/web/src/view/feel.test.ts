// 打擊回饋的時間曲線：數字從 art-direction §6（時長、縮放、震幅、分級）與 §8（閃爍 < 3 Hz、減少動態）推出來。
import { describe, expect, it } from 'vitest';
import { BOSS_TICKS, Kind, NUM_KINDS, TICK_MS } from '../shared/rules';
import {
  BADGE_MS,
  BOSS_SHOW_MS,
  BOSS_SKIP_FROM_MS,
  BOSS_WARN_LEAD,
  BOSS_WARN_TAIL,
  BossShow,
  FLASH_BOSS,
  FLASH_NORMAL,
  HALO_FRAMES,
  HALO_FRAME_MS,
  HIT_FLASH_MS,
  HIT_FLASH_TICKS,
  HitFlash,
  PLATE_GLOW_TAIL,
  PlateGlow,
  SHAKE_MS,
  SHAKE_PX,
  badgeAlpha,
  bossWarning,
  flashAlpha,
  flashRule,
  floatAlpha,
  haloFrame,
  hitScale,
  plateGlow,
  popRise,
  popScale,
  shakeOffset,
  warnEnvelope,
} from './feel';
import type { FlashRule } from './feel';

/** 照 scene 的用法：每一次命中在畫面上第一次畫出來的時刻（ms）叫一次 hit()，回傳真的開始閃白的時刻。 */
function flashStarts(seenMs: readonly number[], rule: FlashRule = FLASH_NORMAL): number[] {
  const f = new HitFlash();
  f.useRule(rule);
  return seenMs.filter((t) => f.hit(t));
}

/** 任何 1 秒內最多幾次（以每次開始為起點往後數 1 秒）。 */
function maxPerSecond(starts: readonly number[]): number {
  let max = 0;
  for (const s of starts) max = Math.max(max, starts.filter((t) => t >= s && t < s + 1000).length);
  return max;
}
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

describe('Boss 的命中閃白（§6：面積大，至少隔 500 ms、只疊 35%）', () => {
  it('四人每 50 ms 打一發：相鄰兩次至少隔 500 ms，任何 1 秒內最多 2 次', () => {
    const seen = Array.from({ length: 400 }, (_, i) => i * TICK_MS);
    const starts = flashStarts(seen, FLASH_BOSS);
    expect(starts.length).toBeGreaterThan(10);
    for (let i = 1; i < starts.length; i++) {
      expect((starts[i] ?? 0) - (starts[i - 1] ?? 0)).toBeGreaterThanOrEqual(500);
    }
    expect(maxPerSecond(starts)).toBeLessThanOrEqual(2);
  });

  it('最亮只疊 35%；一般目標第一幀全白', () => {
    const f = new HitFlash();
    f.useRule(FLASH_BOSS);
    expect(f.hit(0)).toBe(true);
    expect(f.alpha(0)).toBeCloseTo(0.35);
    for (let ms = 0; ms < HIT_FLASH_MS; ms += 5) expect(f.alpha(ms)).toBeLessThanOrEqual(0.35);
    f.useRule(FLASH_NORMAL);
    f.reset();
    expect(f.hit(0)).toBe(true);
    expect(f.alpha(0)).toBe(1);
  });

  it('只有顯示卡用 Boss 的規則', () => {
    for (let k = 1; k <= NUM_KINDS; k++) {
      expect(flashRule(k)).toBe(k === Kind.GPUBoss ? FLASH_BOSS : FLASH_NORMAL);
    }
  });
});

describe('Boss 警告（§6：依固定時刻預排，進場前 40 tick 到後 10 tick）', () => {
  it('只看畫面時刻：每個進場 tick 前 40 tick 開始、後 10 tick 結束，其他時刻沒有', () => {
    expect(BOSS_WARN_LEAD).toBe(40);
    expect(BOSS_WARN_TAIL).toBe(10);
    for (const b of BOSS_TICKS) {
      expect(bossWarning(b - BOSS_WARN_LEAD - 0.01)).toBe(-1);
      expect(bossWarning(b - BOSS_WARN_LEAD)).toBe(0);
      expect(bossWarning(b)).toBeCloseTo(0.8);
      expect(bossWarning(b + BOSS_WARN_TAIL - 0.01)).toBeGreaterThan(0.99);
      expect(bossWarning(b + BOSS_WARN_TAIL)).toBe(-1);
    }
    expect(bossWarning(0)).toBe(-1);
    expect(bossWarning(1100)).toBe(-1);
    expect(bossWarning(1800)).toBe(-1);
  });

  it('警告條與壓暗：頭尾各 0.3 秒淡入淡出，中間停住；壓暗最多 30%', () => {
    expect(warnEnvelope(-1)).toBe(0);
    expect(warnEnvelope(0)).toBe(0);
    expect(warnEnvelope(0.06)).toBeCloseTo(0.5);
    expect(warnEnvelope(0.5)).toBe(1);
    expect(warnEnvelope(0.97)).toBeCloseTo(0.25);
    expect(warnEnvelope(1)).toBe(0);
  });
});

describe('自己打下 Boss 的滿版（§6：壓暗 45%、只暗一次、2.5 秒；1 秒後按開火略過）', () => {
  it('200 ms 內暗下，1.9 秒起淡回，2.5 秒全亮；中間不會再暗第二次', () => {
    const b = new BossShow();
    expect(b.dim(0)).toBe(0);
    b.start(1000);
    expect(b.active(1000)).toBe(true);
    expect(b.dim(1100)).toBeCloseTo(0.225);
    expect(b.dim(1200)).toBeCloseTo(0.45);
    expect(b.dim(2800)).toBeCloseTo(0.45);
    expect(b.dim(1000 + BOSS_SHOW_MS)).toBe(0);
    expect(b.active(1000 + BOSS_SHOW_MS)).toBe(false);
    // 暗到底之後只會一路變亮：一次變暗、一次變亮，算一次閃光
    let prev = b.dim(1200);
    for (let ms = 1200; ms <= 1000 + BOSS_SHOW_MS; ms += 10) {
      expect(b.dim(ms)).toBeLessThanOrEqual(prev + 1e-12);
      prev = b.dim(ms);
    }
  });

  it('大字和壓暗一起出現、一起收掉', () => {
    const b = new BossShow();
    b.start(0);
    expect(b.textAlpha(0)).toBe(0);
    expect(b.textAlpha(150)).toBe(1);
    expect(b.textAlpha(2000)).toBe(1);
    expect(b.textAlpha(BOSS_SHOW_MS)).toBe(0);
  });

  it('開頭 1 秒內連點開火不收掉，也不會記著等到 1 秒再收：和沒按過一模一樣', () => {
    expect(BOSS_SKIP_FROM_MS).toBe(1000);
    const pressed = new BossShow();
    const untouched = new BossShow();
    pressed.start(1000);
    untouched.start(1000);
    for (let ms = 1000; ms < 1000 + BOSS_SKIP_FROM_MS; ms += 111) pressed.skip(ms);
    pressed.skip(999 + BOSS_SKIP_FROM_MS);
    for (let ms = 1000; ms <= 1000 + BOSS_SHOW_MS; ms += 10) {
      expect(pressed.dim(ms)).toBe(untouched.dim(ms));
      expect(pressed.textAlpha(ms)).toBe(untouched.textAlpha(ms));
    }
  });

  it('1 秒後的下一次開火才略過：150 ms 內壓暗與大字歸零，之後不再出現；沒在演時按不影響', () => {
    const b = new BossShow();
    b.skip(0);
    b.start(1000);
    b.skip(1600); // 還在開頭 1 秒內，不算
    b.skip(2000);
    expect(b.dim(2000)).toBeCloseTo(0.45);
    expect(b.dim(2075)).toBeLessThan(0.45);
    expect(b.dim(2150)).toBe(0);
    expect(b.textAlpha(2150)).toBe(0);
    expect(b.active(2150)).toBe(false);
    expect(b.dim(2500)).toBe(0);
    // 再按一次不會讓它重來
    b.skip(2300);
    expect(b.dim(2300)).toBe(0);
  });

  it('reset（重連、新的一局、分頁回來）直接收掉，不補播', () => {
    const b = new BossShow();
    b.start(0);
    b.reset();
    expect(b.active(100)).toBe(false);
    expect(b.dim(500)).toBe(0);
  });
});

describe('震動（§6：只在自己打下 Boss；§8 減少動態不震）', () => {
  it('震幅不超過 6 px，500 ms 後歸零，同一時刻位置固定', () => {
    expect(SHAKE_MS).toBe(500);
    let max = 0;
    for (let ms = 0; ms < SHAKE_MS; ms += 4) {
      max = Math.max(max, Math.abs(shakeOffset(ms, 0)), Math.abs(shakeOffset(ms, 1)));
    }
    expect(max).toBeLessThanOrEqual(SHAKE_PX);
    expect(max).toBeGreaterThan(SHAKE_PX * 0.8);
    expect(shakeOffset(SHAKE_MS, 0)).toBe(0);
    expect(shakeOffset(-1, 0)).toBe(0);
    expect(shakeOffset(123, 1)).toBe(shakeOffset(123, 1));
  });
});

describe('名牌亮起與座位提示', () => {
  it('名牌在第一枚金幣到之前不亮，到齊後 PLATE_GLOW_TAIL tick 內淡掉', () => {
    expect(plateGlow(9.99, 10, 20)).toBe(0);
    expect(plateGlow(10, 10, 20)).toBe(1);
    expect(plateGlow(20, 10, 20)).toBe(1);
    expect(plateGlow(20 + PLATE_GLOW_TAIL / 2, 10, 20)).toBeCloseTo(0.5);
    expect(plateGlow(20 + PLATE_GLOW_TAIL, 10, 20)).toBe(0);
  });

  it('連續擊破：後一次的金幣還沒到，不會蓋掉前一次的亮起；空檔不亮', () => {
    const g = new PlateGlow();
    g.add(12, 14); // 記憶卡在 tick 0 擊破
    g.add(34, 53); // Boss 在 tick 10 擊破，金幣晚很多才到
    expect(g.alpha(11)).toBe(0);
    expect(g.alpha(13)).toBe(1);
    expect(g.alpha(14 + PLATE_GLOW_TAIL / 2)).toBeCloseTo(0.5);
    expect(g.alpha(25)).toBe(0);
    expect(g.alpha(40)).toBe(1);
    expect(g.alpha(53 + PLATE_GLOW_TAIL)).toBe(0);
  });

  it('亮起重疊時取亮的那一段；reset 之後不亮', () => {
    const g = new PlateGlow();
    g.add(10, 12);
    g.add(14, 20);
    expect(g.alpha(13)).toBeCloseTo(1 - 1 / PLATE_GLOW_TAIL);
    expect(g.alpha(15)).toBe(1);
    g.reset();
    expect(g.alpha(16)).toBe(0);
  });

  it('別人的大獎提示：淡入、停住、1.6 秒內淡掉', () => {
    expect(BADGE_MS).toBe(1600);
    expect(badgeAlpha(-1)).toBe(0);
    expect(badgeAlpha(0)).toBe(0);
    expect(badgeAlpha(150)).toBe(1);
    expect(badgeAlpha(1000)).toBe(1);
    expect(badgeAlpha(BADGE_MS)).toBe(0);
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
