// 排程器的性質測試：四種條件的往返延遲、抖動範圍、掉包率、保序（A4 的四種網路條件；README「模型」）。
// 固定種子清單加一個隨機種子；失敗時訊息帶種子（AGENTS.md「慣例」）。
import { describe, expect, test } from 'vitest';
import {
  PROFILES,
  PROFILE_NAMES,
  resolveProfile,
  validateProfile,
  type NetProfile,
} from './profiles';
import {
  Lane,
  MAX_RETRIES,
  MIN_RTO_MS,
  maxOneWayMs,
  mulberry32,
  retransmitTimeout,
} from './shaper';

const SEEDS = [1, 2, 42, 20261209, Math.floor(Math.random() * 2 ** 31)];
const N = 20_000;

/** 一來一回：上行與下行各一條 Lane，訊息之間隔 gap 毫秒送出。回傳每次的往返延遲與受掉包影響的次數。 */
function roundTrips(p: NetProfile, seed: number, gap = 50): { rtts: number[]; penalized: number } {
  const rand = mulberry32(seed);
  const up = new Lane(() => p, rand);
  const down = new Lane(() => p, rand);
  const rtts: number[] = [];
  let penalized = 0;
  for (let i = 0; i < N; i++) {
    const t0 = i * gap;
    const a = up.schedule(t0);
    const b = down.schedule(a);
    rtts.push(b - t0);
    penalized += up.lastPenaltyMs > 0 ? 1 : 0;
    penalized += down.lastPenaltyMs > 0 ? 1 : 0;
  }
  return { rtts, penalized };
}

const mean = (xs: readonly number[]): number => xs.reduce((s, x) => s + x, 0) / xs.length;

describe('四種條件的資料', () => {
  test('名稱、數值與 07 驗收條件 A 節一致', () => {
    expect(PROFILE_NAMES).toEqual(['baseline', 'light', 'medium', 'severe']);
    expect(PROFILES.baseline).toMatchObject({ latencyMs: 0, jitterMs: 0, loss: 0 });
    expect(PROFILES.light).toMatchObject({ latencyMs: 80, jitterMs: 0, loss: 0.005 });
    expect(PROFILES.medium).toMatchObject({ latencyMs: 150, jitterMs: 30, loss: 0.02 });
    expect(PROFILES.severe).toMatchObject({ latencyMs: 300, jitterMs: 80, loss: 0.03 });
  });

  test('每一筆都通過結構驗證', () => {
    for (const name of PROFILE_NAMES) expect(validateProfile(PROFILES[name])).toEqual([]);
  });

  test('用名稱取條件，拿到的就是那一筆', () => {
    for (const name of PROFILE_NAMES) expect(resolveProfile(name)).toBe(PROFILES[name]);
  });

  test.each([
    [{ latencyMs: -1, jitterMs: 0, loss: 0 }, '延遲'],
    [{ latencyMs: 50, jitterMs: 60, loss: 0 }, '抖動'],
    [{ latencyMs: 50, jitterMs: 0, loss: 1 }, '掉包'],
    [{ latencyMs: 50, jitterMs: 0, loss: Number.NaN }, '掉包'],
    [{ latencyMs: 50, jitterMs: 0, loss: 0.5, maxRetries: -1 }, '重傳'],
    [{ latencyMs: 50, jitterMs: 0, loss: 0.5, maxRetries: MAX_RETRIES + 1 }, '重傳'],
    [{ latencyMs: 50, jitterMs: 0, loss: 0.5, maxRetries: 1.5 }, '重傳'],
  ])('不合理的條件被擋下：%o', (bad, word) => {
    const errs = validateProfile({ name: 'custom', label: 'x', ...bad });
    expect(errs.join('\n')).toContain(word);
  });
});

describe.each(SEEDS)('種子 %i', (seed) => {
  test('基準：不加任何延遲', () => {
    const { rtts, penalized } = roundTrips(PROFILES.baseline, seed);
    expect(Math.max(...rtts), `seed=${String(seed)}`).toBe(0);
    expect(penalized).toBe(0);
  });

  test.each(['light', 'medium', 'severe'] as const)('%s：沒掉包的往返落在 延遲 ± 抖動', (name) => {
    const p = PROFILES[name];
    const noLoss = { ...p, loss: 0 };
    // 間隔 1 秒：遠大於抖動，保序不會把後一則往後推，量到的是單純的延遲分布（保序的效果另一個測試驗）
    const { rtts } = roundTrips(noLoss, seed, 1000);
    const msg = `seed=${String(seed)} ${name}`;
    expect(Math.min(...rtts), msg).toBeGreaterThanOrEqual(p.latencyMs - p.jitterMs - 1e-9);
    expect(Math.max(...rtts), msg).toBeLessThanOrEqual(p.latencyMs + p.jitterMs + 1e-9);
    // 平均往返 = 延遲（兩個方向各一半）；N=20000 時樣本平均的標準誤遠小於 1 ms
    expect(Math.abs(mean(rtts) - p.latencyMs), msg).toBeLessThan(1);
  });

  test.each(['light', 'medium', 'severe'] as const)(
    '%s：受掉包影響的訊息比例接近設定值',
    (name) => {
      const p = PROFILES[name];
      const { penalized } = roundTrips(p, seed);
      const rate = penalized / (2 * N);
      // 二項分布：4 個標準差內
      const sd = Math.sqrt((p.loss * (1 - p.loss)) / (2 * N));
      expect(
        Math.abs(rate - p.loss),
        `seed=${String(seed)} ${name} rate=${String(rate)}`,
      ).toBeLessThan(4 * sd);
    },
  );

  test.each(['light', 'medium', 'severe'] as const)(
    '%s：同一方向的送達順序不變（TCP 保序）',
    (name) => {
      const rand = mulberry32(seed);
      const lane = new Lane(() => PROFILES[name], rand);
      let last = -Infinity;
      for (let i = 0; i < N; i++) {
        const at = lane.schedule(i * 5);
        expect(at, `seed=${String(seed)} i=${String(i)}`).toBeGreaterThanOrEqual(last);
        last = at;
      }
    },
  );
});

describe('掉包換算成重傳延遲', () => {
  test('重傳逾時 = max(200 ms, 延遲 + 2 × 抖動)（RFC 6298 §2 的 SRTT + 4·RTTVAR，Linux 下限 200 ms）', () => {
    expect(MIN_RTO_MS).toBe(200);
    expect(retransmitTimeout(PROFILES.light)).toBe(200);
    expect(retransmitTimeout(PROFILES.medium)).toBe(210);
    expect(retransmitTimeout(PROFILES.severe)).toBe(460);
  });

  test('連續掉包時重傳逾時加倍（指數退避）', () => {
    // 前兩次都掉、第三次送到：多等 460 + 920
    const seq = [0.5, 0.0, 0.0, 0.99];
    let i = 0;
    const lane = new Lane(
      () => PROFILES.severe,
      () => seq[i++] ?? 0.99,
    );
    const at = lane.schedule(0);
    expect(lane.lastPenaltyMs).toBe(460 + 920);
    expect(at).toBe(150 + 460 + 920);
  });

  test('條件中途切換：下一則訊息就照新條件，不會比先前的訊息早到', () => {
    let p: NetProfile = PROFILES.severe;
    const lane = new Lane(
      () => p,
      () => 0.5,
    );
    const first = lane.schedule(0);
    p = PROFILES.baseline;
    const second = lane.schedule(1);
    expect(first).toBe(150);
    expect(second).toBe(150);
  });
});

describe('一則訊息最多等多久（測試的時間要算得出上限，L-1002）', () => {
  test('單程上限 = 延遲/2 + 抖動/2 + 重傳逾時 × (2^最多重傳次數 − 1)；不設時最多重傳 8 次', () => {
    expect(MAX_RETRIES).toBe(8);
    expect(maxOneWayMs(PROFILES.baseline)).toBe(0);
    expect(maxOneWayMs({ ...PROFILES.severe, loss: 0 })).toBe(150 + 40);
    expect(maxOneWayMs(PROFILES.light)).toBe(40 + 200 * 255);
    expect(maxOneWayMs({ ...PROFILES.medium, maxRetries: 2 })).toBe(75 + 15 + 210 * 3);
    expect(maxOneWayMs({ ...PROFILES.medium, maxRetries: 0 })).toBe(75 + 15);
  });

  test('結構驗證：最多重傳次數是 0 到 8 的整數，不設也合格', () => {
    for (const maxRetries of [0, 1, MAX_RETRIES, undefined]) {
      expect(validateProfile({ ...PROFILES.severe, name: 'custom', maxRetries })).toEqual([]);
    }
  });

  test.each([0, 1, 3, MAX_RETRIES])(
    '最多重傳 %i 次：連續送很多則、掉包 90%，每一則（含被前面擋住的）都不超過單程上限，上限也真的碰得到',
    (maxRetries) => {
      for (const seed of SEEDS) {
        const p: NetProfile = { ...PROFILES.severe, name: 'custom', loss: 0.9, maxRetries };
        const lane = new Lane(() => p, mulberry32(seed));
        const bound = maxOneWayMs(p);
        let worst = 0;
        for (let i = 0; i < 2000; i++) {
          // 每 5 ms 一則：遠小於重傳逾時，後一則常被前一則擋住（保序），上限也要涵蓋這種情況
          const now = i * 5;
          worst = Math.max(worst, lane.schedule(now) - now);
        }
        const msg = `seed=${String(seed)} maxRetries=${String(maxRetries)}`;
        expect(worst, msg).toBeLessThanOrEqual(bound + 1e-9);
        // 掉包 90% 時連掉到上限的機率不低：上限不是寫鬆的數字
        expect(worst, msg).toBeGreaterThan(bound - p.jitterMs);
      }
    },
  );
});
