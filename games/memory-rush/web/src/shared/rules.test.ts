// 規則數值只有一個來源：前端常數必須與 games/memory-rush/internal/sim/rules/rules.go 一致（AGENTS.md「規則數值只定義在 game-rules.md 與 rules.go」）。
import { describe, expect, it } from 'vitest';
import rulesGo from '../../../internal/sim/rules/rules.go?raw';
import * as R from './rules';

function goConst(name: string): number {
  const m = new RegExp(`\\b${name}\\s*(?:[A-Za-z]+\\s*)?=\\s*([^\\n/]+)`).exec(rulesGo);
  const expr = m?.[1]?.trim();
  if (expr === undefined) throw new Error(`rules.go 找不到 ${name}`);
  // 只支援 rules.go 用到的形式：整數與常數名的「積之和」。
  return expr
    .split('+')
    .map((term) =>
      term
        .split('*')
        .map((f) => f.trim().replace(/_/g, ''))
        .map((f) => (/^[0-9]+$/.test(f) ? Number(f) : goConst(f)))
        .reduce((a, b) => a * b, 1),
    )
    .reduce((a, b) => a + b, 0);
}

function goArray(name: string): number[] {
  const m = new RegExp(`${name}\\s*=\\s*\\[[^\\]]*\\][A-Za-z0-9]*\\{([^}]*)\\}`).exec(rulesGo);
  if (m?.[1] === undefined) throw new Error(`rules.go 找不到陣列 ${name}`);
  return m[1]
    .split(',')
    .map((s) => Number(s.trim().replace(/_/g, '')))
    .filter((n) => !Number.isNaN(n));
}

describe('前端規則常數 = rules.go', () => {
  it.each([
    ['RulesVersion', R.RULES_VERSION],
    ['TickMillis', R.TICK_MS],
    ['RoundTicks', R.ROUND_TICKS],
    ['BossTick', R.BOSS_TICK],
    ['CountdownTicks', R.COUNTDOWN_TICKS],
    ['SnapshotInterval', R.SNAPSHOT_INTERVAL],
    ['Seats', R.SEATS],
    ['StartingChips', R.STARTING_CHIPS],
    ['FP', R.FP],
    ['FieldWPx', R.FIELD_W_PX],
    ['FieldHPx', R.FIELD_H_PX],
    ['AngleUnits', R.ANGLE_UNITS],
    ['TrigScale', R.TRIG_SCALE],
    ['BulletSpeed', R.BULLET_SPEED],
    ['BulletLifetime', R.BULLET_LIFETIME],
    ['BulletHitPadPx', R.BULLET_HIT_PAD_PX],
    ['FireCooldown', R.FIRE_COOLDOWN],
    ['PathSegments', R.PATH_SEGMENTS],
    ['NormalPaths', R.NORMAL_PATHS],
    ['BossPaths', R.BOSS_PATHS],
    ['WaveInterval', R.WAVE_INTERVAL],
    ['MaxMemberOffset', R.MAX_MEMBER_OFFSET],
    ['RefurbFakePPM', R.REFURB_FAKE_PPM],
    ['MarketBase', R.MARKET_BASE],
    ['MarketRampTicks', R.MARKET_RAMP_TICKS],
    ['PriceMin', R.PRICE_MIN],
    ['PriceMax', R.PRICE_MAX],
    ['PriceOne', R.PRICE_ONE],
    ['MarketMinEvents', R.MARKET_MIN_EVENTS],
    ['MarketEventSpan', R.MARKET_EVENT_SPAN],
    ['EventStartMin', R.EVENT_START_MIN],
    ['EventStartSpan', R.EVENT_START_SPAN],
    ['EventCutPPM', R.EVENT_CUT_PPM],
    ['CutMagnitudeMin', R.CUT_MAGNITUDE_MIN],
    ['CutMagnitudeSpan', R.CUT_MAGNITUDE_SPAN],
    ['CxlMagnitudeMin', R.CXL_MAGNITUDE_MIN],
    ['CxlMagnitudeSpan', R.CXL_MAGNITUDE_SPAN],
  ] as const)('%s', (name, value) => {
    expect(value).toBe(goConst(name));
  });

  it('行情漂移與振幅', () => {
    expect(R.MARKET_DRIFT).toEqual(goArray('MarketDrift'));
    expect(R.MARKET_AMP).toEqual(goArray('MarketAmp'));
  });

  it('Boss 進場 tick', () => {
    expect(R.BOSS_TICKS).toEqual(goArray('BossTicks'));
  });

  it('目標物表格（§5）', () => {
    const rows = [
      ...rulesGo.matchAll(
        /\{Multiplier: (\d+), KillPPM: ([\d_]+), RadiusPx: (\d+), PathTicks: (\d+)(?:, Weight: (\d+))?, MinCount: (\d+), MaxCount: (\d+)(?:, Interval: (\d+))?\}/g,
      ),
    ];
    expect(rows).toHaveLength(R.NUM_KINDS);
    rows.forEach((m, i) => {
      const spec = R.KINDS[i];
      const num = (s: string | undefined) => Number((s ?? '0').replace(/_/g, ''));
      expect(spec).toMatchObject({
        multiplier: num(m[1]),
        killPPM: num(m[2]),
        radiusPx: num(m[3]),
        pathTicks: num(m[4]),
        weight: num(m[5]),
        minCount: num(m[6]),
        maxCount: num(m[7]),
        interval: num(m[8]),
      });
    });
  });

  it('砲口與合法角度', () => {
    const muzzle = /Muzzle = \[Seats\]\[2\]int64\{(.*)\}/.exec(rulesGo)?.[1] ?? '';
    expect(R.MUZZLE_PX.flat()).toEqual(muzzle.match(/\d+/g)?.map(Number));
    const angle = /AngleRange = \[Seats\]\[2\]uint32\{(.*)\}/.exec(rulesGo)?.[1] ?? '';
    expect(R.ANGLE_RANGE.flat()).toEqual(angle.match(/\d+/g)?.map(Number));
  });
});
