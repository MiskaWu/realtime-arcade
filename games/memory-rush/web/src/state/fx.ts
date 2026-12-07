// 待播放的表現事件（命中、擊殺、新聞…）。狀態層收到事件就記下，顯示層在 renderTick 越過 tick 時才播放
// （netcode §5）。固定容量環形緩衝、物件預先配置，熱路徑不配置記憶體。

export const FxType = {
  Hit: 1,
  Kill: 2,
  FakeReveal: 3,
  Expire: 4,
  News: 5,
  Boss: 6,
} as const;
export type FxType = (typeof FxType)[keyof typeof FxType];

export interface FxEvent {
  /** 播放時機（渲染時間軸上的 tick，可為小數）。 */
  tick: number;
  type: number;
  /** 像素座標。 */
  x: number;
  y: number;
  seat: number;
  kind: number;
  amount: number;
  /** 寫入序號，顯示層以此判斷是否已播放。 */
  seq: number;
}

export class FxRing {
  readonly items: FxEvent[];
  /** 下一個要寫入的序號（從 1 起）。 */
  next = 1;

  constructor(readonly capacity = 256) {
    this.items = [];
    for (let i = 0; i < capacity; i++) {
      this.items.push({ tick: 0, type: 0, x: 0, y: 0, seat: 0, kind: 0, amount: 0, seq: 0 });
    }
  }

  push(
    tick: number,
    type: FxType,
    x: number,
    y: number,
    seat: number,
    kind: number,
    amount: number,
  ): void {
    const e = this.items[this.next % this.capacity];
    if (e === undefined) return;
    e.tick = tick;
    e.type = type;
    e.x = x;
    e.y = y;
    e.seat = seat;
    e.kind = kind;
    e.amount = amount;
    e.seq = this.next;
    this.next++;
  }

  /** 序號 seq 的事件；已被覆寫或尚未寫入時回傳 undefined。 */
  get(seq: number): FxEvent | undefined {
    const e = this.items[seq % this.capacity];
    return e?.seq === seq ? e : undefined;
  }

  /** 最舊仍可讀的序號。 */
  oldest(): number {
    return Math.max(1, this.next - this.capacity);
  }
}
