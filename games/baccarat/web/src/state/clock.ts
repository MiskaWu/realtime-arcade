// 伺服器時鐘的估計與介面截止的提前量（table.md §6）。純函式：所有時間都由呼叫端傳入。

/** 保留幾個樣本。 */
const SAMPLES = 9;
/** 少於這個數就算樣本不足，提前量用預設值。 */
const MIN_SAMPLES = 3;
const LEAD_DEFAULT_MS = 500;
const LEAD_MIN_MS = 100;
const LEAD_MAX_MS = 1_000;

interface Sample {
  readonly rtt: number;
  /** 伺服器 Unix 毫秒 − 本機單調毫秒。 */
  readonly offset: number;
}

export interface Clock {
  readonly offsetMs: number;
  readonly samples: readonly Sample[];
}

export const initialClock: Clock = { offsetMs: 0, samples: [] };

/** 連上（或重連）時用快照的伺服器時間起步；重連換了路徑，舊樣本不再可信。 */
export function startClock(serverMs: number, localMs: number): Clock {
  return { offsetMs: serverMs - localMs, samples: [] };
}

/** Ping 於本機 t0 送出、t1 收到回覆。偏移取往返最短的樣本：排隊延遲只會讓往返變長、兩個方向變得不對稱。 */
export function addSample(clock: Clock, t0: number, t1: number, serverMs: number): Clock {
  const rtt = Math.max(0, t1 - t0);
  const sample: Sample = { rtt, offset: serverMs + rtt / 2 - t1 };
  const samples = [...clock.samples, sample].slice(-SAMPLES);
  const best = samples.reduce((a, b) => (b.rtt < a.rtt ? b : a), sample);
  return { offsetMs: best.offset, samples };
}

export function serverNow(clock: Clock, localMs: number): number {
  return localMs + clock.offsetMs;
}

/** 介面截止比伺服器提早多少：clamp(rtt / 2 + 2 × rtt_dev, 100, 1000)；樣本不足時 500。 */
export function leadMs(clock: Clock): number {
  const n = clock.samples.length;
  if (n < MIN_SAMPLES) return LEAD_DEFAULT_MS;
  const rtt = clock.samples.reduce((sum, s) => sum + s.rtt, 0) / n;
  const dev = clock.samples.reduce((sum, s) => sum + Math.abs(s.rtt - rtt), 0) / n;
  return Math.min(Math.max(rtt / 2 + 2 * dev, LEAD_MIN_MS), LEAD_MAX_MS);
}
