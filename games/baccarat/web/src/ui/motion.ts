// 動效的觸發條件（art-direction §6）：只看兩次畫面之間的變化，不另開計時器、不改狀態。純函式，table.ts 照這裡決定播不播。
import type { Area } from '../shared/rules';
import { AREAS, CHIPS, PAYOUTS } from '../shared/rules';
import type { Step } from '../state/show';
import type { AreaView, View } from '../state/view';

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

// ── 一局的演出（art-direction §6、§6.1）

/** 一枚飛的籌碼：從哪裡飛到哪裡、用哪個面額的圖。 */
export interface Flight {
  readonly from: Area | 'dealer';
  readonly to: Area | 'dealer' | 'balance';
  readonly chip: number;
}

/** 開出這個勝方時，押這一區是輸（派彩表的分子是 0）。和局時閒、莊是退回，不算輸。 */
const loses = (area: Area, winner: Area): boolean => PAYOUTS[area][winner][0] === 0;

/**
 * 結果演出換步時飛哪幾枚籌碼：收（輸的區、有人押的，各一枚飛向莊家）、派（莊家一枚飛到勝方區）、
 * 飛向玩家（自己有拿回的區各一枚飛向積分）。沒換步、跳步到最後、減少動態都不飛。
 */
export function flightsFor(
  before: Step,
  after: Step,
  v: Pick<View, 'winner' | 'areas'>,
  reduced: boolean,
): Flight[] {
  const w = v.winner;
  if (reduced || before === after || w === null) return [];
  switch (after) {
    case 'collect':
      return AREAS.filter((a) => loses(a, w) && v.areas[a].stake > 0).map((a) => ({
        from: a,
        to: 'dealer',
        chip: flyingChip(v.areas[a].stake, CHIPS),
      }));
    case 'payout': {
      const stake = v.areas[w].stake;
      return stake > 0 ? [{ from: 'dealer', to: w, chip: flyingChip(stake, CHIPS) }] : [];
    }
    case 'home':
      return AREAS.filter((a) => v.areas[a].back > 0).map((a) => ({
        from: a,
        to: 'balance',
        chip: flyingChip(v.areas[a].back, CHIPS),
      }));
    case 'none':
    case 'win':
    case 'land':
    case 'done':
      return [];
  }
}

/** 「停止下注」：上一次畫的時候還在倒數，這次已截止。重連進來就是已截止的不算。 */
export function stopBanner(wasCounting: boolean, v: Pick<View, 'counting' | 'phase'>): boolean {
  return wasCounting && !v.counting && v.phase === 'closing';
}

/** 路單最新一顆落下：結果演出走到「籌碼到了」那一步。略過、重連直接到最後的不落。 */
export function beadDrops(before: Step, after: Step): boolean {
  return before !== after && after === 'land';
}

/** 瞇牌掀開的比例（0–1）；減少動態時只有 0、1/3、2/3、1 三段。 */
export function squeezeShown(progress: number, reduced: boolean): number {
  const p = Math.min(1, Math.max(0, progress));
  return reduced ? Math.floor(p * 3 + 1e-9) / 3 : p;
}
