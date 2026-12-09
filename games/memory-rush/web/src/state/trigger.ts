// 扳機（art-direction §8、netcode §6 第 1 步）：把「玩家想開火」和「真的送出一發」分開。
// 按下就想開一發；按住就是一直想開；冷卻中按的那一下先記住（最多一發），冷卻一到補開。
// 純邏輯：時間與開火動作由呼叫端傳入，不碰 DOM、PixiJS 或時間來源。
import { RejectReason } from '../shared/rules';

/** 開火來源。各佔一個位元：兩個同時按著時，放開一個照樣連射。 */
export const TriggerSource = { Pointer: 1, Key: 2 } as const;
export type TriggerSource = (typeof TriggerSource)[keyof typeof TriggerSource];

/** 一次嘗試的結果，依 Game.requestFire 的回傳值分類。 */
type Outcome = 'fired' | 'cooling' | 'blocked';

function classify(r: number): Outcome {
  if (r > 0) return 'fired';
  // 只有冷卻是暫時的：等一下就會過
  if (r === -RejectReason.RateLimited) return 'cooling';
  // 籌碼不夠、不在對局中、押注或角度不合法、送不出去（0）：等也不會好，停下來，要玩家重新按
  return 'blocked';
}

/** 嘗試之後扳機怎麼變。 */
const AFTER: Readonly<Record<Outcome, { keepQueued: boolean; keepHeld: boolean }>> = {
  fired: { keepQueued: false, keepHeld: true },
  cooling: { keepQueued: true, keepHeld: true },
  blocked: { keepQueued: false, keepHeld: false },
};

export class Trigger {
  /** 按著的來源（位元集合）。 */
  private held = 0;
  /** 有一下按下還沒開出去（最多記一發）。 */
  private queued = false;

  /** 按下：想開一發；之後按著就一直想開。呼叫端接著要 poll，按下的當下才會開出第一發。 */
  press(src: TriggerSource): void {
    this.held |= src;
    this.queued = true;
  }

  /** 放開：不再連射。已經記住的那一發照樣在冷卻一到時補開。 */
  release(src: TriggerSource): void {
    this.held &= ~src;
  }

  /**
   * 靜下來：沒有按著的來源，也沒有記住的那一發。不重新按下就不會再開（被擋下時 held 已清成 0，也算）。
   * L4 以它判斷「放開之後的補開已經結束」，不用測試端的計時去猜（lessons L-902）。
   */
  get idle(): boolean {
    return this.held === 0 && !this.queued;
  }

  /** 全部放開、連記住的那一發也丟掉（視窗失焦、切到背景、換房間）。 */
  releaseAll(): void {
    this.held = 0;
    this.queued = false;
  }

  /**
   * 每幀與按下的當下呼叫。沒有想開、或本地冷卻還沒到（now < readyAt）就不試；否則呼叫 attempt 試一次，
   * 回傳它的結果（client_seq、−RejectReason 或 0；沒試回傳 0）。被擋下就停，不每幀重試。
   */
  poll(now: number, readyAt: number, attempt: () => number): number {
    if ((!this.queued && this.held === 0) || now < readyAt) return 0;
    const r = attempt();
    const next = AFTER[classify(r)];
    if (!next.keepQueued) this.queued = false;
    if (!next.keepHeld) this.held = 0;
    return r;
  }
}
