// 共用向量 games/memory-rush/shared/testdata/prf_vectors.json：Go 與 TS 的 PRF、uniform、ppm 逐位元相同（verification.md L1）。
import fc from 'fast-check';
import { describe, expect, it } from 'vitest';
import raw from '../../../shared/testdata/prf_vectors.json';
import { commitOf, fromHex, ppm, prf, toHex, uniform } from './prf';

interface PrfVector {
  seed: string;
  stream: number;
  counter: string;
  out: string;
  n: string;
  uniform: string;
  ppm: number;
}

const vectors = raw as PrfVector[];

describe('prf 向量', () => {
  it('至少有向量', () => {
    expect(vectors.length).toBeGreaterThanOrEqual(40);
  });

  it.each(vectors.map((v, i) => [i, v] as const))('#%i', (_i, v) => {
    const seed = fromHex(v.seed);
    const u = prf(seed, v.stream, BigInt(v.counter));
    expect(u.toString()).toBe(v.out);
    expect(uniform(u, BigInt(v.n)).toString()).toBe(v.uniform);
    expect(ppm(u)).toBe(v.ppm);
  });
});

describe('uniform 性質', () => {
  it('結果落在 [0, n)', () => {
    fc.assert(
      fc.property(
        fc.bigInt({ min: 0n, max: (1n << 64n) - 1n }),
        fc.bigInt({ min: 1n, max: (1n << 64n) - 1n }),
        (u, n) => {
          const r = uniform(u, n);
          return r >= 0n && r < n;
        },
      ),
    );
  });

  it('十六進位往返', () => {
    fc.assert(
      fc.property(fc.uint8Array({ minLength: 0, maxLength: 64 }), (b) => {
        expect(fromHex(toHex(b))).toEqual(b);
      }),
    );
  });

  it('承諾是 32 位元組', () => {
    expect(commitOf(new Uint8Array(32)).length).toBe(32);
    // sha256 of 32 zero bytes
    expect(toHex(commitOf(new Uint8Array(32)))).toBe(
      '66687aadf862bd776c8fc18b8e9f8e20089714856ee233b3902a591d0d5f2925',
    );
  });
});
