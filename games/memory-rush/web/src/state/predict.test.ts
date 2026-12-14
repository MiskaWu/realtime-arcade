// 預測與回滾（netcode §6），以假時間測試。
import fc from 'fast-check';
import { describe, expect, it } from 'vitest';
import { Phase, RejectReason } from '../shared/rules';
import { FIRE_SPACING_MS } from './fire-spacing';
import { ACK_TIMEOUT_MS, CONVERGE_MS, Predictor, SUSPICIOUS_TIMEOUTS } from './predict';

const SEAT = 0;
const ANGLE = 3072;

function fire(p: Predictor, now: number, bet = 2, renderTick = 100, lEst = 200) {
  return p.create(now, SEAT, ANGLE, bet, renderTick, lEst);
}

describe('預檢', () => {
  const base = {
    phase: Phase.Playing,
    seat: SEAT,
    angle: ANGLE,
    bet: 2,
    spendableChips: 10,
    now: 1000,
  };

  it('合法輸入通過', () => {
    expect(new Predictor().precheck(base)).toBe(0);
  });

  it.each([
    ['開局前', { phase: Phase.Countdown }, RejectReason.NotPlaying],
    ['押注 3', { bet: 3 }, RejectReason.InvalidBet],
    ['角度超出', { angle: 100 }, RejectReason.InvalidAngle],
    ['籌碼不足', { spendableChips: 1 }, RejectReason.InsufficientChips],
  ] as const)('%s', (_name, patch, want) => {
    expect(new Predictor().precheck({ ...base, ...patch })).toBe(want);
  });

  it('本地冷卻：間隔不足 225 ms 不送', () => {
    const p = new Predictor();
    fire(p, 1000);
    expect(p.precheck({ ...base, now: 1000 + FIRE_SPACING_MS - 1 })).toBe(RejectReason.RateLimited);
    expect(p.precheck({ ...base, now: 1000 + FIRE_SPACING_MS })).toBe(0);
  });
});

describe('預測子彈', () => {
  it('client_seq 從 1 遞增；未確認的押注計入 pendingBets', () => {
    const p = new Predictor();
    expect(fire(p, 0, 5).clientSeq).toBe(1);
    expect(fire(p, 300, 2).clientSeq).toBe(2);
    expect(p.pendingBets()).toBe(7);
  });

  it('按下即出膛：τ=0 年齡 0，之後單調增加，Tc 後與權威時間軸重合', () => {
    const p = new Predictor();
    const pr = fire(p, 0, 1, 100, 200);
    expect(p.visualAge(pr, 0)).toBe(0);
    let prev = 0;
    for (let t = 10; t <= 1000; t += 10) {
      const a = p.visualAge(pr, t);
      expect(a).toBeGreaterThanOrEqual(prev);
      prev = a;
    }
    expect(p.visualAge(pr, CONVERGE_MS)).toBeCloseTo((CONVERGE_MS - 200) / 50, 9);
    expect(p.visualAge(pr, 800)).toBeCloseTo((800 - 200) / 50, 9);
  });

  it('ack 綁定：視覺年齡連續，收斂後等於權威年齡', () => {
    const p = new Predictor();
    const pr = fire(p, 0, 1, 100, 200);
    const before = p.visualAge(pr, 120);
    // 實際 fire_tick = 104 → L = (104 − 100) × 50 = 200 ms 以外的值也要能接上
    expect(p.bind(1, 42, 105, 120)).toBe(true);
    expect(p.visualAge(pr, 120)).toBeCloseTo(before, 9);
    expect(pr.lMs).toBe(250);
    const end = pr.convergeEnd;
    expect(p.visualAge(pr, end)).toBeCloseTo((end - 250) / 50, 9);
    expect(p.ageForBullet(42, 200)).toBeGreaterThan(0);
    expect(p.pendingBets()).toBe(0);
    // 收斂完成就移出，之後照權威時間軸畫
    p.update(end);
    expect(p.active).toHaveLength(0);
    expect(Number.isNaN(p.ageForBullet(42, end))).toBe(true);
    expect(p.history[0]).toMatchObject({ clientSeq: 1, status: 'bound', bulletId: 42 });
  });

  it('綁定後的視覺年齡在任何 ack 時機都連續（性質）', () => {
    fc.assert(
      fc.property(
        fc.integer({ min: 0, max: 900 }),
        fc.integer({ min: 0, max: 400 }),
        fc.integer({ min: 95, max: 115 }),
        (ackAt, lEst, fireTick) => {
          const p = new Predictor();
          const pr = fire(p, 0, 1, 100, lEst);
          const before = p.visualAge(pr, ackAt);
          p.bind(1, 1, fireTick, ackAt);
          expect(Math.abs(p.visualAge(pr, ackAt) - before)).toBeLessThan(1e-9);
          expect(p.visualAge(pr, pr.convergeEnd)).toBeCloseTo(
            Math.max(0, (pr.convergeEnd - pr.lMs) / 50),
            9,
          );
        },
      ),
    );
  });
});

describe('回滾', () => {
  it('FireRejected：移除預測、押注加回；冷卻被拒從現在重新計時', () => {
    const p = new Predictor();
    fire(p, 0, 5);
    fire(p, 250, 2);
    expect(p.pendingBets()).toBe(7);
    const removed = p.reject(2, RejectReason.RateLimited, 300);
    expect(removed?.bet).toBe(2);
    expect(p.pendingBets()).toBe(5);
    expect(p.lastLocalFireAt).toBe(300);
    expect(p.history[1]).toMatchObject({
      clientSeq: 2,
      status: 'rejected',
      reason: RejectReason.RateLimited,
    });
  });

  it('1 秒沒有 ack 也沒有 reject 視同被拒；連續發生標記可疑', () => {
    const p = new Predictor();
    fire(p, 0);
    fire(p, 300);
    expect(p.update(ACK_TIMEOUT_MS - 1)).toBe(0);
    expect(p.update(ACK_TIMEOUT_MS)).toBe(1);
    expect(p.update(ACK_TIMEOUT_MS + 300)).toBe(1);
    expect(p.pendingBets()).toBe(0);
    expect(p.consecutiveTimeouts).toBeGreaterThanOrEqual(SUSPICIOUS_TIMEOUTS);
    fire(p, 2000);
    p.bind(3, 9, 140, 2100);
    expect(p.consecutiveTimeouts).toBe(0);
  });

  it('重連：已處理的看快照子彈、未處理的回滾、client_seq 接續', () => {
    const p = new Predictor();
    fire(p, 0); // 1：已處理且有子彈
    fire(p, 300); // 2：已處理但沒有子彈（被拒或已結算）
    fire(p, 600); // 3：未處理
    p.onSnapshot(SEAT, 2, [{ id: 77, seat: SEAT, clientSeq: 1, fireTick: 50 }], 700, true);
    expect(p.active.map((x) => [x.clientSeq, x.bound, x.bulletId])).toEqual([[1, true, 77]]);
    // 3 可能還在路上（舊連線送出、伺服器之後才收），不得重用（lessons L-003）
    expect(p.nextSeq).toBe(4);
    expect(p.history.map((h) => h.status)).toEqual(['bound', 'dropped', 'dropped']);
  });

  it('快照的 last_client_seq 落後本地已送出的序號時，下一發仍大於本地最後一發（L-003）', () => {
    fc.assert(
      fc.property(
        fc.integer({ min: 1, max: 30 }),
        fc.integer({ min: 0, max: 40 }),
        fc.boolean(),
        (sent, snapSeq, reconnect) => {
          const p = new Predictor();
          for (let i = 0; i < sent; i++) {
            p.create(i * 300, SEAT, 3000, 1, 10 + i * 6, 150);
          }
          const lastSent = p.nextSeq - 1;
          p.onSnapshot(SEAT, snapSeq, [], sent * 300, reconnect);
          const next = p.create(sent * 300 + 300, SEAT, 3000, 1, 400, 150).clientSeq;
          expect(next).toBeGreaterThan(lastSent);
          expect(next).toBeGreaterThan(snapSeq);
        },
      ),
    );
  });

  it('去同步修復（非重連）：未處理的保留、client_seq 不倒退', () => {
    const p = new Predictor();
    fire(p, 0);
    fire(p, 300);
    p.onSnapshot(SEAT, 0, [], 400, false);
    expect(p.active).toHaveLength(2);
    expect(p.nextSeq).toBe(3);
  });
});

describe('結果紀錄帶按下的時間（測試鉤子用，lessons L-902）', () => {
  it('每一筆記下建立那一發時的本地時間', () => {
    const p = new Predictor();
    p.create(1000, 0, 3072, 1, 0, 200);
    p.create(1300, 0, 3072, 1, 0, 200);
    expect(p.history.map((h) => h.pressedAt)).toEqual([1000, 1300]);
  });
});
