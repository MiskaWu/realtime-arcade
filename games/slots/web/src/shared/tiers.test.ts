// 慶祝的分級（game-rules §12.3，驗收 c-slots-fx F1–F3）：贏分不超過總押注不慶祝（打平也是回收），
// 超過才依各款的門檻分中獎、大獎、巨獎、頂級。門檻只寫在規格的表與各款的呈現資料，兩邊由這裡對齊。
import { describe, expect, test } from 'vitest';
import type { TitleView } from './domain';
import { outcome, tierOf } from './tiers';
import { NEON_GEODE } from './titles/neon-geode';
import { NEON_GLACIER } from './titles/neon-glacier';
import { NEON_HIVE } from './titles/neon-hive';
import { NEON_ORCHARD } from './titles/neon-orchard';
import { NEON_QUARRY } from './titles/neon-quarry';

// 套件外的文件用 import.meta.glob 讀（和 title.test.ts 讀款式資料同一個做法）
const docs = import.meta.glob<string>(
  ['../../../docs/spec/game-rules.md', '../../../titles/*/math-report.md'],
  {
    query: '?raw',
    import: 'default',
    eager: true,
  },
);
const spec = docs['../../../docs/spec/game-rules.md'] ?? '';

const TITLES: readonly (readonly [TitleView, string])[] = [
  NEON_ORCHARD,
  NEON_QUARRY,
  NEON_GEODE,
  NEON_GLACIER,
  NEON_HIVE,
].map((t) => [t, docs[`../../../titles/${t.id}/math-report.md`] ?? ''] as const);

describe('回收或中獎（§12.3：贏分 > 總押注才是中獎，打平也是回收）', () => {
  test.each([
    [0, 50, 'none'],
    [1, 50, 'return'],
    [49, 50, 'return'],
    [50, 50, 'return'],
    [51, 50, 'win'],
    [5000, 50, 'win'],
  ] as const)('贏分 %i、總押注 %i：%s', (win, bet, want) => {
    expect(outcome(win, bet)).toBe(want);
  });
});

describe('各款的門檻（§12.3 的表）', () => {
  /** 規格表裡這一款那一列的大獎、巨獎、頂級。 */
  function specRow(t: TitleView): number[] {
    const row = spec.split('\n').find((l) => l.trim().startsWith('| 第') && l.includes(t.name));
    expect(row, `§12.3 的門檻表要有「${t.name}」那一列`).toBeDefined();
    return (row ?? '')
      .split('|')
      .slice(2, 5)
      .map((c) => Number(c.trim()));
  }

  /** 數學報告裡每個版本的最大贏分（總押注的倍數）。 */
  function maxWins(report: string): number[] {
    const row = /^\| 最大(?:整局)?贏分 \|(.*)$/m.exec(report)?.[1] ?? '';
    return [...row.matchAll(/= ([\d.]+) 總押注/g)].map((m) => Number(m[1]));
  }

  test.each(TITLES.map(([t, r]) => [t.name, t, r] as const))(
    '%s：呈現資料和規格表相同；門檻遞增、頂級小於每個版本的最大贏分',
    (_, t, report) => {
      expect([t.fx.big, t.fx.mega, t.fx.top]).toEqual(specRow(t));
      expect(t.fx.big).toBeGreaterThan(1);
      expect(t.fx.mega).toBeGreaterThan(t.fx.big);
      expect(t.fx.top).toBeGreaterThan(t.fx.mega);
      const max = maxWins(report);
      expect(max.length, '數學報告要寫最大贏分').toBeGreaterThan(0);
      for (const m of max) expect(t.fx.top).toBeLessThan(m);
    },
  );

  test.each(TITLES.map(([t]) => [t.name, t] as const))(
    '%s：剛好到門檻就是那一級，差 1 分是前一級；不超過總押注沒有級',
    (_, t) => {
      const bet = 25;
      const { big, mega, top } = t.fx;
      expect(tierOf(t.fx, bet, bet)).toBeNull();
      expect(tierOf(t.fx, bet + 1, bet)).toBe('win');
      expect(tierOf(t.fx, big * bet - 1, bet)).toBe('win');
      expect(tierOf(t.fx, big * bet, bet)).toBe('big');
      expect(tierOf(t.fx, mega * bet - 1, bet)).toBe('big');
      expect(tierOf(t.fx, mega * bet, bet)).toBe('mega');
      expect(tierOf(t.fx, top * bet - 1, bet)).toBe('mega');
      expect(tierOf(t.fx, top * bet, bet)).toBe('top');
    },
  );

  test('主題角色只有第三款，從巨獎起（§12.3「主題角色切入」）', () => {
    expect(TITLES.map(([t]) => [t.id, t.fx.cutin ?? null])).toEqual([
      ['neon-orchard', null],
      ['neon-quarry', null],
      ['neon-geode', 'mega'],
      ['neon-glacier', null],
      ['neon-hive', null],
    ]);
  });
});
