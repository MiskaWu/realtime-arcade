// 顯示用的數字格式（view 與 ui 共用）。不做本地化：千分位一律逗號。

/** 1234567 → "1,234,567"。 */
export function formatInt(n: number): string {
  const s = String(Math.trunc(Math.abs(n)));
  let out = '';
  for (let i = 0; i < s.length; i++) {
    if (i > 0 && (s.length - i) % 3 === 0) out += ',';
    out += s.charAt(i);
  }
  return n < 0 ? `-${out}` : out;
}

/** 行情（1/10000 倍）→ "1.12"。 */
export function formatPrice(p: number): string {
  return (p / 10000).toFixed(2);
}

/** 開局倒數的大字（版面稿 §5.2）：剩餘毫秒向上取整到秒，最小是 1（倒數走完、開局之前不顯示 0）。 */
export function startCountdownDigit(leftMs: number): number {
  return Math.max(1, Math.ceil(leftMs / 1000));
}

/** 剩餘 tick → "01:12"（向上取整到秒）。 */
export function formatCountdown(ticksLeft: number): string {
  const sec = Math.max(0, Math.ceil(ticksLeft / 20));
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}
