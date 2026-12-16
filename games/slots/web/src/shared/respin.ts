// 鎖定重轉的播放步驟（game-rules §9.2、§12.5）：從一局的面額與子局算出每一轉新鎖住哪幾格、剩幾次、鎖住幾格、累計多少積分。
// 只做算術，不碰畫面；剩餘次數不在紀錄裡，前後兩轉的面額一比就知道有沒有出新的。
import type { HoldRespin, Round, TitleView, Win } from './domain';

/** 一個時間點的盤面：觸發時，或某一轉結束時。 */
export interface HoldStep {
  /** 每格的積分（面額 × 線注），與盤面對齊、空格 0。 */
  readonly credits: readonly number[];
  /** 這一轉新鎖住的格子（盤面的索引）；觸發時是全部晶簇。 */
  readonly fresh: readonly number[];
  /** 這一步之後還剩幾次重轉。 */
  readonly left: number;
  readonly locked: number;
  /** 鎖住的積分總和。 */
  readonly sum: number;
}

export interface HoldPlan {
  readonly start: HoldStep;
  /** 依轉次。 */
  readonly spins: readonly HoldStep[];
  readonly cells: number;
  /** 路數的贏分（積分），收集之前就有。 */
  readonly base: number;
  /** 收集的積分（全部面額的和）。 */
  readonly collected: number;
  /** 滿盤獎的積分；沒有全滿是 0。 */
  readonly bonus: number;
}

/**
 * 鎖定重轉自己付的贏分（收集、滿盤獎）：符號是觸發的那個 scatter（engine.md §5.6 第 4 步）。
 * 不能用線號分：路數的贏分線號也是 0。判獎機制不會付這個符號（V8：觸發符號沒有賠付列），所以用符號分不會誤判。
 */
/** 這一款的鎖定重轉參數（款式資料的 feature）；沒有鎖定重轉是 null。 */
export function holdOf(t: Pick<TitleView, 'feature'>): HoldRespin | null {
  const f = t.feature;
  return f?.kind === 'hold-respin' ? f : null;
}

export function isFeatureWin(t: Pick<TitleView, 'feature'>, w: Win): boolean {
  return t.feature?.kind === 'hold-respin' && w.symbol === t.feature.symbol;
}

/** 沒有觸發的局是 null。贏分明細的最後一筆（全滿時是最後兩筆）是收集與滿盤獎（§9.2）。 */
export function holdPlan(r: Round, f: HoldRespin): HoldPlan | null {
  if (r.values.length === 0) return null;
  const toCredits = (v: readonly number[]): number[] => v.map((x) => x * r.lineBet);
  const start = step(toCredits(r.values), null, f.respins);
  let prev = start;
  const spins = r.subs.map((s) => {
    const next = step(toCredits(s.values), prev, f.respins);
    prev = next;
    return next;
  });
  const extra = r.wins.filter((w) => isFeatureWin({ feature: f }, w));
  const collected = extra[0]?.amount ?? 0;
  const bonus = extra[1]?.amount ?? 0;
  return {
    start,
    spins,
    cells: r.values.length,
    base: r.totalWin - collected - bonus,
    collected,
    bonus,
  };
}

function step(credits: readonly number[], prev: HoldStep | null, respins: number): HoldStep {
  const fresh: number[] = [];
  let sum = 0;
  credits.forEach((c, i) => {
    sum += c;
    if (c > 0 && (prev === null || prev.credits[i] === 0)) fresh.push(i);
  });
  const left = prev === null || fresh.length > 0 ? respins : prev.left - 1;
  return { credits, fresh, left, locked: credits.filter((c) => c > 0).length, sum };
}
