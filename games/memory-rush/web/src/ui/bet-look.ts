// 押注鈕的外觀（art-direction §8、版面與狀態稿 §5.4）。不碰 DOM，HUD 每幀問一次。
import { Phase, isPlayingPhase } from '../shared/rules';

/** normal 一般；poor 籌碼不夠（變暗，還能選）；off 結算後停用。 */
export type BetLook = 'normal' | 'poor' | 'off';

export function betLook(phase: number, chips: number, bet: number): BetLook {
  if (phase === Phase.Settling || phase === Phase.Closed) return 'off';
  return isPlayingPhase(phase) && chips < bet ? 'poor' : 'normal';
}
