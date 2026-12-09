// 四種網路條件（docs/handoff/07 A 節、docs/acceptance/A4.md）。數值只定義在這裡，測試與遊戲一律引用。
// latencyMs 是加在「往返」上的延遲：上行、下行各一半。ui-kit 的連線面板規格也是這個意思
// （「注入 150 ms 延遲時，面板的延遲落在 150 ms 加上基準延遲的合理範圍內」，screens-and-states.md §3）。
import { MAX_RETRIES } from './shaper';

export const PROFILE_NAMES = ['baseline', 'light', 'medium', 'severe'] as const;
export type ProfileName = (typeof PROFILE_NAMES)[number];

export interface NetProfile {
  /** 條件名稱；自訂條件用 'custom'。 */
  readonly name: ProfileName | 'custom';
  /** 給人看的名稱（報告與測試標題用）。 */
  readonly label: string;
  /** 加在往返時間上的延遲（ms），上下行各一半。 */
  readonly latencyMs: number;
  /** 往返時間的變動幅度（ms）：沒掉包時，往返落在 latencyMs ± jitterMs，均勻分布。 */
  readonly jitterMs: number;
  /** 每一則訊息、每個方向被掉包的機率（0 ≤ loss < 1）。TCP 會重傳，所以掉包換算成延遲，不會真的少一則（README「模型」）。 */
  readonly loss: number;
  /**
   * 一則訊息最多連續重傳幾次（0 到 8 的整數），不設就是 8；再掉就當作送到。給自訂的高掉包條件用：
   * 測試要算得出網路最多讓它等多久（maxOneWayMs），掉包 50% 又不設上限時，一則訊息可以等到 51 秒（L-1002）。
   */
  readonly maxRetries?: number | undefined;
}

export const PROFILES: Readonly<Record<ProfileName, NetProfile>> = {
  baseline: { name: 'baseline', label: '基準', latencyMs: 0, jitterMs: 0, loss: 0 },
  light: { name: 'light', label: '輕度（80 ms、0.5%）', latencyMs: 80, jitterMs: 0, loss: 0.005 },
  medium: {
    name: 'medium',
    label: '中等（150 ms、抖動 30 ms、2%）',
    latencyMs: 150,
    jitterMs: 30,
    loss: 0.02,
  },
  severe: {
    name: 'severe',
    label: '惡劣（300 ms、抖動 80 ms、3%）',
    latencyMs: 300,
    jitterMs: 80,
    loss: 0.03,
  },
};

/** 結構驗證：回傳錯誤訊息清單，空的代表合格。 */
export function validateProfile(p: NetProfile): string[] {
  const errs: string[] = [];
  const finite = (v: number): boolean => Number.isFinite(v);
  if (!finite(p.latencyMs) || p.latencyMs < 0)
    errs.push(`延遲要是 ≥ 0 的數：${String(p.latencyMs)}`);
  if (!finite(p.jitterMs) || p.jitterMs < 0) errs.push(`抖動要是 ≥ 0 的數：${String(p.jitterMs)}`);
  // 抖動不得大於延遲：單程延遲 = 延遲/2 ± 抖動/2，超過時會出現負的延遲
  if (finite(p.jitterMs) && finite(p.latencyMs) && p.jitterMs > p.latencyMs) {
    errs.push(`抖動（${String(p.jitterMs)}）不得大於延遲（${String(p.latencyMs)}）`);
  }
  if (!finite(p.loss) || p.loss < 0 || p.loss >= 1)
    errs.push(`掉包率要在 [0, 1) 之間：${String(p.loss)}`);
  const r = p.maxRetries;
  if (r !== undefined && !(Number.isInteger(r) && r >= 0 && r <= MAX_RETRIES))
    errs.push(`最多重傳次數要是 0 到 ${String(MAX_RETRIES)} 的整數：${String(r)}`);
  return errs;
}

/** 名稱或自訂條件 → 驗證過的條件；不合格就丟錯。 */
export function resolveProfile(p: ProfileName | NetProfile): NetProfile {
  const profile = typeof p === 'string' ? PROFILES[p] : p;
  const errs = validateProfile(profile);
  if (errs.length > 0) throw new Error(`網路條件不合格：${errs.join('；')}`);
  return profile;
}
