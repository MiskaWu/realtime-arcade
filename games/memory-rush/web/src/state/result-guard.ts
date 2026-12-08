// 結算面板的防誤觸（art-direction §7）：面板跳出來時還在按的人，不會按到它的按鈕。
// 只看時間不夠：按著撐過時間才放開、或一直連點，放開或下一下就按到了。所以要等玩家真的停手。
// 純邏輯：時間由呼叫端傳入。

/** 面板出現後至少多久才能按。 */
export const RESULT_GUARD_MS = 1000;
/** 還要連續多久沒有按下也沒有放開。 */
export const RESULT_QUIET_MS = 500;

/** 會按到按鈕的輸入（指標、空白鍵、Enter）：現在按著哪些、最後一次按下或放開是什麼時候。 */
export class HeldInputs {
  private readonly down = new Set<string>();
  private lastAt = -Infinity;

  press(id: string, now: number): void {
    this.down.add(id);
    this.lastAt = now;
  }

  /** 放開也算動作：瀏覽器可能在放開之後才合成 click。 */
  release(id: string, now: number): void {
    if (this.down.delete(id)) this.lastAt = now;
  }

  /** 視窗失焦、切到背景：之後的放開收不到。 */
  releaseAll(): void {
    this.down.clear();
  }

  quietFor(ms: number, now: number): boolean {
    return this.down.size === 0 && now - this.lastAt >= ms;
  }
}

/** shownAt 出現的面板，現在可以按了嗎。 */
export function resultReady(shownAt: number, now: number, held: HeldInputs): boolean {
  return now - shownAt >= RESULT_GUARD_MS && held.quietFor(RESULT_QUIET_MS, now);
}
