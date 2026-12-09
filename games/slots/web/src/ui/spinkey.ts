// 旋轉鍵一顆鍵有三個意思：旋轉、略過播放、重新開始。鍵換了意思之後一段時間不收輸入，
// 照平常節奏點的那一下就不會落到新的意思上（例如略過了整段免費遊戲、或結果還沒看清就開了新局）。
// 等多久照「從哪個意思換到哪個意思」查表；新增意思或換法是在表上加一列，不另寫特例。

/** 表上沒有的換法：鍵換了意思之後多久不收輸入（擋連點）。 */
export const REARM_MS = 500;

export type Meaning = 'spin' | 'skip' | 'restart';

/** 換法對應的等待時間，鍵是「原本的意思>新的意思」。 */
export type Arming = Readonly<Partial<Record<`${Meaning}>${Meaning}`, number>>>;

export class SpinKey {
  private meaning: Meaning = 'spin';
  private armedAt = Number.NEGATIVE_INFINITY;

  constructor(
    private readonly now: () => number,
    private readonly arming: Arming = {},
  ) {}

  /** 每次畫面更新時告訴它鍵現在的意思；換了才重新起算。 */
  set(m: Meaning): void {
    if (m === this.meaning) return;
    this.armedAt = this.now() + (this.arming[`${this.meaning}>${m}`] ?? REARM_MS);
    this.meaning = m;
  }

  /** 還要等幾毫秒才收輸入；0 是現在就收。 */
  wait(): number {
    return Math.max(0, this.armedAt - this.now());
  }

  /** 這一下按鍵要不要收。 */
  ready(): boolean {
    return this.wait() === 0;
  }
}
