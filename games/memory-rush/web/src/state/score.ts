// game-rules §9：排名分數 = 期末籌碼 + 庫存按結算行情的估值。
import { NUM_KINDS, PRICE_ONE, kindSpec } from '../shared/rules';

/** Σ_k (units × M_k × P_k) / 10000，逐 kind 向零截斷。 */
export function inventoryValue(inventory: readonly number[], prices: readonly number[]): number {
  let v = 0;
  for (let k = 0; k < NUM_KINDS; k++) {
    const units = inventory[k] ?? 0;
    v += Math.trunc((units * kindSpec(k + 1).multiplier * (prices[k] ?? 0)) / PRICE_ONE);
  }
  return v;
}

export interface Standing {
  readonly seat: number;
  readonly chips: number;
  readonly score: number;
}

/** 名次（1 起算），以座位為索引：score 高者在前；同分比 chips；再同比座位小者。 */
export function ranks(standings: readonly Standing[]): number[] {
  const order = [...standings].sort(
    (a, b) => b.score - a.score || b.chips - a.chips || a.seat - b.seat,
  );
  const out: number[] = standings.map(() => 0);
  order.forEach((s, i) => {
    out[s.seat] = i + 1;
  });
  return out;
}
