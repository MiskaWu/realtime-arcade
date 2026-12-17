// 擊破演出的計畫與金幣路徑（art-direction §6、§6.1、§8）：誰打的、哪一級、真假、減少動態，決定演什麼。
import { describe, expect, it } from 'vitest';
import { KILL_TIERS, killTier } from '../state/celebrate';
import { OTHER_ALPHA, OTHER_SCALE, coinPos, killShow, newCoinPath } from './show';

const MINE = { mine: true, fake: false, reducedMotion: false };
const OTHER = { mine: false, fake: false, reducedMotion: false };

describe('擊破演出計畫', () => {
  it('自己的擊破照級數全演：金幣與圓環跟著級數、倍率字從第 3 級、名牌亮、沒有座位提示；只有 Boss 滿版加震動', () => {
    const plans = KILL_TIERS.map((t) => killShow(t, MINE));
    expect(plans.map((p) => p.coins)).toEqual(KILL_TIERS.map((t) => t.coins));
    expect(plans.map((p) => p.rings)).toEqual(KILL_TIERS.map((t) => t.rings));
    expect(plans.map((p) => p.multText)).toEqual([false, false, true, true, true]);
    expect(plans.map((p) => p.fullscreen)).toEqual([false, false, false, false, true]);
    expect(plans.map((p) => p.shake)).toEqual([false, false, false, false, true]);
    for (const p of plans) {
      expect(p.plateGlow).toBe(true);
      expect(p.seatBadge).toBe(false);
      expect(p.alpha).toBe(1);
      expect(p.textScale).toBe(1);
      expect(p.particles).toBe(true);
      expect(p.pop).toBe(true);
    }
  });

  it('別人的擊破：透明度 60%、文字 70%；大獎（≥ 30x，含 Boss）只在他的座位區提示，不滿版、不震', () => {
    expect(OTHER_ALPHA).toBe(0.6);
    expect(OTHER_SCALE).toBe(0.7);
    const plans = KILL_TIERS.map((t) => killShow(t, OTHER));
    expect(plans.map((p) => p.seatBadge)).toEqual([false, false, false, true, true]);
    // 倍率只寫一次：大獎寫在座位提示裡，擊殺點不放倍率字
    expect(plans.map((p) => p.multText)).toEqual([false, false, true, false, false]);
    for (const p of plans) {
      expect(p.fullscreen).toBe(false);
      expect(p.shake).toBe(false);
      expect(p.alpha).toBe(OTHER_ALPHA);
      expect(p.textScale).toBe(OTHER_SCALE);
      expect(p.plateGlow).toBe(true);
    }
    // 金幣照樣飛向他自己的名牌（金幣方向就是歸屬）
    expect(plans.map((p) => p.coins)).toEqual(KILL_TIERS.map((t) => t.coins));
  });

  it('翻新貨假貨不慶祝：不噴金幣、沒有倍率字與金圈、名牌不亮、不提示、不滿版', () => {
    for (const mine of [true, false]) {
      const p = killShow(killTier(30), { mine, fake: true, reducedMotion: false });
      expect(p.coins).toBe(0);
      expect(p.multText).toBe(false);
      expect(p.gold).toBe(false);
      expect(p.plateGlow).toBe(false);
      expect(p.seatBadge).toBe(false);
      expect(p.fullscreen).toBe(false);
      expect(p.shake).toBe(false);
    }
  });

  it('減少動態：不震、不噴粒子（碎屑、火花、金幣、圓環），文字不彈跳；倍率字、名牌亮起、滿版壓暗、座位提示照樣淡入淡出', () => {
    for (const mine of [true, false]) {
      for (const t of KILL_TIERS) {
        const p = killShow(t, { mine, fake: false, reducedMotion: true });
        expect(p.particles).toBe(false);
        expect(p.coins).toBe(0);
        expect(p.rings).toBe(0);
        expect(p.shake).toBe(false);
        expect(p.pop).toBe(false);
        const full = killShow(t, { mine, fake: false, reducedMotion: false });
        expect(p.multText).toBe(full.multText);
        expect(p.plateGlow).toBe(full.plateGlow);
        expect(p.fullscreen).toBe(full.fullscreen);
        expect(p.seatBadge).toBe(full.seatBadge);
      }
    }
  });
});

describe('金幣路徑（和名牌加分同一條時間線）', () => {
  const tier = killTier(30);
  const out = { x: 0, y: 0 };

  it('擊殺前看不到；先散開停住，再飛向名牌；到達的那一刻消失（名牌同時加上這一份）', () => {
    const c = newCoinPath();
    c.reset(100, tier, 3, 12, 500, 300, 380, 860);
    expect(coinPos(c, 99.9, out)).toBe(false);
    expect(coinPos(c, 100, out)).toBe(true);
    expect(out).toEqual({ x: 500, y: 300 });
    // 散開後停在擊殺點附近（不超過 40 px），還沒開始飛
    expect(coinPos(c, c.go - 0.01, out)).toBe(true);
    expect(Math.hypot(out.x - 500, out.y - 300)).toBeLessThanOrEqual(40);
    expect(Math.hypot(out.x - 500, out.y - 300)).toBeGreaterThan(10);
    // 快到時貼近名牌
    expect(coinPos(c, c.arrive - 0.05, out)).toBe(true);
    expect(Math.hypot(out.x - 380, out.y - 860)).toBeLessThan(5);
    expect(coinPos(c, c.arrive, out)).toBe(false);
    expect(c.go).toBeCloseTo(100 + 6 + 3, 9);
    expect(c.arrive).toBeCloseTo(100 + 6 + 9 + 3, 9);
  });

  it('Boss 的金幣往上噴', () => {
    const boss = killTier(100);
    const c = newCoinPath();
    c.reset(0, boss, 0, 28, 800, 400, 380, 860);
    expect(coinPos(c, 4, out)).toBe(true);
    expect(out.y).toBeLessThan(400);
  });
});
