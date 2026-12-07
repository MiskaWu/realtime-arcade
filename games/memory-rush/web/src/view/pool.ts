// 型別化物件池（docs/frontend.md §6）：預先配置，不足時成長並計數；歸還時重設、不 destroy。

/** pool_grow_total：所有池子成長的總次數（開發模式顯示、L5 記錄）。 */
export const poolStats = { growTotal: 0 };

export class Pool<T> {
  private readonly free: T[] = [];
  /** 目前借出中的數量。 */
  inUse = 0;

  constructor(
    private readonly make: () => T,
    private readonly reset: (o: T) => void,
    prealloc: number,
  ) {
    for (let i = 0; i < prealloc; i++) {
      const o = make();
      reset(o);
      this.free.push(o);
    }
  }

  acquire(): T {
    this.inUse++;
    const o = this.free.pop();
    if (o !== undefined) return o;
    poolStats.growTotal++;
    return this.make();
  }

  release(o: T): void {
    this.inUse--;
    this.reset(o);
    this.free.push(o);
  }
}
