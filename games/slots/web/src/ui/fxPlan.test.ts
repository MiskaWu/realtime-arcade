// 慶祝的演出計畫（game-rules §12.3、§16，驗收 c-slots-fx F2、F4、F6、F7、F14）：計畫只由款式、總贏分、總押注與
// 「減少動態、接管的流程」決定，畫面層照計畫演；時間由呼叫端給，這裡不碰時鐘與 DOM。
import { describe, expect, test } from 'vitest';
import type { TitleView } from '../shared/domain';
import { NEON_GEODE } from '../shared/titles/neon-geode';
import { NEON_GLACIER } from '../shared/titles/neon-glacier';
import { NEON_HIVE } from '../shared/titles/neon-hive';
import { NEON_ORCHARD } from '../shared/titles/neon-orchard';
import { NEON_QUARRY } from '../shared/titles/neon-quarry';
import { fxPlan, skipStep, tierAt, timesText, unrevealedAt, valueAt } from './fxPlan';
import type { FxPlan } from './fxPlan';

const TITLES = [NEON_ORCHARD, NEON_QUARRY, NEON_GEODE, NEON_GLACIER, NEON_HIVE];
const BET = 25;
const LIVE = { still: false, takeover: false };
const STILL = { still: true, takeover: false };
const TAKEOVER = { still: false, takeover: true };

function plan(t: TitleView, win: number, o = LIVE): FxPlan {
  const p = fxPlan(t, win, BET, o);
  if (p === null) throw new Error(`${t.id} 贏 ${String(win)} 應該要慶祝`);
  return p;
}

/** 四級各取一個贏分：剛超過總押注、剛到大獎、剛到巨獎、各款的最大贏分附近（頂級）。 */
const wins = (t: TitleView): readonly (readonly [string, number])[] => [
  ['win', BET + 1],
  ['big', t.fx.big * BET],
  ['mega', t.fx.mega * BET],
  ['top', t.fx.top * BET + 777],
];

describe('不超過總押注不慶祝（F1）', () => {
  test.each(TITLES.map((t) => [t.name, t] as const))('%s：0、回收、打平都沒有計畫', (_, t) => {
    for (const win of [0, 1, BET - 1, BET]) {
      expect(fxPlan(t, win, BET, LIVE)).toBeNull();
      expect(fxPlan(t, win, BET, STILL)).toBeNull();
      expect(fxPlan(t, win, BET, TAKEOVER)).toBeNull();
    }
  });
});

describe('分級與跑分時間（F2）', () => {
  test.each(TITLES.map((t) => [t.name, t] as const))(
    '%s：中獎 1.5 秒、贏分欄跑分；大獎 3.6、巨獎 6、頂級 10 秒，看板跑分、贏分欄等看板跑完才寫',
    (_, t) => {
      const got = wins(t).map(([, win]) => {
        const p = plan(t, win);
        return [p.tier, p.countMs, p.board, p.panel];
      });
      expect(got).toEqual([
        ['win', 1500, false, 'count'],
        ['big', 3600, true, 'after'],
        ['mega', 6000, true, 'after'],
        ['top', 10000, true, 'after'],
      ]);
    },
  );

  test.each(TITLES.flatMap((t) => wins(t).map(([tier, win]) => [t.name, tier, t, win] as const)))(
    '%s %s：從 0 跑起、不回頭、不超過總贏分，跑完剛好是總贏分',
    (_, __, t, win) => {
      const p = plan(t, win);
      expect(valueAt(p, 0)).toBe(0);
      let last = 0;
      for (let ms = 0; ms <= p.countMs + 500; ms += 16) {
        const v = valueAt(p, ms);
        expect(v).toBeGreaterThanOrEqual(last);
        expect(v).toBeLessThanOrEqual(win);
        expect(Number.isInteger(v)).toBe(true);
        last = v;
      }
      expect(valueAt(p, p.countMs)).toBe(win);
    },
  );

  test('看板在跨過門檻的那一刻升級：0.8 秒大獎、4.3 秒巨獎、7.8 秒頂級', () => {
    const p = plan(NEON_GEODE, 2430 * BET);
    const at = (ms: number) => tierAt(p, ms);
    expect([at(0), at(799), at(800), at(4299), at(4300), at(7799), at(7800), at(10000)]).toEqual([
      'win',
      'win',
      'big',
      'big',
      'mega',
      'mega',
      'top',
      'top',
    ]);
  });

  test('倍數照目前跑到的數字，無條件捨去', () => {
    const p = plan(NEON_GEODE, 1075);
    expect(timesText(valueAt(p, p.countMs), BET)).toBe('43 倍押注');
    expect(timesText(0, BET)).toBe('0 倍押注');
  });

  test('晶屑在跨過每一級時噴一次，級越高越多', () => {
    const p = plan(NEON_QUARRY, NEON_QUARRY.fx.top * BET);
    expect(p.bursts.map((b) => b.at)).toEqual([800, 4300, 7800]);
    const n = p.bursts.map((b) => b.count);
    expect(n[0]).toBeLessThan(n[1] ?? 0);
    expect(n[1]).toBeLessThan(n[2] ?? 0);
    expect(plan(NEON_QUARRY, NEON_QUARRY.fx.big * BET).bursts.map((b) => b.at)).toEqual([800]);
    expect(plan(NEON_QUARRY, BET + 1).bursts).toEqual([]);
  });
});

describe('略過（F4）：第一下跳到最後，第二下收掉', () => {
  test('跑分中是「跳到最後」，跑完之後是「收掉」', () => {
    const p = plan(NEON_HIVE, NEON_HIVE.fx.mega * BET);
    expect(skipStep(p, 0)).toBe('jump');
    expect(skipStep(p, p.countMs - 1)).toBe('jump');
    expect(skipStep(p, p.countMs)).toBe('close');
    expect(skipStep(p, p.countMs + 99_999)).toBe('close');
  });

  test('減少動態時一開始就是最後的數字，略過一下就收掉', () => {
    const p = plan(NEON_HIVE, NEON_HIVE.fx.mega * BET, STILL);
    expect(skipStep(p, 0)).toBe('close');
  });
});

describe('主題角色切入（F6）', () => {
  test.each([
    [NEON_GEODE, 'big', false],
    [NEON_GEODE, 'mega', true],
    [NEON_GEODE, 'top', true],
    ...TITLES.filter((t) => t !== NEON_GEODE).flatMap((t) => [
      [t, 'mega', false] as const,
      [t, 'top', false] as const,
    ]),
  ] as const)('%s %s：有角色 %s', (t, tier, want) => {
    const win = wins(t).find(([k]) => k === tier)?.[1] ?? 0;
    expect(plan(t, win).cutin !== null).toBe(want);
  });

  test('鎚落在跨過巨獎門檻的那一刻，從淡入到鎚落 1 秒；頂級也一樣只出場一次', () => {
    for (const win of [NEON_GEODE.fx.mega * BET, 2430 * BET]) {
      expect(plan(NEON_GEODE, win).cutin).toEqual({ at: 3300, impact: 4300, motion: true });
    }
  });
});

describe('減少動態（F7）：不震、不噴晶屑、不跑分，只淡入淡出', () => {
  test.each(TITLES.flatMap((t) => wins(t).map(([tier, win]) => [t.name, tier, t, win] as const)))(
    '%s %s',
    (_, __, t, win) => {
      const p = plan(t, win, STILL);
      expect(p.countMs).toBe(0);
      expect(valueAt(p, 0)).toBe(win);
      expect(p.bursts).toEqual([]);
      if (p.cutin !== null) expect(p.cutin.motion).toBe(false);
    },
  );

  test('第三款巨獎以上：角色照樣出現，但不衝、不揮、不震', () => {
    expect(plan(NEON_GEODE, NEON_GEODE.fx.mega * BET, STILL).cutin).toEqual({
      at: 0,
      impact: 0,
      motion: false,
    });
  });
});

describe('接管主鍵的追加流程（§12.5、§12.6）：播完時贏分欄已經是總贏分', () => {
  test('大獎以上的看板照樣從 0 跑', () => {
    const big = plan(NEON_GEODE, 1075, TAKEOVER);
    expect([big.tier, big.panel, big.board, big.countMs]).toEqual(['big', 'keep', true, 3600]);
    expect(valueAt(big, 0)).toBe(0);
  });

  test('中獎級沒有看板，也沒有要跑的：計畫是空的一段', () => {
    const win = plan(NEON_GLACIER, 476, TAKEOVER);
    expect([win.tier, win.panel, win.board, win.countMs, win.bursts]).toEqual([
      'win',
      'keep',
      false,
      0,
      [],
    ]);
  });
});

// 餘額和贏分欄同一刻揭曉（驗收 c-slots-fx F20）：跑分中餘額不先加上贏分，否則看板還在跑就透露了結果。
// 跑到總贏分（或略過跳到最後）那一刻起是 0；接管主鍵的追加流程播完時贏分欄已經是總贏分，一開始就是 0。
describe('還沒揭曉的贏分（F20）', () => {
  test.each(TITLES.flatMap((t) => wins(t).map(([tier, win]) => [t.name, tier, t, win] as const)))(
    '%s %s：跑分中是總贏分，跑完是 0',
    (_, _tier, t, win) => {
      const p = plan(t, win);
      expect(unrevealedAt(p, 0)).toBe(win);
      expect(unrevealedAt(p, p.countMs - 1)).toBe(win);
      expect(unrevealedAt(p, p.countMs)).toBe(0);
      expect(unrevealedAt(p, p.countMs + 5000)).toBe(0);
    },
  );

  test('減少動態：一開始就寫最後的結果，沒有還沒揭曉的', () => {
    for (const t of TITLES)
      for (const [, win] of wins(t)) expect(unrevealedAt(plan(t, win, STILL), 0)).toBe(0);
  });

  test('接管主鍵的追加流程：大獎以上的看板照樣跑，但贏分欄已經是總贏分，餘額也一起到位', () => {
    const big = plan(NEON_GEODE, 1075, TAKEOVER);
    expect(unrevealedAt(big, 0)).toBe(0);
    expect(unrevealedAt(plan(NEON_GLACIER, 476, TAKEOVER), 0)).toBe(0);
  });
});
