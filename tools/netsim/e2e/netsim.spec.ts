// netsim 在真的 Chromium 裡的行為：頁面量到的 WebSocket 往返、一般請求、掉包、斷網、切斷（README「自測」）。
// 頁面由 route 假造（http://netsim.test/），WebSocket 的另一端換成行程內的回音伺服器（NetsimOptions.connect）。
import { expect, test, type Page } from '@playwright/test';
import {
  Netsim,
  PROFILES,
  retransmitTimeout,
  type Connector,
  type NetProfile,
  type WsMessage,
} from '../src/index';

const ORIGIN = 'http://netsim.test';
const WS = 'ws://netsim.test/echo';

interface TestWindow {
  rtt(n: number, gapMs: number): Promise<number[]>;
  fetchMs(): Promise<number>;
  got: string[];
  code: number;
  a: WebSocket;
  b: WebSocket;
  fDone: boolean;
}

const PAGE = `<!doctype html><meta charset="utf-8"><link rel="icon" href="data:,"><body><script>
window.rtt = async (n, gap) => {
  const ws = new WebSocket('${WS}');
  await new Promise((r, j) => { ws.onopen = r; ws.onerror = j; });
  const out = [];
  for (let i = 0; i < n; i++) {
    const t0 = performance.now();
    await new Promise((r) => { ws.onmessage = (e) => { if (e.data === String(i)) r(); }; ws.send(String(i)); });
    out.push(performance.now() - t0);
    await new Promise((r) => setTimeout(r, gap));
  }
  ws.close();
  return out;
};
window.fetchMs = async () => { const t0 = performance.now(); await fetch('/ping'); return performance.now() - t0; };
</script>`;

/** 行程內的回音伺服器；記下收到的關線碼。 */
function echoServer(): { connect: Connector; closes: (number | undefined)[] } {
  const closes: (number | undefined)[] = [];
  const connect: Connector = () => {
    let onMsg: (m: WsMessage) => void = () => undefined;
    let closed = false;
    return {
      send: (m) => {
        if (!closed) {
          setTimeout(() => {
            onMsg(m);
          }, 0);
        }
      },
      close: (code) => {
        closed = true;
        closes.push(code);
      },
      onMessage: (cb) => {
        onMsg = cb;
      },
      onClose: () => undefined,
    };
  };
  return { connect, closes };
}

async function open(page: Page, profile: NetProfile, connect: Connector): Promise<Netsim> {
  // 先註冊的 route 後執行：netsim 延後之後 fallback 到這裡，由它回應假的頁面
  await page.route(`${ORIGIN}/**`, (route) =>
    route.fulfill({
      contentType: 'text/html',
      body: route.request().url().endsWith('/ping') ? 'pong' : PAGE,
    }),
  );
  const sim = await Netsim.attach(page, { profile, connect });
  await page.goto(`${ORIGIN}/`);
  return sim;
}

const rtt = (page: Page, n: number, gap: number): Promise<number[]> =>
  page.evaluate(([k, g]) => (window as unknown as TestWindow).rtt(k, g), [n, gap] as const);
const fetchMs = (page: Page): Promise<number> =>
  page.evaluate(() => (window as unknown as TestWindow).fetchMs());

const median = (xs: readonly number[]): number => {
  const s = [...xs].sort((a, b) => a - b);
  return s[Math.floor(s.length / 2)] ?? Number.NaN;
};

for (const name of ['baseline', 'light', 'medium', 'severe'] as const) {
  test(`${name}：頁面量到的 WebSocket 往返與一般請求的延遲`, async ({ page }) => {
    const p = PROFILES[name];
    const { connect } = echoServer();
    // 掉包另外驗（下一個測試）；這裡只看延遲與抖動，結果才不靠運氣
    const sim = await open(page, { ...p, loss: 0 }, connect);
    const rtts = await rtt(page, 60, 10);
    const http: number[] = [];
    for (let i = 0; i < 15; i++) http.push(await fetchMs(page));
    const info = `seed=${String(sim.seed)} ws 中位數=${median(rtts).toFixed(1)} 最小=${Math.min(...rtts).toFixed(1)} 最大=${Math.max(...rtts).toFixed(1)} http 中位數=${median(http).toFixed(1)}`;
    await test.info().attach(`${name}.txt`, {
      body: `${info}\n${rtts.map((x) => x.toFixed(1)).join(' ')}`,
    });
    // 中位數落在 延遲 ± 抖動/2；上限多給 30 ms（Playwright 轉送約 3–5 ms，機器忙時更多，README「查證」）
    for (const [what, xs] of [
      ['ws', rtts],
      ['http', http],
    ] as const) {
      expect(median(xs), `${what} ${info}`).toBeGreaterThanOrEqual(
        p.latencyMs - p.jitterMs / 2 - 2,
      );
      expect(median(xs), `${what} ${info}`).toBeLessThanOrEqual(p.latencyMs + p.jitterMs / 2 + 30);
      // 不會比 延遲 − 抖動 更快：延遲真的加上去了，不是只有中位數對
      expect(Math.min(...xs), `${what} ${info}`).toBeGreaterThanOrEqual(
        p.latencyMs - p.jitterMs - 1,
      );
    }
    expect(sim.stats.retransmitted, info).toBe(0);
  });
}

test('掉包換算成重傳延遲：掉包的那幾則多等至少一個重傳逾時，一則不少', async ({ page }) => {
  // 自訂的高掉包條件：16 次抽樣全都沒掉的機率是 0.5^16 ≈ 1.5e-5，不靠運氣
  const lossy: NetProfile = {
    name: 'custom',
    label: '高掉包',
    latencyMs: 100,
    jitterMs: 0,
    loss: 0.5,
  };
  const { connect } = echoServer();
  const sim = await open(page, lossy, connect);
  const rtts = await rtt(page, 8, 10);
  const info = `seed=${String(sim.seed)} ${rtts.map((x) => x.toFixed(0)).join(' ')}`;
  expect(rtts, info).toHaveLength(8);
  expect(sim.stats.retransmitted, info).toBeGreaterThan(0);
  expect(Math.max(...rtts), info).toBeGreaterThanOrEqual(100 + retransmitTimeout(lossy) - 1);
  expect(Math.min(...rtts), info).toBeGreaterThanOrEqual(99);
});

test('斷網：進行中的訊息扣住、新連線停在「連線中」、請求停住；恢復後依序送達', async ({ page }) => {
  const { connect } = echoServer();
  const sim = await open(page, PROFILES.baseline, connect);
  await page.evaluate(() => {
    const w = window as unknown as TestWindow;
    w.got = [];
    w.a = new WebSocket('ws://netsim.test/echo');
    w.a.onmessage = (e) => w.got.push(String(e.data));
    return new Promise((r) => (w.a.onopen = r));
  });
  sim.startOutage();
  await page.evaluate(() => {
    const w = window as unknown as TestWindow;
    w.a.send('1');
    w.a.send('2');
    w.b = new WebSocket('ws://netsim.test/echo');
    w.fDone = false;
    void fetch('/ping').then(() => (w.fDone = true));
  });
  await page.waitForTimeout(1500);
  const during = await page.evaluate(() => {
    const w = window as unknown as TestWindow;
    return { got: [...w.got], bState: w.b.readyState, fDone: w.fDone };
  });
  expect(during).toEqual({ got: [], bState: 0, fDone: false });

  sim.endOutage();
  await page.waitForFunction(() => {
    const w = window as unknown as TestWindow;
    return w.got.length === 2 && w.b.readyState === WebSocket.OPEN && w.fDone;
  });
  expect(await page.evaluate(() => (window as unknown as TestWindow).got)).toEqual(['1', '2']);
});

test('切斷：頁面收到異常關閉 1006，伺服器那端也被關掉', async ({ page }) => {
  const echo = echoServer();
  const sim = await open(page, PROFILES.light, echo.connect);
  await page.evaluate(() => {
    const w = window as unknown as TestWindow;
    w.code = -1;
    w.a = new WebSocket('ws://netsim.test/echo');
    w.a.onclose = (e) => (w.code = e.code);
    return new Promise((r) => (w.a.onopen = r));
  });
  expect(sim.openSockets).toBe(1);
  sim.cut();
  await page.waitForFunction(() => (window as unknown as TestWindow).code !== -1);
  expect(await page.evaluate(() => (window as unknown as TestWindow).code)).toBe(1006);
  expect(echo.closes).toHaveLength(1);
  expect(sim.openSockets).toBe(0);
});

test('頁面主動關線：關線排在還沒送出的訊息之後，伺服器收到原本的關線碼', async ({ page }) => {
  const echo = echoServer();
  const sim = await open(page, PROFILES.medium, echo.connect);
  await page.evaluate(() => {
    const ws = new WebSocket('ws://netsim.test/echo');
    return new Promise<void>((r) => {
      ws.onopen = () => {
        ws.send('x');
        ws.close(4000, 'bye');
        r();
      };
    });
  });
  await expect.poll(() => echo.closes).toEqual([4000]);
  expect(sim.stats.wsUp).toBe(1);
});

test('中途切換條件：之後的訊息照新條件；不合格的條件被擋下', async ({ page }) => {
  const { connect } = echoServer();
  const sim = await open(page, PROFILES.baseline, connect);
  const fast = await rtt(page, 10, 10);
  sim.setProfile('light');
  const slow = await rtt(page, 10, 10);
  // 基準與輕度差 80 ms；機器忙時基準也可能到幾十 ms，用兩者的差判斷
  expect(median(slow) - median(fast)).toBeGreaterThan(50);
  expect(Math.min(...slow)).toBeGreaterThanOrEqual(79);
  expect(() => {
    sim.setProfile({ ...PROFILES.light, name: 'custom', jitterMs: 500 });
  }).toThrow(/抖動/);
});
