// 慶祝的演出計畫（game-rules §12.3、§16）：由款式、總贏分、總押注與「減少動態、接管的流程」決定，畫面層（ui/celebrate.ts）照計畫演。
// 純函式：時間由呼叫端給（從慶祝開始算的毫秒），不碰時鐘與 DOM。
import type { FxTiers, TitleView } from '../shared/domain';
import { atLeast, tierOf } from '../shared/tiers';
import type { Tier } from '../shared/tiers';

/** 各級跑分到總贏分的時間（§16）。 */
const COUNT_MS: Readonly<Record<Tier, number>> = { win: 1500, big: 3600, mega: 6000, top: 10000 };
/** 跑分跨過大獎、巨獎、頂級門檻的時刻；看板在這一刻升級、噴一次晶屑。 */
const CROSS_MS = { big: 800, mega: 4300, top: 7800 } as const;
/** 每跨過一級噴幾片晶屑。 */
const SHARDS = { big: 36, mega: 56, top: 72 } as const;
/** 角色從開始淡入到鎚落（§16：淡入 0.35、站定 0.4、揮下 0.25）。 */
const CUTIN_LEAD_MS = 1000;
/** 跑完之後看板停多久才自己收掉（§16）。 */
export const HOLD_MS = 3000;

type Crossed = keyof typeof CROSS_MS;
const CROSSED: readonly Crossed[] = ['big', 'mega', 'top'];

/** 看板寫的級名。 */
export const TIER_LABEL: Readonly<Record<Tier, string>> = {
  win: '贏分',
  big: '大獎',
  mega: '巨獎',
  top: '頂級',
};

export interface Burst {
  readonly at: number;
  readonly count: number;
}

/** 主題角色：at 開始出現，impact 是鎚落（轉輪區小震一下）；減少動態時 motion 是 false，只淡入淡出。 */
export interface Cutin {
  readonly at: number;
  readonly impact: number;
  readonly motion: boolean;
}

/**
 * 贏分欄怎麼寫（§12.3）：count 從 0 跑到總贏分（中獎級，沒有看板）；after 先空著，看板跑完或按略過才寫總贏分，
 * 中獎說明跟著一起出現，同一個畫面不會有兩個數字（大獎以上）；keep 不動（接管主鍵的追加流程播完時已經是總贏分）。
 */
export type PanelMode = 'count' | 'after' | 'keep';

export interface FxPlan {
  readonly fx: FxTiers;
  readonly tier: Tier;
  readonly total: number;
  readonly bet: number;
  /** 大獎以上：轉輪區下緣的看板、略過鍵。 */
  readonly board: boolean;
  readonly panel: PanelMode;
  /** 跑分的折點 [毫秒, 數字]，之間線性；最後一點是總贏分。 */
  readonly knots: readonly (readonly [number, number])[];
  readonly countMs: number;
  readonly bursts: readonly Burst[];
  readonly cutin: Cutin | null;
}

export interface FxOptions {
  readonly still: boolean;
  readonly takeover: boolean;
}

/** 這一局的慶祝；不是中獎（0、回收、打平）是 null（§12.3）。 */
export function fxPlan(t: TitleView, total: number, bet: number, o: FxOptions): FxPlan | null {
  const tier = tierOf(t.fx, total, bet);
  if (tier === null) return null;
  const board = atLeast(tier, 'big');
  const panel = panelMode(board, o.takeover);
  const base = { fx: t.fx, tier, total, bet, board, panel };
  if (o.still || (!board && panel === 'keep')) {
    return {
      ...base,
      knots: [[0, total]],
      countMs: 0,
      bursts: [],
      cutin: o.still ? cutinOf(t, tier, false) : null,
    };
  }
  const crossed = CROSSED.filter((k) => atLeast(tier, k));
  const knots: (readonly [number, number])[] = [[0, 0]];
  for (const k of crossed) knots.push([CROSS_MS[k], t.fx[k] * bet]);
  knots.push([COUNT_MS[tier], total]);
  return {
    ...base,
    knots,
    countMs: COUNT_MS[tier],
    bursts: crossed.map((k) => ({ at: CROSS_MS[k], count: SHARDS[k] })),
    cutin: cutinOf(t, tier, true),
  };
}

function panelMode(board: boolean, takeover: boolean): PanelMode {
  if (takeover) return 'keep';
  return board ? 'after' : 'count';
}

function cutinOf(t: TitleView, tier: Tier, motion: boolean): Cutin | null {
  const from = t.fx.cutin;
  if (from === undefined || !atLeast(tier, from)) return null;
  if (!motion) return { at: 0, impact: 0, motion };
  return { at: CROSS_MS[from] - CUTIN_LEAD_MS, impact: CROSS_MS[from], motion };
}

/** 慶祝開始後 ms 毫秒跑到的數字：整數、不回頭，跑完是總贏分。 */
export function valueAt(p: FxPlan, ms: number): number {
  let [t0, v0] = p.knots[0] ?? [0, p.total];
  for (const [t1, v1] of p.knots) {
    if (ms < t1) return Math.floor(v0 + ((v1 - v0) * (ms - t0)) / (t1 - t0));
    [t0, v0] = [t1, v1];
  }
  return p.total;
}

/**
 * 慶祝開始後 ms 毫秒還沒揭曉的贏分（§12.3）：贏分欄跑分或等看板的期間是總贏分，跑到總贏分（或略過跳到最後）起是 0。
 * 餘額扣掉它，和贏分欄同一刻寫上去，看板還在跑時不先透露結果。接管主鍵的追加流程播完時贏分欄已經是總贏分，一開始就是 0。
 */
export function unrevealedAt(p: FxPlan, ms: number): number {
  return p.panel === 'keep' || ms >= p.countMs ? 0 : p.total;
}

/** 看板此刻的級：跑到的數字到哪一級的門檻；還沒到大獎寫「贏分」。 */
export function tierAt(p: FxPlan, ms: number): Tier {
  return tierOf(p.fx, valueAt(p, ms), p.bet) ?? 'win';
}

/** 看板下面的「n 倍押注」，無條件捨去。 */
export function timesText(value: number, bet: number): string {
  return `${String(Math.floor(value / bet))} 倍押注`;
}

/** 按「略過」：跑分中跳到最後，跑完之後收掉（§12.3「略過」）。 */
export function skipStep(p: FxPlan, ms: number): 'jump' | 'close' {
  return ms < p.countMs ? 'jump' : 'close';
}
