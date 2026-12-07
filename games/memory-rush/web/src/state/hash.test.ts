// 共用向量 games/memory-rush/shared/testdata/hash_vectors.json：狀態雜湊與 Go 逐位元相同（netcode §7）。
import fc from 'fast-check';
import { describe, expect, it } from 'vitest';
import raw from '../../../shared/testdata/hash_vectors.json';
import { HashHistory, fnv1a64, stateHash } from './hash';
import type { MirrorState } from './model';
import { newSeat } from './model';

interface HashVector {
  state: {
    tick: number;
    phase: number;
    seats: {
      chips: number;
      wagered: number;
      paid_out: number;
      inventory: number[];
      last_client_seq: number;
      next_fire_tick: number;
      is_bot: boolean;
    }[];
    targets: [number, number, number, number][];
    bullets: [number, number, number, number, number, number][];
    prices: number[];
    next_target_id: number;
    next_bullet_id: number;
  };
  hash: string;
}

const vectors = raw as unknown as HashVector[];

function toState(v: HashVector['state']): MirrorState {
  return {
    tick: v.tick,
    phase: v.phase,
    seats: v.seats.map((s) => ({
      ...newSeat(),
      chips: s.chips,
      wagered: s.wagered,
      paidOut: s.paid_out,
      inventory: [...s.inventory],
      lastClientSeq: s.last_client_seq,
      nextFireTick: s.next_fire_tick,
      isBot: s.is_bot,
    })),
    targets: v.targets.map(([id, kind, pathId, spawnTick]) => ({ id, kind, pathId, spawnTick })),
    bullets: v.bullets.map(([id, seat, bet, angle, fireTick, clientSeq]) => ({
      id,
      seat,
      bet,
      angle,
      fireTick,
      clientSeq,
    })),
    prices: [...v.prices],
    nextTargetId: v.next_target_id,
    nextBulletId: v.next_bullet_id,
  };
}

/** BigInt 參考實作（netcode §7 原文）。 */
function fnvBigInt(bytes: Uint8Array): string {
  let h = 0xcbf29ce484222325n;
  for (const b of bytes) h = ((h ^ BigInt(b)) * 0x100000001b3n) & 0xffffffffffffffffn;
  return h.toString(16).padStart(16, '0');
}

describe('雜湊向量', () => {
  it('涵蓋開局、中盤、Boss 與結算', () => {
    const ticks = new Set(vectors.map((v) => v.state.tick));
    for (const t of [0, 1, 400, 1200, 1800]) expect(ticks.has(t)).toBe(true);
  });

  it.each(vectors.map((v) => [v.state.tick, v.state.targets.length, v] as const))(
    'tick %i（%i 個目標）',
    (_t, _n, v) => {
      expect(stateHash(toState(v.state))).toBe(v.hash);
    },
  );

  it('連線狀態與顯示名稱不影響雜湊', () => {
    const v = vectors[3];
    if (v === undefined) throw new Error('向量不足');
    const s = toState(v.state);
    const before = stateHash(s);
    for (const seat of s.seats) {
      seat.connected = !seat.connected;
      seat.displayName = 'x';
    }
    expect(stateHash(s)).toBe(before);
  });
});

describe('FNV-1a 64', () => {
  it('32 位元半部實作 = BigInt 參考實作', () => {
    fc.assert(
      fc.property(fc.uint8Array({ maxLength: 512 }), (b) => {
        expect(fnv1a64(b)).toBe(fnvBigInt(b));
      }),
      { numRuns: 300 },
    );
  });

  it('空字串是 offset basis', () => {
    expect(fnv1a64(new Uint8Array(0))).toBe('cbf29ce484222325');
  });
});

describe('HashHistory', () => {
  it('只保留最近 200 tick', () => {
    const h = new HashHistory(200);
    for (let t = 0; t < 500; t++) h.record(t, `h${String(t)}`);
    expect(h.at(499)).toBe('h499');
    expect(h.at(300)).toBe('h300');
    expect(h.at(299)).toBeNull();
  });
});
