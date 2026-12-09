// 頁面內取樣器：每個畫面（requestAnimationFrame）呼叫一次 probe，記一筆 { t: Date.now(), ...probe() }。
// probe 在頁面裡執行，所以必須自給自足：不能引用測試檔裡的變數（它會被轉成字串送進頁面）。
import type { Page } from '@playwright/test';
import type { Sample, SampleValue } from './metrics';

export type Probe = () => Readonly<Record<string, SampleValue>>;

interface SamplerState {
  samples: Sample[];
  marks: { t: number; name: string }[];
  running: boolean;
  errors: string[];
}

declare global {
  interface Window {
    __NETSIM_SAMPLER__?: SamplerState;
  }
}

/** 在頁面內跑；以字串形式送進頁面（不經 eval，頁面的內容安全政策擋不到 Playwright 的求值）。 */
function samplerMain(probe: Probe, maxSamples: number): void {
  const state: SamplerState = { samples: [], marks: [], running: true, errors: [] };
  window.__NETSIM_SAMPLER__ = state;
  const tick = (): void => {
    if (!state.running) return;
    try {
      if (state.samples.length < maxSamples) state.samples.push({ ...probe(), t: Date.now() });
    } catch (e: unknown) {
      if (state.errors.length < 20) state.errors.push(String(e));
    }
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
}

/** 開始取樣（會蓋掉同一頁先前的取樣）。maxSamples 預設 60 fps × 10 分鐘。 */
export async function startSampler(page: Page, probe: Probe, maxSamples = 36_000): Promise<void> {
  await page.evaluate(`(${samplerMain.toString()})(${probe.toString()}, ${String(maxSamples)})`);
}

/** 在取樣序列上記一個時間點（例如「恢復網路」），回傳 Date.now()。 */
export async function mark(page: Page, name: string): Promise<number> {
  return page.evaluate((n) => {
    const t = Date.now();
    window.__NETSIM_SAMPLER__?.marks.push({ t, name: n });
    return t;
  }, name);
}

/** 停止並取回樣本。probe 丟過錯就失敗（欄位改名時不會默默變成空序列）。 */
export async function stopSampler(
  page: Page,
): Promise<{ samples: Sample[]; marks: { t: number; name: string }[] }> {
  const state = await page.evaluate(() => {
    const s = window.__NETSIM_SAMPLER__;
    if (s === undefined) return null;
    s.running = false;
    return { samples: s.samples, marks: s.marks, errors: s.errors };
  });
  if (state === null) throw new Error('stopSampler：這一頁沒有 startSampler');
  if (state.errors.length > 0) throw new Error(`probe 丟錯：${state.errors.join('；')}`);
  return { samples: state.samples, marks: state.marks };
}
