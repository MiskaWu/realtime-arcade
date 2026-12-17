// 閃光量測（art-direction §6「閃光」；不屬於 L4，跟截圖一起跑）：錄一整局（押注、停止下注、發牌、瞇牌自動開、結果演出）的畫面，
// 每一格切成五塊約四分之一螢幕的區域（四個角加正中間），算平均相對亮度與飽和紅（R/(R+G+B) ≥ 0.8）的佔比。
// 一次「轉變」= 往反方向變了 0.1 以上，而且比較暗的那一邊低於 0.8（WCAG 2.3.1 的一般閃光門檻）；
// 任何一秒內任何一塊的轉變不超過 6 次（3 次閃光）。結果附在測試報告（flash）並印出摘要。
// pnpm exec playwright test -c playwright.shots.config.ts flash-shots
import { expect, test } from '@playwright/test';
import { betBanker, fiveCardRound, joinAtRoundStart, pressSqueeze, waitNextRound } from './helpers';

interface Frame {
  readonly t: number;
  readonly data: string;
}

interface Region {
  readonly name: string;
  /** 每一格的時刻（秒）、平均相對亮度、飽和紅佔比。 */
  readonly samples: readonly (readonly [number, number, number])[];
}

/** 一串數值裡的轉變時刻：往反方向變了 step 以上；dark 是比較暗的那一邊要低於的值（紅的佔比不設）。 */
function transitions(
  xs: readonly (readonly [number, number])[],
  step: number,
  dark: number,
): number[] {
  const out: number[] = [];
  let dir = 0;
  let hi = xs[0]?.[1] ?? 0;
  let lo = hi;
  for (const [t, x] of xs) {
    if (dir >= 0 && hi - x >= step && x < dark) {
      out.push(t);
      dir = -1;
      lo = x;
      hi = x;
    } else if (dir <= 0 && x - lo >= step && lo < dark) {
      out.push(t);
      dir = 1;
      lo = x;
      hi = x;
    }
    hi = Math.max(hi, x);
    lo = Math.min(lo, x);
  }
  return out;
}

/** 任何一秒的視窗裡最多幾次轉變。 */
function perSecond(ts: readonly number[]): number {
  let best = 0;
  let i = 0;
  ts.forEach((t, j) => {
    while ((ts[i] ?? t) < t - 1) i++;
    best = Math.max(best, j - i + 1);
  });
  return best;
}

// 錄影一起留著（PR 附 60–90 秒的錄影）：從進桌、押注、發牌、瞇牌自動開到演完。
test.use({ viewport: { width: 1280, height: 720 }, video: 'on' });

test('一整局的閃光：每塊區域每秒的亮度與紅色轉變不超過 6 次', async ({ page, context }, info) => {
  const deal = await fiveCardRound(page);
  await joinAtRoundStart(page);
  const cdp = await context.newCDPSession(page);
  const frames: Frame[] = [];
  cdp.on('Page.screencastFrame', (f) => {
    frames.push({ t: f.metadata.timestamp ?? 0, data: f.data });
    void cdp.send('Page.screencastFrameAck', { sessionId: f.sessionId });
  });
  await cdp.send('Page.startScreencast', {
    format: 'jpeg',
    quality: 70,
    maxWidth: 320,
    maxHeight: 180,
  });
  await betBanker(page);
  deal.arm();
  // 瞇牌是中間那塊變化最大的一段：按住掀開一些就放開，等它自動開。
  await pressSqueeze(page);
  await page.waitForTimeout(1_200);
  await page.mouse.up();
  await expect(page.locator('[data-act=main]')).toHaveText('略過', { timeout: 10_000 });
  await waitNextRound(page);
  await cdp.send('Page.stopScreencast');
  expect(frames.length).toBeGreaterThan(30);

  // 解碼在另一個空白分頁裡做（用瀏覽器的圖片解碼與畫布），不干擾牌桌。
  const lab = await context.newPage();
  const regions = await lab.evaluate(async (fs: Frame[]): Promise<Region[]> => {
    const boxes = [
      ['左上', 0, 0],
      ['右上', 0.5, 0],
      ['左下', 0, 0.5],
      ['右下', 0.5, 0.5],
      ['中間', 0.25, 0.25],
    ] as const;
    const lin = (c: number): number => {
      const s = c / 255;
      return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
    };
    const canvas = document.createElement('canvas');
    const ctx = canvas.getContext('2d', { willReadFrequently: true });
    if (ctx === null) throw new Error('沒有畫布');
    const out: [number, number, number][][] = boxes.map(() => []);
    for (const f of fs) {
      const img = new Image();
      img.src = `data:image/jpeg;base64,${f.data}`;
      await img.decode();
      canvas.width = img.width;
      canvas.height = img.height;
      ctx.drawImage(img, 0, 0);
      boxes.forEach(([, x0, y0], k) => {
        const w = Math.floor(img.width / 2);
        const h = Math.floor(img.height / 2);
        const d = ctx.getImageData(
          Math.floor(img.width * x0),
          Math.floor(img.height * y0),
          w,
          h,
        ).data;
        let sum = 0;
        let red = 0;
        for (let i = 0; i < d.length; i += 4) {
          const r = d[i] ?? 0;
          const g = d[i + 1] ?? 0;
          const b = d[i + 2] ?? 0;
          sum += 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
          if (r + g + b > 0 && r / (r + g + b) >= 0.8) red++;
        }
        const n = d.length / 4;
        out[k]?.push([f.t, sum / n, red / n]);
      });
    }
    return boxes.map(([name], k) => ({ name, samples: out[k] ?? [] }));
  }, frames);

  const report = regions.map((r) => {
    const lum = transitions(
      r.samples.map(([t, l]) => [t, l] as const),
      0.1,
      0.8,
    );
    const red = transitions(
      r.samples.map(([t, , s]) => [t, s] as const),
      0.1,
      Infinity,
    );
    const range = r.samples.map(([, l]) => l);
    return {
      region: r.name,
      frames: r.samples.length,
      luminance: {
        min: Math.min(...range),
        max: Math.max(...range),
        transitions: lum.length,
        maxPerSecond: perSecond(lum),
      },
      red: { transitions: red.length, maxPerSecond: perSecond(red) },
    };
  });
  const seconds = (frames[frames.length - 1]?.t ?? 0) - (frames[0]?.t ?? 0);
  const summary = { frames: frames.length, seconds, report };
  await info.attach('flash', {
    body: JSON.stringify(summary, null, 2),
    contentType: 'application/json',
  });
  // eslint-disable-next-line no-console -- 量測摘要要印在輸出裡，寫進 PR 的證據
  console.log(`flash ${JSON.stringify(summary)}`);
  for (const r of report) {
    expect(r.luminance.maxPerSecond, r.region).toBeLessThanOrEqual(6);
    expect(r.red.maxPerSecond, r.region).toBeLessThanOrEqual(6);
  }
});
