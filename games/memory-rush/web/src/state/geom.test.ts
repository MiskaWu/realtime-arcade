// 共用向量 games/memory-rush/shared/testdata/{path,bullet}_vectors.json：路徑公式與子彈鏡射摺疊與 Go 逐位元相同。
import fc from 'fast-check';
import { describe, expect, it } from 'vitest';
import bulletRaw from '../../../shared/testdata/bullet_vectors.json';
import pathRaw from '../../../shared/testdata/path_vectors.json';
import { ANGLE_RANGE, FIELD_H, FIELD_W, FP } from '../shared/rules';
import {
  angleValid,
  bulletPos,
  bulletPosPx,
  clampAngle,
  fold,
  targetPos,
  targetPosPx,
} from './geom';
import type { Vec } from './geom';

// Go 端以 omitempty 輸出：值為 0 的欄位不存在。
interface PointVector {
  path_id?: number;
  kind?: number;
  seat?: number;
  angle?: number;
  n: number;
  x: number;
  y: number;
}

const paths = pathRaw as PointVector[];
const bullets = bulletRaw as PointVector[];
const v: Vec = { x: 0, y: 0 };

describe('路徑向量', () => {
  it('涵蓋 28 條路徑', () => {
    expect(new Set(paths.map((p) => p.path_id ?? 0)).size).toBe(28);
  });

  it.each(paths.map((p, i) => [i, p] as const))('#%i', (_i, p) => {
    targetPos(p.path_id ?? 0, p.kind ?? 0, p.n, v);
    expect([v.x, v.y]).toEqual([p.x, p.y]);
  });

  it('浮點版在整數 tick 與整數版相差不到 1 子單位', () => {
    for (const p of paths) {
      targetPosPx(p.path_id ?? 0, p.kind ?? 0, p.n, v);
      expect(Math.abs(v.x * FP - p.x)).toBeLessThan(1);
      expect(Math.abs(v.y * FP - p.y)).toBeLessThan(1);
    }
  });
});

describe('子彈向量', () => {
  it('涵蓋 4 個座位', () => {
    expect(new Set(bullets.map((b) => b.seat ?? 0)).size).toBe(4);
  });

  it.each(bullets.map((b, i) => [i, b] as const))('#%i', (_i, b) => {
    bulletPos(b.seat ?? 0, b.angle ?? 0, b.n, v);
    expect([v.x, v.y]).toEqual([b.x, b.y]);
  });

  it('浮點版在整數 tick 等於整數版', () => {
    for (const b of bullets) {
      bulletPosPx(b.seat ?? 0, b.angle ?? 0, b.n, v);
      expect([v.x * FP, v.y * FP]).toEqual([b.x, b.y]);
    }
  });
});

describe('fold 性質', () => {
  it('結果在 [0, L]，且以 2L 為週期、對 0 對稱', () => {
    fc.assert(
      fc.property(
        fc.integer({ min: -1e9, max: 1e9 }),
        fc.constantFrom(FIELD_W, FIELD_H),
        (u, l) => {
          const m = fold(u, l);
          expect(m).toBeGreaterThanOrEqual(0);
          expect(m).toBeLessThanOrEqual(l);
          expect(fold(u + 2 * l, l)).toBe(m);
          expect(fold(-u, l) + 0).toBe(m + 0); // +0 把 −0 正規化
        },
      ),
    );
  });
});

describe('角度', () => {
  it('合法範圍含兩端', () => {
    for (let seat = 0; seat < 4; seat++) {
      const [lo, hi] = ANGLE_RANGE[seat] ?? [0, 0];
      expect(angleValid(seat, lo)).toBe(true);
      expect(angleValid(seat, hi)).toBe(true);
      expect(angleValid(seat, lo - 1)).toBe(false);
      expect(angleValid(seat, hi + 1)).toBe(false);
    }
  });

  it('clampAngle 一定落在合法範圍內，範圍內不變', () => {
    fc.assert(
      fc.property(
        fc.integer({ min: 0, max: 3 }),
        fc.integer({ min: -10000, max: 10000 }),
        (seat, a) => {
          const c = clampAngle(seat, a);
          expect(angleValid(seat, c)).toBe(true);
          const norm = ((a % 4096) + 4096) % 4096;
          if (angleValid(seat, norm)) expect(c).toBe(norm);
        },
      ),
    );
  });
});
