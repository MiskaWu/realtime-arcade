// 開火的輸入（art-direction §8）：哪根手指（或滑鼠）按著、空白鍵是不是歸開火，只記在這裡。
// 「身體按著」和「扳機還想開」是兩回事：籌碼不夠時扳機停了，手指還在場地上，移動照樣瞄準、放開照樣算數。
// 離開的路徑（失焦、轉直向、離開房間）只要叫 releaseAll，不會漏清其中一份。
import { Trigger, TriggerSource } from './trigger';

export class FireInput {
  private readonly trigger = new Trigger();
  /** 按著場地的指標；第一根為準，其他的不理。 */
  private pointer: number | null = null;
  /** 在對局中按下、還沒放開的空白鍵。 */
  private space = false;

  /** 指標按下：扣扳機。已經有一根按著就不理，回傳 false。 */
  pointerDown(id: number): boolean {
    if (this.pointer !== null) return false;
    this.pointer = id;
    this.trigger.press(TriggerSource.Pointer);
    return true;
  }

  /** 這個指標的移動算不算瞄準：按著的那一根；沒有按著時，滑鼠移動也算（hover）。 */
  aims(id: number, hover: boolean): boolean {
    return id === this.pointer || (this.pointer === null && hover);
  }

  /** 指標放開或被系統取消：放開扳機。不是按著的那一根就不理，回傳 false。 */
  pointerUp(id: number): boolean {
    if (id !== this.pointer) return false;
    this.pointer = null;
    this.trigger.release(TriggerSource.Pointer);
    return true;
  }

  spaceDown(): void {
    this.space = true;
    this.trigger.press(TriggerSource.Key);
  }

  get spaceHeld(): boolean {
    return this.space;
  }

  spaceUp(): void {
    this.space = false;
    this.trigger.release(TriggerSource.Key);
  }

  /** 全部放開：之後要重新按下才算。 */
  releaseAll(): void {
    this.pointer = null;
    this.space = false;
    this.trigger.releaseAll();
  }

  /** 見 Trigger.idle。 */
  get idle(): boolean {
    return this.trigger.idle;
  }

  /** 見 Trigger.poll。 */
  poll(now: number, readyAt: number, attempt: () => number): number {
    return this.trigger.poll(now, readyAt, attempt);
  }
}
