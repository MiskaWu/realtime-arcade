// 從頁面取樣序列算量測值（README「量測」）。樣本由 sampler.ts 在頁面內每個畫面取一筆；t 是 Date.now()。

export type SampleValue = number | string | boolean | null;
export interface Sample {
  readonly t: number;
  readonly [key: string]: SampleValue;
}

function num(s: Sample, key: string): number {
  const v = s[key];
  if (typeof v !== 'number' || !Number.isFinite(v)) {
    throw new Error(`樣本 t=${String(s.t)} 的 ${key} 不是有限的數字：${String(v)}`);
  }
  return v;
}

export interface Events {
  readonly count: number;
  readonly events: readonly { readonly at: number; readonly ms: number }[];
  readonly longestMs: number;
}

/**
 * 值超過 thresholdMs 沒前進的次數（C6 的「畫面凍結：渲染時間超過 100 ms 沒前進」）。
 * 連續停住只算一次；active 回 false 的樣本（例如還沒開局、已經結算）不計，也會切斷一段停住。
 */
export function countStalls(
  samples: readonly Sample[],
  key: string,
  thresholdMs: number,
  active: (s: Sample) => boolean = () => true,
): Events {
  const events: { at: number; ms: number }[] = [];
  // 目前這個值從哪一筆開始出現；值一變（或離開進行中），這一段的長度就是「沒前進」的時間
  let runStart: number | null = null;
  let runValue = Number.NaN;
  let lastT = 0;
  const endRun = (end: number): void => {
    if (runStart !== null && end - runStart > thresholdMs) {
      events.push({ at: runStart, ms: end - runStart });
    }
    runStart = null;
  };
  for (const s of samples) {
    const v = num(s, key);
    if (!active(s)) {
      endRun(lastT);
      continue;
    }
    if (runStart === null || v !== runValue) {
      endRun(s.t);
      runStart = s.t;
      runValue = v;
    }
    lastT = s.t;
  }
  endRun(lastT);
  return { count: events.length, events, longestMs: Math.max(0, ...events.map((e) => e.ms)) };
}

/** 相鄰兩筆的差超過 threshold 的次數（C6 的「時鐘跳變」：netcode §3 的跳變門檻 100 ms）。 */
export function countJumps(
  samples: readonly Sample[],
  key: string,
  threshold: number,
  active: (s: Sample) => boolean = () => true,
): Events {
  const events: { at: number; ms: number }[] = [];
  let prev: number | null = null;
  for (const s of samples) {
    const v = num(s, key);
    if (!active(s)) {
      prev = null;
      continue;
    }
    if (prev !== null && Math.abs(v - prev) > threshold)
      events.push({ at: s.t, ms: Math.abs(v - prev) });
    prev = v;
  }
  return { count: events.length, events, longestMs: Math.max(0, ...events.map((e) => e.ms)) };
}

/** 從 since 起，值第一次比 since 當下的值大要多久（B11 的「網路恢復到畫面繼續」）；之後都沒前進回 null。 */
export function recoveryMs(samples: readonly Sample[], key: string, since: number): number | null {
  let base: number | null = null;
  for (const s of samples) {
    if (s.t < since) {
      base = num(s, key);
      continue;
    }
    const v = num(s, key);
    base ??= v;
    if (v > base) return s.t - since;
  }
  return null;
}

/** 最近秩法的百分位數（p 在 0 到 1 之間）。 */
export function percentile(values: readonly number[], p: number): number {
  if (values.length === 0) throw new Error('percentile：沒有樣本');
  const sorted = [...values].sort((a, b) => a - b);
  const rank = Math.max(1, Math.ceil(p * sorted.length));
  return sorted[rank - 1] ?? Number.NaN;
}

/** 換算成每分鐘幾次。 */
export function perMinute(count: number, durationMs: number): number {
  if (!(durationMs > 0)) throw new Error(`perMinute：時長要大於 0：${String(durationMs)}`);
  return (count * 60_000) / durationMs;
}
