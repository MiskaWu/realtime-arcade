// 共用向量 games/memory-rush/shared/testdata/market_vectors.json：承諾、行情事件與曲線、整局生成、擲骰與真假，Go = TS。
import { sha256 } from '@noble/hashes/sha2.js';
import { describe, expect, it } from 'vitest';
import raw from '../../../shared/testdata/market_vectors.json';
import { NUM_KINDS, ROUND_TICKS } from '../shared/rules';
import { buildMarket, eventFactor, marketEvents, priceAt, type MarketCurve } from './market';
import { commitOf, fromHex, toHex } from './prf';
import { isFake, rollKills } from './roll';
import { spawnSchedule } from './spawn';

interface MarketVector {
  seed: string;
  commit: string;
  events: { start: number; kind: number; news: number; magnitude: number }[];
  /** prices[i] 是 tick = 100·i 的行情。 */
  prices: number[][];
  /** 整條曲線（t = 0..1800，每 tick 5 種，uint32 大端序）的 sha256。 */
  prices_sha256: string;
  spawns: [number, number, number][];
  rolls: [number, number, number][];
  fakes: [number, number][];
}

const vectors = raw as unknown as MarketVector[];

/** 與 Go 的 market.Curve.Digest 相同的編碼：依 tick、再依種類，每格 uint32 大端序。 */
function curveDigest(curve: MarketCurve): string {
  const view = new DataView(new ArrayBuffer(curve.prices.length * 4));
  curve.prices.forEach((p, i) => {
    view.setUint32(i * 4, p, false);
  });
  return toHex(sha256(new Uint8Array(view.buffer)));
}

describe.each(vectors.map((v, i) => [i, v] as const))('行情向量 #%i', (_i, v) => {
  const seed = fromHex(v.seed);

  it('承諾 = sha256(seed)', () => {
    expect(toHex(commitOf(seed))).toBe(v.commit);
  });

  it('行情事件', () => {
    expect(marketEvents(seed)).toEqual(v.events);
  });

  it('每 100 tick 的行情', () => {
    const curve = buildMarket(seed);
    expect(v.prices.length).toBe(ROUND_TICKS / 100 + 1);
    v.prices.forEach((row, i) => {
      const got: number[] = [];
      for (let k = 1; k <= NUM_KINDS; k++) got.push(priceAt(curve, i * 100, k));
      expect(got, `tick ${String(i * 100)}`).toEqual(row);
    });
  });

  // 抽樣只落在每 100 tick；事件的 40 tick 漸變多半夾在中間，要靠整條曲線的指紋鎖住。
  it('每一 tick 的行情（整條曲線的指紋）', () => {
    const curve = buildMarket(seed);
    expect(curve.prices.length).toBe((ROUND_TICKS + 1) * NUM_KINDS);
    expect(curveDigest(curve)).toBe(v.prices_sha256);
  });

  it('整局生成序列', () => {
    const got = spawnSchedule(seed).map((s) => [s.tick, s.kind, s.pathId]);
    expect(got).toEqual(v.spawns);
  });

  it('生成編號從 1 連續遞增', () => {
    spawnSchedule(seed).forEach((s, i) => {
      expect(s.targetId).toBe(i + 1);
    });
  });

  it('擊殺擲骰', () => {
    for (const [id, kind, killed] of v.rolls) expect(rollKills(seed, id, kind)).toBe(killed === 1);
  });

  it('翻新貨真假', () => {
    for (const [id, fake] of v.fakes) expect(isFake(seed, id)).toBe(fake === 1);
  });
});

describe('事件係數', () => {
  it('線性爬升 40 tick，之後持平', () => {
    const e = { start: 100, kind: 1, news: 1, magnitude: 4000 };
    expect(eventFactor(e, 50)).toBe(10000);
    expect(eventFactor(e, 100)).toBe(10000);
    expect(eventFactor(e, 120)).toBe(12000);
    expect(eventFactor(e, 140)).toBe(14000);
    expect(eventFactor(e, 1000)).toBe(14000);
    expect(eventFactor({ ...e, news: 2 }, 140)).toBe(6000);
  });
});
