// 旋轉鍵一顆鍵有三個意思：旋轉、略過播放、重新開始。鍵換了意思之後短時間內不收輸入，
// 連點的第二下就不會落到新的意思上（例如略過播放之後開了新局、扣了分）。
// 所有意思的切換都走這裡，新增意思是在 Meaning 加一個值，不另寫特例。

/** 鍵換了意思之後多久不收輸入。 */
export const REARM_MS = 500;

export type Meaning = 'spin' | 'skip' | 'restart';

export class SpinKey {
  private meaning: Meaning = 'spin';
  private since = Number.NEGATIVE_INFINITY;

  constructor(private readonly now: () => number) {}

  /** 每次畫面更新時告訴它鍵現在的意思；換了才重新起算。 */
  set(m: Meaning): void {
    if (m === this.meaning) return;
    this.meaning = m;
    this.since = this.now();
  }

  /** 這一下按鍵要不要收。 */
  ready(): boolean {
    return this.now() - this.since >= REARM_MS;
  }
}
