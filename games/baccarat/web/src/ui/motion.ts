// 動效的觸發條件（art-direction §6）：只看兩次畫面之間的變化，不另開計時器、不改狀態。純函式，table.ts 照這裡決定播不播。
import type { AreaView } from '../state/view';

/** 這一區「還沒確認的注」那張籤的字；沒有就是空字串。 */
export function draftOf(a: AreaView): string {
  return a.chips.find((t) => t.kind === 'draft')?.text ?? '';
}

/** 草稿那張籤的金額（字裡的數字，千位逗號去掉）；沒有草稿就是 0。 */
export function draftAmount(a: AreaView): number {
  const digits = draftOf(a).replace(/\D/g, '');
  return digits === '' ? 0 : Number(digits);
}

/**
 * 籌碼要不要從籌碼列飛到這一區：草稿的金額比上一次畫的大（點了押注區、或押上局）。
 * 比金額不比字：籤的字首會在「押」與「加押」之間換，金額沒變就不算下注。
 */
export function chipFlies(before: number, a: AreaView): boolean {
  return draftAmount(a) > before;
}

/** 飛的那一枚：不超過這次加的金額裡最大的面額（押上局時就是上局那一區的大小）；比最小的還少時用最小的。 */
export function flyingChip(delta: number, denoms: readonly number[]): number {
  const fit = denoms.filter((d) => d <= delta);
  return fit.length > 0 ? Math.max(...fit) : Math.min(...denoms);
}

/** 積分要不要閃金色：這局贏了，而且積分的字和上一次畫的不一樣。第一次畫不算。 */
export function balanceGlows(before: string, after: string, up: boolean): boolean {
  return up && before !== '' && after !== before;
}
