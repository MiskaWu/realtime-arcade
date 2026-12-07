// game-rules §8：行情是 (seed, tick) 的純函式。前端只在「我要驗牌」時整條重算（對局中直接用 Frame.prices）。
// 所有中間值 < 2^53，以 number + Math.trunc 與 Go 的 int64 向零截斷逐位元相同。
import {
  CUT_MAGNITUDE_MIN,
  CUT_MAGNITUDE_SPAN,
  CXL_MAGNITUDE_MIN,
  CXL_MAGNITUDE_SPAN,
  EVENT_CUT_PPM,
  EVENT_START_MIN,
  EVENT_START_SPAN,
  MARKET_AMP,
  MARKET_BASE,
  MARKET_DRIFT,
  MARKET_EVENT_SPAN,
  MARKET_MIN_EVENTS,
  MARKET_RAMP_TICKS,
  NUM_KINDS,
  NewsKind,
  PRICE_MAX,
  PRICE_MIN,
  PRICE_ONE,
  ROUND_TICKS,
  Stream,
} from '../shared/rules';
import { ppm, prf, uniformN } from './prf';

export interface MarketEvent {
  readonly start: number;
  readonly kind: number;
  readonly news: number;
  /** 基點，正數。 */
  readonly magnitude: number;
}

export interface MarketCurve {
  readonly events: readonly MarketEvent[];
  /** prices[t × 5 + (kind − 1)]，t = 0..1800。 */
  readonly prices: Uint32Array;
}

function ev(seed: Uint8Array, counter: number): bigint {
  return prf(seed, Stream.MarketEvent, BigInt(counter));
}

/** 本局的行情事件（3–5 個，依事件編號遞增）。 */
export function marketEvents(seed: Uint8Array): MarketEvent[] {
  const e = MARKET_MIN_EVENTS + uniformN(ev(seed, 0), MARKET_EVENT_SPAN);
  const out: MarketEvent[] = [];
  for (let i = 0; i < e; i++) {
    const c = 16 * (i + 1);
    const start = EVENT_START_MIN + uniformN(ev(seed, c), EVENT_START_SPAN);
    const kind = 1 + uniformN(ev(seed, c + 1), NUM_KINDS);
    const cut = ppm(ev(seed, c + 2)) < EVENT_CUT_PPM;
    const mu = ev(seed, c + 3);
    out.push(
      cut
        ? {
            start,
            kind,
            news: NewsKind.ProductionCut,
            magnitude: CUT_MAGNITUDE_MIN + uniformN(mu, CUT_MAGNITUDE_SPAN),
          }
        : {
            start,
            kind,
            news: NewsKind.OrderCancel,
            magnitude: CXL_MAGNITUDE_MIN + uniformN(mu, CXL_MAGNITUDE_SPAN),
          },
    );
  }
  return out;
}

/** 事件 e 在 tick t 的係數 f_e(t)（基點）：線性爬升 40 tick。 */
export function eventFactor(e: MarketEvent, t: number): number {
  const elapsed = Math.min(Math.max(t - e.start, 0), MARKET_RAMP_TICKS);
  const delta = Math.trunc((e.magnitude * elapsed) / MARKET_RAMP_TICKS);
  return e.news === NewsKind.ProductionCut ? PRICE_ONE + delta : PRICE_ONE - delta;
}

/** 整局行情 P_k(t)，t = 0..1800。 */
export function buildMarket(seed: Uint8Array): MarketCurve {
  const events = marketEvents(seed);
  const prices = new Uint32Array((ROUND_TICKS + 1) * NUM_KINDS);
  const base: number[] = [];
  for (let k = 0; k < NUM_KINDS; k++) base.push(MARKET_BASE);
  for (let t = 0; t <= ROUND_TICKS; t++) {
    for (let k = 0; k < NUM_KINDS; k++) {
      let f = PRICE_ONE;
      for (const e of events) {
        if (e.kind - 1 === k) f = Math.trunc((f * eventFactor(e, t)) / PRICE_ONE);
      }
      const b = base[k] ?? MARKET_BASE;
      const p = Math.min(Math.max(Math.trunc((b * f) / MARKET_BASE), PRICE_MIN), PRICE_MAX);
      prices[t * NUM_KINDS + k] = p;
    }
    if (t === ROUND_TICKS) break;
    for (let k = 0; k < NUM_KINDS; k++) {
      const amp = MARKET_AMP[k] ?? 0;
      const u = prf(seed, Stream.MarketNoise, BigInt(t * 8 + k));
      const noise = uniformN(u, 2 * amp + 1) - amp;
      const b = base[k] ?? MARKET_BASE;
      base[k] = b + Math.trunc((b * ((MARKET_DRIFT[k] ?? 0) + noise)) / 1_000_000);
    }
  }
  return { events, prices };
}

/** 取曲線上 tick t、kind 的價格。 */
export function priceAt(curve: MarketCurve, t: number, kind: number): number {
  return curve.prices[t * NUM_KINDS + (kind - 1)] ?? 0;
}
