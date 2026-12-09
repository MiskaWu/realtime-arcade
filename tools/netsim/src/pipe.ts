// 單一方向的傳送管：照 Lane 排的時刻依序送出；斷網時扣住，恢復後重新排程。時鐘由呼叫端注入。
import type { Lane } from './shaper';

export interface Clock {
  now(): number;
  setTimeout(fn: () => void, ms: number): number;
  clearTimeout(handle: number): void;
}

interface Entry<T> {
  at: number;
  readonly item: T;
}

export class Pipe<T> {
  private readonly queue: Entry<T>[] = [];
  private held = false;
  private timer = 0;

  constructor(
    private readonly lane: Lane,
    private readonly clock: Clock,
    private readonly deliver: (item: T) => void,
  ) {}

  /** 還沒送出的則數。 */
  get pending(): number {
    return this.queue.length;
  }

  push(item: T): void {
    this.queue.push({ at: this.lane.schedule(this.clock.now()), item });
    this.arm();
  }

  /** 斷網：之後到期的一律扣住。 */
  hold(): void {
    this.held = true;
    this.disarm();
  }

  /** 恢復：扣住的訊息照原順序、以恢復當下重新排程（不早於恢復時刻加單程延遲）。 */
  release(): void {
    if (!this.held) return;
    this.held = false;
    const now = this.clock.now();
    for (const e of this.queue) e.at = Math.max(e.at, this.lane.schedule(now));
    this.arm();
  }

  /** 丟掉還沒送出的（連線被切斷時）。 */
  clear(): void {
    this.queue.length = 0;
    this.disarm();
  }

  private arm(): void {
    if (this.held || this.timer !== 0) return;
    const head = this.queue[0];
    if (head === undefined) return;
    this.timer = this.clock.setTimeout(
      () => {
        this.timer = 0;
        this.flush();
      },
      Math.max(0, head.at - this.clock.now()),
    );
  }

  private disarm(): void {
    if (this.timer !== 0) this.clock.clearTimeout(this.timer);
    this.timer = 0;
  }

  // deliver 可能在回呼裡呼叫 hold()（例如送出時觸發斷網），所以每送一則都重讀；用方法讀，型別推論才不會把它當成不變。
  private isHeld(): boolean {
    return this.held;
  }

  private flush(): void {
    const now = this.clock.now();
    while (!this.isHeld() && this.queue[0] !== undefined && this.queue[0].at <= now) {
      const e = this.queue.shift();
      if (e !== undefined) this.deliver(e.item);
    }
    this.arm();
  }
}
