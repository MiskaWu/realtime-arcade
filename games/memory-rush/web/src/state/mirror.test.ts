// 權威鏡像：事件套用語意、守恆、快照取代與去同步偵測。
import fc from 'fast-check';
import { describe, expect, it } from 'vitest';
import raw from '../../../shared/testdata/hash_vectors.json';
import type { FrameMsg, GameEvent, SnapshotMsg } from '../shared/domain';
import { ANGLE_RANGE, Kind, Phase, ROUND_TICKS, TOTAL_CHIPS, kindSpec } from '../shared/rules';
import { coinArrive, coinWindow, killTier } from './celebrate';
import { FxType } from './fx';
import { escrowOf } from './model';
import { Mirror } from './mirror';
import { buildMarket } from './market';
import { uniform } from './prf';
import { spawnSchedule } from './spawn';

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

function snapshotOf(v: HashVector): SnapshotMsg {
  const s = v.state;
  return {
    tick: s.tick,
    phase: s.phase,
    players: s.seats.map((p, seat) => ({
      seat,
      displayName: `p${String(seat)}`,
      isBot: p.is_bot,
      connected: true,
      chips: p.chips,
      wagered: p.wagered,
      paidOut: p.paid_out,
      inventory: p.inventory,
      lastClientSeq: p.last_client_seq,
      nextFireTick: p.next_fire_tick,
    })),
    targets: s.targets.map(([id, kind, pathId, spawnTick]) => ({ id, kind, pathId, spawnTick })),
    bullets: s.bullets.map(([id, seat, bet, angle, fireTick, clientSeq]) => ({
      id,
      seat,
      bet,
      angle,
      fireTick,
      clientSeq,
    })),
    prices: s.prices,
    nextTargetId: s.next_target_id,
    nextBulletId: s.next_bullet_id,
    stateHash: v.hash,
  };
}

/** cmd/genvectors 的 splitmix 與 seedFor，用來重建向量的種子與輸入。 */
class SplitMix {
  constructor(private s: bigint) {}
  next(): bigint {
    const M = (1n << 64n) - 1n;
    this.s = (this.s + 0x9e3779b97f4a7c15n) & M;
    let z = this.s;
    z = ((z ^ (z >> 30n)) * 0xbf58476d1ce4e5b9n) & M;
    z = ((z ^ (z >> 27n)) * 0x94d049bb133111ebn) & M;
    return z ^ (z >> 31n);
  }
  n(k: number): number {
    return Number(uniform(this.next(), BigInt(k)));
  }
}

function seedFor(i: number): Uint8Array {
  const seed = new Uint8Array(32);
  const view = new DataView(seed.buffer);
  const r = new SplitMix(BigInt(i) * 0x9e37n);
  for (let j = 0; j < 4; j++) view.setBigUint64(j * 8, r.next(), true);
  return seed;
}

describe('鏡像 vs Go（雜湊向量 tick 0 → 1）', () => {
  // 每局第一個 tick 沒有命中（子彈還在砲口、目標從場外進場），只靠開火、生成與行情就能重建 Go 的 Frame{tick=1}。
  for (let i = 0; i < 3; i++) {
    it(`第 ${String(i)} 局`, () => {
      const startIdx = vectors.flatMap((v, k) => (v.state.tick === 0 ? [k] : []))[i] ?? -1;
      const start = vectors[startIdx];
      const next = vectors[startIdx + 1];
      if (start === undefined || next === undefined) throw new Error('向量不足');
      expect(next.state.tick).toBe(1);

      const seed = seedFor(200 + i);
      const r = new SplitMix(300n + BigInt(i));
      const events: GameEvent[] = [];
      let bulletId = start.state.next_bullet_id;
      for (let seat = 0; seat < 4; seat++) {
        if (r.n(100) < 30) {
          const [lo, hi] = ANGLE_RANGE[seat] ?? [0, 0];
          const angle = lo + r.n(hi - lo + 1);
          const bet = [1, 2, 5][r.n(3)] ?? 1;
          events.push({
            type: 'bulletFired',
            bulletId: bulletId++,
            seat,
            clientSeq: 1,
            angle,
            bet,
            fireTick: 0,
          });
        }
      }
      for (const s of spawnSchedule(seed).filter((x) => x.tick === 0)) {
        events.push({
          type: 'spawned',
          targetId: s.targetId,
          kind: s.kind,
          pathId: s.pathId,
          spawnTick: 0,
        });
      }
      const curve = buildMarket(seed);
      const prices = Array.from(curve.prices.subarray(5, 10));

      const m = new Mirror();
      m.loadSnapshot(snapshotOf(start));
      expect(m.hash()).toBe(start.hash);
      m.applyFrame({ tick: 1, events, prices });
      expect(m.hash()).toBe(next.hash);
      expect(m.reconcile(snapshotOf(next))).toBe(true);
      expect(m.desyncCount).toBe(0);
    });
  }
});

function frame(
  tick: number,
  events: GameEvent[],
  prices = [10000, 10000, 10000, 10000, 10000],
): FrameMsg {
  return { tick, events, prices };
}

function fired(
  bulletId: number,
  seat: number,
  bet: number,
  fireTick: number,
  clientSeq = bulletId,
): GameEvent {
  return { type: 'bulletFired', bulletId, seat, clientSeq, angle: 3000, bet, fireTick };
}

function spawned(targetId: number, kind: number, spawnTick: number): GameEvent {
  return { type: 'spawned', targetId, kind, pathId: 0, spawnTick };
}

function hit(
  bulletId: number,
  targetId: number,
  killed: boolean,
  payout: number,
  fake = false,
): GameEvent {
  return { type: 'hit', bulletId, targetId, x: 256 * 100, y: 256 * 200, killed, payout, fake };
}

function playing(): Mirror {
  const m = new Mirror();
  m.applyFrame(frame(0, [{ type: 'phaseChanged', phase: Phase.Playing }]));
  return m;
}

function conserved(m: Mirror): number {
  let sum = escrowOf(m.state);
  for (const s of m.state.seats) sum += s.chips + s.wagered - s.paidOut;
  return sum;
}

describe('事件套用', () => {
  it('開火扣押注、記冷卻與 client_seq；擊殺派彩並入庫', () => {
    const m = playing();
    m.applyFrame(frame(1, [fired(1, 0, 5, 0, 7), spawned(1, Kind.SSD, 0)]));
    const seat = m.state.seats[0];
    expect(seat?.chips).toBe(995);
    expect(seat?.nextFireTick).toBe(4);
    expect(seat?.lastClientSeq).toBe(7);
    m.applyFrame(frame(2, [hit(1, 1, true, 50)]));
    expect(seat?.chips).toBe(1045);
    expect(seat?.wagered).toBe(5);
    expect(seat?.paidOut).toBe(50);
    expect(seat?.inventory).toEqual([0, 0, 5, 0, 0]);
    expect(m.state.targets).toHaveLength(0);
    expect(m.state.bullets).toHaveLength(0);
    expect(conserved(m)).toBe(TOTAL_CHIPS);
  });

  it('假貨擊殺：目標消失、不派彩、不入庫', () => {
    const m = playing();
    m.applyFrame(frame(1, [fired(1, 1, 2, 0), spawned(1, Kind.Refurb, 0)]));
    m.applyFrame(frame(2, [hit(1, 1, true, 0, true)]));
    const seat = m.state.seats[1];
    expect(seat?.chips).toBe(998);
    expect(seat?.wagered).toBe(2);
    expect(seat?.inventory).toEqual([0, 0, 0, 0, 0]);
    expect(m.state.targets).toHaveLength(0);
  });

  it('未擊殺：押注歸莊、目標留下', () => {
    const m = playing();
    m.applyFrame(frame(1, [fired(1, 2, 1, 0), spawned(1, Kind.GPUBoss, 0)]));
    m.applyFrame(frame(2, [hit(1, 1, false, 0)]));
    expect(m.state.seats[2]?.chips).toBe(999);
    expect(m.state.targets).toHaveLength(1);
  });

  it('逾時退還押注', () => {
    const m = playing();
    m.applyFrame(frame(1, [fired(1, 3, 5, 0)]));
    m.applyFrame(frame(160, [{ type: 'bulletExpired', bulletId: 1 }]));
    expect(m.state.seats[3]?.chips).toBe(1000);
    expect(m.state.seats[3]?.wagered).toBe(0);
  });

  it('目標年齡達路徑時長時靜默移除', () => {
    const m = playing();
    const d = kindSpec(Kind.SSD).pathTicks;
    m.applyFrame(frame(1, [spawned(1, Kind.SSD, 0)]));
    for (let t = 2; t < d; t++) m.applyFrame(frame(t, []));
    expect(m.state.targets).toHaveLength(1);
    m.applyFrame(frame(d, []));
    expect(m.state.targets).toHaveLength(0);
  });

  it('自己被拒仍推進 last_client_seq', () => {
    const m = playing();
    m.applyOwnReject(0, 3);
    expect(m.state.seats[0]?.lastClientSeq).toBe(3);
    m.applyOwnReject(0, 2);
    expect(m.state.seats[0]?.lastClientSeq).toBe(3);
  });

  it('PlayerPresence 不影響雜湊', () => {
    const m = playing();
    const before = m.hash();
    m.applyFrame(frame(0, [{ type: 'playerPresence', seat: 1, connected: false, isBot: true }]));
    expect(m.state.seats[1]?.connected).toBe(false);
    expect(m.hash()).toBe(before);
  });

  it('舊的 Frame 被丟棄並計數', () => {
    const m = playing();
    m.applyFrame(frame(1, []));
    m.applyFrame(frame(2, []));
    m.applyFrame(frame(1, [fired(1, 0, 5, 0)]));
    expect(m.state.bullets).toHaveLength(0);
    expect(m.staleFrames).toBe(1);
  });
});

describe('Boss 進場', () => {
  it('不寫演出事件：警告依規則寫死的進場時刻預排（art-direction §6），不等事件', () => {
    const m = playing();
    const before = m.fx.next;
    m.applyFrame(frame(1200, [spawned(1, Kind.GPUBoss, 1200)]));
    expect(m.fx.next).toBe(before);
  });
});

describe('顯示時間軸', () => {
  it('被擊殺的目標保留到事件 tick − 0.5，並排入特效', () => {
    const m = playing();
    m.applyFrame(frame(1, [fired(1, 0, 1, 0), spawned(1, Kind.MemoryCard, 0)]));
    m.applyFrame(frame(2, [hit(1, 1, true, 2)]));
    expect(m.displayTargets[0]?.despawnTick).toBe(1.5);
    expect(m.displayBullets[0]?.despawnTick).toBe(1.5);
    const fx = m.fx.get(m.fx.next - 1);
    expect(fx?.type).toBe(FxType.Kill);
    expect(fx?.tick).toBe(1.5);
    expect(fx?.x).toBe(100);
    m.pruneDisplay(1.4);
    expect(m.displayTargets).toHaveLength(1);
    m.pruneDisplay(1.5);
    expect(m.displayTargets).toHaveLength(0);
    expect(m.displayBullets).toHaveLength(0);
  });
});

// HUD 與名牌的數字要和畫面同一條時間線（#32）：派彩、退還、別人的開火扣款等畫面演到才算進去，
// 權威鏡像照舊在收到 Frame 時立刻更新（預檢與雜湊用它）。
describe('畫面時刻的籌碼與庫存', () => {
  const NOBODY = -1;

  it('擊殺派彩在金幣飛到名牌時才算進畫面的值：一枚到一份，最後一枚到時等於權威值', () => {
    const m = playing();
    m.applyFrame(frame(1, [fired(1, 0, 5, 1), spawned(1, Kind.SSD, 0)]));
    m.applyFrame(frame(10, [hit(1, 1, true, 50)]));
    expect(m.state.seats[0]?.chips).toBe(1045);
    // 擊殺特效排在 9.5（事件 tick − 0.5），特效時刻和金幣的起點是同一個
    const fx = m.fx.get(m.fx.next - 1);
    expect(fx?.type).toBe(FxType.Kill);
    expect(fx?.tick).toBe(9.5);
    const tier = killTier(kindSpec(Kind.SSD).multiplier);
    const w = coinWindow(9.5, tier);
    const inv = [9, 9, 9, 9, 9];
    // 擊殺那一刻與金幣還在飛的時候看不到派彩，也還沒入庫
    expect(m.chipsAt(0, 9.5, NOBODY)).toBe(995);
    expect(m.chipsAt(0, w.first - 0.01, NOBODY)).toBe(995);
    m.inventoryAt(0, w.first - 0.01, inv);
    expect(inv).toEqual([0, 0, 0, 0, 0]);
    // 第一枚到：加一份（50 分成 8 枚，向零截斷），零件入庫
    expect(m.chipsAt(0, w.first, NOBODY)).toBe(995 + Math.trunc(50 / tier.coins));
    m.inventoryAt(0, w.first, inv);
    expect(inv).toEqual([0, 0, 5, 0, 0]);
    // 一枚一枚加上去，最後一枚到時等於權威值
    let prev = 995;
    for (let i = 0; i < tier.coins; i++) {
      const v = m.chipsAt(0, coinArrive(9.5, tier, i), NOBODY);
      expect(v).toBe(995 + Math.trunc((50 * (i + 1)) / tier.coins));
      expect(v).toBeGreaterThan(prev);
      prev = v;
    }
    expect(m.chipsAt(0, w.last, NOBODY)).toBe(1045);
  });

  it('翻新貨假貨與到期退還不走金幣：假貨沒有派彩，退還在子彈消失那一刻一次加回', () => {
    const m = playing();
    m.applyFrame(frame(1, [fired(1, 1, 5, 1), spawned(1, Kind.Refurb, 0), fired(2, 1, 2, 1)]));
    m.applyFrame(frame(4, [hit(1, 1, true, 0, true)]));
    expect(m.fx.get(m.fx.next - 1)?.type).toBe(FxType.FakeReveal);
    expect(m.chipsAt(1, 3.5, NOBODY)).toBe(993);
    expect(m.chipsAt(1, ROUND_TICKS, NOBODY)).toBe(993);
    m.applyFrame(frame(161, [{ type: 'bulletExpired', bulletId: 2 }]));
    expect(m.chipsAt(1, 160.99, NOBODY)).toBe(993);
    expect(m.chipsAt(1, 161, NOBODY)).toBe(995);
  });

  it('局尾的擊殺：金幣整串在 tick 1800 前到齊，畫面停在 1800 時名牌等於權威值', () => {
    const m = playing();
    m.applyFrame(frame(ROUND_TICKS - 5, [fired(1, 0, 5, ROUND_TICKS - 5)]));
    m.applyFrame(frame(ROUND_TICKS - 4, [spawned(1, Kind.GPUBoss, ROUND_TICKS - 50)]));
    m.applyFrame(frame(ROUND_TICKS - 3, [hit(1, 1, true, 500)]));
    expect(m.chipsAt(0, ROUND_TICKS - 3.5, NOBODY)).toBe(995);
    expect(m.chipsAt(0, ROUND_TICKS, NOBODY)).toBe(1495);
  });

  it('別人的開火扣款在子彈出現的時刻；自己的開火照預測立刻扣', () => {
    const m = playing();
    m.applyFrame(frame(5, [fired(1, 1, 5, 5), fired(2, 0, 2, 5)]));
    expect(m.chipsAt(1, 4, 0)).toBe(1000);
    expect(m.chipsAt(1, 5, 0)).toBe(995);
    // 座位 0 是自己：開火在按下時已由預測扣掉，確認後不能先加回來再扣一次
    expect(m.chipsAt(0, 4, 0)).toBe(998);
    // 同一發在別人的畫面（自己不是座位 0）照時間線扣
    expect(m.chipsAt(0, 4, 1)).toBe(1000);
  });

  it('逾時退還在子彈消失的時刻', () => {
    const m = playing();
    m.applyFrame(frame(1, [fired(1, 3, 5, 1)]));
    m.applyFrame(frame(161, [{ type: 'bulletExpired', bulletId: 1 }]));
    expect(m.state.seats[3]?.chips).toBe(1000);
    expect(m.chipsAt(3, 160, NOBODY)).toBe(995);
    expect(m.chipsAt(3, 161, NOBODY)).toBe(1000);
  });

  it('畫面追上之後就是權威值；裁掉舊紀錄不影響還沒演到的', () => {
    const m = playing();
    m.applyFrame(frame(1, [fired(1, 2, 5, 1), spawned(1, Kind.MemoryCard, 0)]));
    m.applyFrame(frame(3, [hit(1, 1, true, 10)]));
    m.applyFrame(frame(4, [fired(2, 2, 1, 4)]));
    // 記憶卡 ×2 押 5：派彩 10 分成 3 枚金幣，從 2.5 + 等待 + 飛行起一枚一枚到
    const tier = killTier(kindSpec(Kind.MemoryCard).multiplier);
    const w = coinWindow(2.5, tier);
    m.pruneDisplay(1);
    expect(m.chipsAt(2, 2, NOBODY)).toBe(995);
    expect(m.chipsAt(2, 2.5, NOBODY)).toBe(995);
    m.pruneDisplay(3);
    expect(m.chipsAt(2, 3, NOBODY)).toBe(995);
    expect(m.chipsAt(2, 4, NOBODY)).toBe(994);
    // 金幣到一半時裁掉舊紀錄，還沒到的那幾枚不受影響
    m.pruneDisplay(w.first);
    expect(m.chipsAt(2, w.first, NOBODY)).toBe(994 + 3);
    expect(m.chipsAt(2, w.last, NOBODY)).toBe(1004);
    m.pruneDisplay(w.last);
    expect(m.chipsAt(2, w.last, NOBODY)).toBe(1004);
    expect(m.chipsAt(2, 1e9, NOBODY)).toBe(m.state.seats[2]?.chips);
  });

  it('快照取代後從快照的值開始，還沒演到的舊變動作廢', () => {
    const v = vectors[1];
    if (v === undefined) throw new Error('向量不足');
    const m = playing();
    m.applyFrame(frame(1, [fired(1, 0, 5, 1), spawned(1, Kind.SSD, 0)]));
    m.applyFrame(frame(2, [hit(1, 1, true, 50)]));
    m.loadSnapshot(snapshotOf(v));
    const inv = [9, 9, 9, 9, 9];
    for (let seat = 0; seat < 4; seat++) {
      expect(m.chipsAt(seat, 0, NOBODY)).toBe(m.state.seats[seat]?.chips);
      m.inventoryAt(seat, 0, inv);
      expect(inv).toEqual(m.state.seats[seat]?.inventory);
    }
  });

  it('金幣還在飛就把派彩花掉：畫面的籌碼停在 0，不顯示負數；金幣到齊時等於權威值', () => {
    const m = playing();
    const seat = m.state.seats[0];
    if (seat === undefined) throw new Error('沒有座位');
    seat.chips = 8;
    m.applyFrame(frame(1, [fired(1, 0, 5, 1), spawned(1, Kind.MemoryCard, 0)]));
    m.applyFrame(frame(3, [hit(1, 1, true, 10)])); // 籌碼 3，派彩 10 還在飛
    const tier = killTier(kindSpec(Kind.MemoryCard).multiplier);
    const w = coinWindow(2.5, tier);
    // 自己：按下就扣，確認前扣的是未確認押注（第四個參數），確認後扣在權威值裡，兩個時候都不能是負的
    expect(m.chipsAt(0, 3, 0)).toBe(3);
    expect(m.chipsAt(0, 3, 0, 5)).toBe(0);
    m.applyFrame(frame(5, [fired(2, 0, 5, 5)]));
    expect(seat.chips).toBe(8);
    expect(m.chipsAt(0, 4, 0)).toBe(0);
    // 別人看：子彈出現那一刻才扣
    expect(m.chipsAt(0, 4, 1)).toBe(3);
    expect(m.chipsAt(0, 5, 1)).toBe(0);
    for (const me of [0, 1]) {
      // 三枚金幣依序帶來 3、6、10：先補滿花掉的，再往上加
      const arrived = [0, 1, 2].map((i) => m.chipsAt(0, coinArrive(2.5, tier, i), me));
      expect(arrived).toEqual([1, 4, 8]);
      expect(m.chipsAt(0, w.last, me)).toBe(seat.chips);
    }
  });

  it('任意事件序列、籌碼很少也照開火：任何畫面時刻都 ≥ 0、只在自己開火那一刻變少，金幣到齊時等於權威值', () => {
    const kinds = [Kind.MemoryCard, Kind.MemoryModule, Kind.SSD, Kind.Refurb, Kind.GPUBoss];
    fc.assert(
      fc.property(
        fc.array(fc.integer({ min: 0, max: 20 }), { minLength: 4, maxLength: 4 }),
        fc.array(
          fc.record({
            seat: fc.integer({ min: 0, max: 3 }),
            bet: fc.constantFrom(1, 2, 5),
            outcome: fc.constantFrom('expired', 'miss', 'kill', 'fake'),
            kind: fc.constantFrom(...kinds),
            gap: fc.integer({ min: 1, max: 8 }),
          }),
          { maxLength: 40 },
        ),
        (start, ops) => {
          const m = playing();
          start.forEach((chips, i) => {
            const st = m.state.seats[i];
            if (st !== undefined) st.chips = chips;
          });
          const chips = (seat: number): number => m.state.seats[seat]?.chips ?? 0;
          const fires: { seat: number; bet: number; tick: number }[] = [];
          let tick = 1;
          let id = 1;
          for (const { seat, bet, outcome, kind, gap } of ops) {
            if (chips(seat) < bet) continue; // 伺服器只看權威籌碼：還在飛的派彩已經能花
            m.applyFrame(frame(tick, [fired(id, seat, bet, tick), spawned(id, kind, tick)]));
            fires.push({ seat, bet, tick });
            tick++;
            const ev: GameEvent =
              outcome === 'expired'
                ? { type: 'bulletExpired', bulletId: id }
                : hit(
                    id,
                    id,
                    outcome !== 'miss',
                    outcome === 'kill' ? bet * kindSpec(kind).multiplier : 0,
                    outcome === 'fake',
                  );
            m.applyFrame(frame(tick, [ev]));
            // 對局中就是這樣讀的：帳已經走到 tick，畫面還在後面
            for (let s2 = 0; s2 < 4; s2++) {
              for (const me of [s2, NOBODY]) {
                expect(m.chipsAt(s2, tick - 2, me)).toBeGreaterThanOrEqual(0);
              }
            }
            tick += gap;
            id++;
          }
          const inv = [0, 0, 0, 0, 0];
          for (let seat = 0; seat < 4; seat++) {
            // me = seat 是自己的 HUD（開火不延後，已經在權威值裡），NOBODY 是別人看到的名牌
            for (const me of [seat, NOBODY]) {
              let prev = m.chipsAt(seat, 0, me);
              expect(prev).toBeGreaterThanOrEqual(0);
              for (let rt = 0.5; rt <= tick + 60; rt += 0.5) {
                const v = m.chipsAt(seat, rt, me);
                const spent =
                  me === seat ? 0 : (fires.find((f) => f.seat === seat && f.tick === rt)?.bet ?? 0);
                expect(v).toBeGreaterThanOrEqual(Math.max(0, prev - spent));
                prev = v;
              }
              expect(prev).toBe(chips(seat)); // 最後一次擊破後 60 tick：每一枚金幣都到了
              expect(m.chipsAt(seat, ROUND_TICKS, me)).toBe(chips(seat));
            }
            m.inventoryAt(seat, ROUND_TICKS, inv);
            expect(inv).toEqual(m.state.seats[seat]?.inventory);
          }
        },
      ),
    );
  });
});

describe('快照', () => {
  it('雜湊一致時不取代；不一致時計數並整個取代', () => {
    const v = vectors[1];
    if (v === undefined) throw new Error('向量不足');
    const m = new Mirror();
    m.loadSnapshot(snapshotOf(v));
    expect(m.reconcile(snapshotOf(v))).toBe(true);
    m.state.seats[0] = { ...(m.state.seats[0] ?? m.state.seats[1]!), chips: 1 };
    expect(m.reconcile(snapshotOf(v))).toBe(false);
    expect(m.desyncCount).toBe(1);
    expect(m.lastDesync?.remote).toBe(v.hash);
    expect(m.hash()).toBe(v.hash);
  });
});

describe('守恆性質', () => {
  it('任意合法事件序列下 Σchips + escrow + house = 4000 且 chips ≥ 0', () => {
    const op = fc.record({
      kind: fc.constantFrom('fire', 'hit', 'expire'),
      seat: fc.integer({ min: 0, max: 3 }),
      bet: fc.constantFrom(1, 2, 5),
      target: fc.integer({ min: 1, max: 5 }),
      killed: fc.boolean(),
      fake: fc.boolean(),
    });
    fc.assert(
      fc.property(fc.array(op, { maxLength: 200 }), (ops) => {
        const m = playing();
        let tick = 1;
        let nextBullet = 1;
        let nextTarget = 1;
        for (const o of ops) {
          const events: GameEvent[] = [];
          const bullets = m.state.bullets;
          if (o.kind === 'fire' && (m.state.seats[o.seat]?.chips ?? 0) >= o.bet) {
            events.push(fired(nextBullet++, o.seat, o.bet, tick - 1));
          } else if (o.kind === 'hit' && bullets.length > 0) {
            const b = bullets[0];
            if (b === undefined) continue;
            const tid = nextTarget++;
            events.push(spawned(tid, o.target, tick - 1));
            const spec = kindSpec(o.target);
            const fake = o.target === Kind.Refurb && o.fake;
            events.push(
              hit(b.id, tid, o.killed, o.killed && !fake ? b.bet * spec.multiplier : 0, fake),
            );
          } else if (o.kind === 'expire' && bullets.length > 0) {
            const b = bullets[bullets.length - 1];
            if (b !== undefined) events.push({ type: 'bulletExpired', bulletId: b.id });
          }
          m.applyFrame(frame(tick++, events));
          expect(conserved(m)).toBe(TOTAL_CHIPS);
          for (const s of m.state.seats) expect(s.chips).toBeGreaterThanOrEqual(0);
        }
        expect(m.inconsistencies).toBe(0);
      }),
      { numRuns: 200 },
    );
  });
});
