// 小型 DOM 工具：建立元素、只在內容改變時寫入（每幀更新 HUD 不觸發多餘的版面重算）。

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  cls = '',
  text = '',
): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (cls !== '') e.className = cls;
  if (text !== '') e.textContent = text;
  return e;
}

/** 文字欄位：記住上次寫入的字串，相同就不碰 DOM。 */
export class TextSlot {
  private last = '';
  constructor(readonly node: HTMLElement) {}

  set(s: string): void {
    if (s === this.last) return;
    this.last = s;
    this.node.textContent = s;
  }
}

/** 數值欄位：數值沒變就連字串都不產生。 */
export class NumberSlot {
  private last = Number.NaN;
  constructor(
    readonly node: HTMLElement,
    private readonly format: (n: number) => string,
  ) {}

  set(n: number): boolean {
    if (n === this.last) return false;
    this.last = n;
    this.node.textContent = this.format(n);
    return true;
  }

  reset(): void {
    this.last = Number.NaN;
  }
}

export function setClass(e: HTMLElement, cls: string, on: boolean): void {
  if (e.classList.contains(cls) !== on) e.classList.toggle(cls, on);
}

/** 重新觸發一次 CSS 動畫（移除、強制重排、加回）。 */
export function replayAnimation(e: HTMLElement, cls: string): void {
  e.classList.remove(cls);
  // 讀 offsetWidth 強制重排，動畫才會從頭播
  if (e.offsetWidth >= 0) e.classList.add(cls);
}
