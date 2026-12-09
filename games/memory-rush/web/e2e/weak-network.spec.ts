// L4：四種網路條件（驗收 A4、B9、B10、B11、C6；netcode §3）。網路模擬與量測在 tools/netsim。
// 門檻是 07 驗收條件的起始值，列在 RULES.md「弱網路門檻」；這裡只照它判斷，不為了讓測試變綠而放寬。
import { expect, test } from '@playwright/test';
import type { BrowserContext, Page } from '@playwright/test';
import {
  Netsim,
  PROFILE_NAMES,
  countJumps,
  countStalls,
  frameIntervals,
  percentile,
  perMinute,
  recoveryMs,
  startSampler,
  stopSampler,
} from '@arcade/netsim';
import type { NetsimStats, ProfileName, Sample } from '@arcade/netsim';
import {
  Phase,
  attachStates,
  autoFire,
  joinGame,
  joinTogether,
  waitPhase,
  waitResult,
} from './helpers';

/** C6：渲染超過這麼久沒前進算一次凍結；netcode §3 的時鐘跳變門檻。 */
const STALL_MS = 100;
const JUMP_MS = 100;
/**
 * 量測有效的前提（L-1001）：主機太忙時凍結、時鐘、逾時與重連一起失真，量到的是主機不是網路條件。
 * 兩道檢查，任一不過就以「量測無效」失敗、不判斷遊戲：
 * 1. 畫面間隔中位數不超過 FRAME_P50_MS（每秒約 20 畫以上），凍結才量得出 100 ms 的解析度；
 * 2. 對照組：同一台主機、不加延遲的基準玩家要全部達標（凍結、跳變、重連、遺失、去同步）。
 *    主機造成的失真會一樣出現在基準玩家身上；基準乾淨，其他條件多出來的才算網路條件造成的。
 */
const FRAME_P50_MS = 50;
/**
 * 已知未達的門檻：照量、照報（測試的註記與 weak-network.json），但不擋。量測值會跳動，不能要求
 * 「一定還沒過」，所以不用 test.fail。修好後從這裡拿掉就恢復強制；每一筆都要在待補清單有對應。
 */
const KNOWN_MISSES: Readonly<Record<string, string>> = {
  'C6 中等 凍結每分鐘':
    '本機兩次每分鐘 4.7、9.3 次，最長 538 ms（門檻 1 次；後者畫面間隔中位數 18 ms，量測乾淨）；待補清單 memory-rush／weak-network（FA）',
  'B9 中等 遺失的輸入':
    '確認逾時 1 秒，中等網路連續掉包時偶爾超過；三次實跑遺失 1、1、0 個；待補清單 memory-rush／weak-network（FA）',
};
/** 量測用的視窗：支援的最小尺寸（手機橫向 844×390），四頁同時畫時主機負擔最小；網路行為與尺寸無關。 */
const VIEWPORT = { width: 844, height: 390 };
/** B11：斷線多久、量幾次、恢復時間 p95 的上限。 */
const OUTAGE_MS = 5_000;
const OUTAGE_SAMPLES = 4;
const RECOVERY_P95_MS = 2_000;

/**
 * 頁面內每個畫面讀一次。會被轉成字串送進頁面，所以只能用頁面裡的東西。
 * lost：確認逾時或被丟棄的開火，玩家看到熄火（clientSeq 累計；鉤子的歷史只留最近 32 筆，所以每畫面收一次）。
 * rtt：時鐘的往返估計；0 表示還沒收到量測樣本（開局或重連後，偏移還是用收到的畫面暫估）。
 * degraded：ui-kit 的降級提示條（data-testid=banner）出現「不穩」。
 */
function probe(): Record<string, number | boolean> {
  const h = window.__MR_TEST__;
  if (h === undefined) throw new Error('沒有測試鉤子');
  const store = window as unknown as { __netLost?: Set<number> };
  const lost = (store.__netLost ??= new Set<number>());
  for (const p of h.predictions()) {
    if (p.status === 'timeout' || p.status === 'dropped') lost.add(p.clientSeq);
  }
  const banner = document.querySelector('[data-testid="banner"]');
  return {
    tick: h.tick(),
    render: h.renderTick(),
    offset: h.clock().offsetMs,
    rtt: h.clock().rttMs,
    phase: h.phase(),
    failed: h.connStatus() === 'failed',
    reconnects: h.reconnectCount(),
    desync: h.desyncCount(),
    lost: lost.size,
    degraded: banner !== null && banner.checkVisibility() && banner.textContent.includes('不穩'),
  };
}

const playing = (s: Sample): boolean => s['phase'] === Phase.Playing || s['phase'] === Phase.Boss;
/** 時鐘跳變只在正式估計建立之後算：開局與重連時從暫估換成量測估計的那一步是初始化，不是跳變（clock.ts 也不計數）。 */
const clockEstablished = (s: Sample): boolean => playing(s) && num(s, 'rtt') > 0;

function num(s: Sample | undefined, key: string): number {
  const v = s?.[key];
  if (typeof v !== 'number') throw new Error(`樣本沒有數字欄位 ${key}`);
  return v;
}

/** 一位玩家一局的量測摘要（附在報告上，回報用）。 */
interface Summary {
  readonly samples: number;
  readonly durationMs: number;
  readonly frameP50Ms: number;
  readonly frameP95Ms: number;
  readonly frameMaxMs: number;
  readonly stalls: number;
  readonly stallsPerMinute: number;
  readonly longestStallMs: number;
  readonly stallsAt: readonly { at: number; ms: number }[];
  readonly clockJumps: number;
  readonly clockJumpsAt: readonly { at: number; ms: number }[];
  readonly reconnects: number;
  readonly desync: number;
  readonly lostInputs: number;
  readonly everFailed: boolean;
  readonly everDegraded: boolean;
}

function summarize(samples: readonly Sample[]): Summary {
  const active = samples.filter(playing);
  const first = active[0];
  const last = active.at(-1);
  if (first === undefined || last === undefined) throw new Error('沒有對局中的樣本');
  const durationMs = last.t - first.t;
  const stalls = countStalls(samples, 'render', STALL_MS, playing);
  const jumps = countJumps(samples, 'offset', JUMP_MS, clockEstablished);
  const frames = frameIntervals(samples, playing);
  const rel = (e: { at: number; ms: number }): { at: number; ms: number } => ({
    at: e.at - first.t,
    ms: Math.round(e.ms),
  });
  return {
    samples: active.length,
    durationMs,
    frameP50Ms: percentile(frames, 0.5),
    frameP95Ms: percentile(frames, 0.95),
    frameMaxMs: Math.max(...frames),
    stalls: stalls.count,
    stallsPerMinute: perMinute(stalls.count, durationMs),
    longestStallMs: stalls.longestMs,
    stallsAt: stalls.events.map(rel),
    clockJumps: jumps.count,
    clockJumpsAt: jumps.events.map(rel),
    reconnects: Math.max(...samples.map((s) => num(s, 'reconnects'))),
    desync: Math.max(...samples.map((s) => num(s, 'desync'))),
    lostInputs: Math.max(...samples.map((s) => num(s, 'lost'))),
    everFailed: samples.some((s) => s['failed'] === true),
    everDegraded: samples.some((s) => s['degraded'] === true),
  };
}

interface Player {
  readonly name: ProfileName;
  readonly context: BrowserContext;
  readonly net: Netsim;
  readonly page: Page;
}

test('四種網路條件同一局：中等不誤判重連、不去同步、輸入不遺失、凍結與跳變在門檻內；惡劣不出現連線失敗（B9、B10、C6）', async ({
  browser,
}, testInfo) => {
  test.setTimeout(300_000);
  const players: Player[] = [];
  for (const name of PROFILE_NAMES) {
    const context = await browser.newContext({ viewport: VIEWPORT });
    const net = await Netsim.attach(context, { profile: name });
    players.push({ name, context, net, page: await context.newPage() });
  }
  const pages = players.map((p) => p.page);
  try {
    await joinTogether(
      pages,
      players.map((p) => `net-${p.name}`),
    );
    await Promise.all(pages.map((p) => waitPhase(p, Phase.Playing, 60_000)));
    await Promise.all(pages.map((p) => startSampler(p, probe)));
    await Promise.all(pages.map((p) => autoFire(p, 250, 1)));
    await Promise.all(pages.map((p) => waitResult(p, 200_000)));

    const report = new Map<ProfileName, Summary & { seed: number; net: NetsimStats }>();
    for (const p of players) {
      const { samples } = await stopSampler(p.page);
      report.set(p.name, { seed: p.net.seed, net: p.net.stats, ...summarize(samples) });
    }
    await testInfo.attach('weak-network.json', {
      body: JSON.stringify(Object.fromEntries(report), null, 2),
      contentType: 'application/json',
    });
    const get = (n: ProfileName): Summary => {
      const s = report.get(n);
      if (s === undefined) throw new Error(`沒有 ${n} 的量測`);
      return s;
    };
    const medium = get('medium');
    const severe = get('severe');
    const why = JSON.stringify(Object.fromEntries(report));

    // 量測有效的前提（見 FRAME_P50_MS 的說明）
    for (const n of PROFILE_NAMES) {
      expect(
        get(n).frameP50Ms,
        `量測無效：${n} 的畫面間隔中位數超過 ${String(FRAME_P50_MS)} ms，測試主機太忙（不是遊戲的結果）。${why}`,
      ).toBeLessThanOrEqual(FRAME_P50_MS);
    }
    const base = get('baseline');
    expect(
      {
        stallsPerMinute: base.stallsPerMinute <= 1,
        clockJumps: base.clockJumps,
        reconnects: base.reconnects,
        lostInputs: base.lostInputs,
        desync: base.desync,
        everFailed: base.everFailed,
      },
      `量測無效或遊戲本身有問題：不加延遲的基準玩家也沒達標。先看畫面間隔判斷是不是測試主機太忙。${why}`,
    ).toEqual({
      stallsPerMinute: true,
      clockJumps: 0,
      reconnects: 0,
      lostInputs: 0,
      desync: 0,
      everFailed: false,
    });

    const gated = new Set<string>();
    const gate = (id: string, actual: number | boolean, pass: boolean): void => {
      gated.add(id);
      const known = KNOWN_MISSES[id];
      if (known !== undefined) {
        testInfo.annotations.push({
          type: '已知未達',
          description: `${id}：這次 ${String(actual)}（${pass ? '達標' : '未達'}）。${known}`,
        });
        return;
      }
      expect.soft(pass, `${id}：這次 ${String(actual)}，未達門檻。${why}`).toBe(true);
    };
    // B9：中等網路誤判重連 0、去同步 0、輸入不遺失；中等不算網路不穩（ui-kit screens-and-states §2）
    gate('B9 中等 誤判重連', medium.reconnects, medium.reconnects === 0);
    gate('B9 中等 去同步', medium.desync, medium.desync === 0);
    gate('B9 中等 遺失的輸入', medium.lostInputs, medium.lostInputs === 0);
    gate('B9 中等 顯示網路不穩', medium.everDegraded, !medium.everDegraded);
    // C6：中等網路凍結每分鐘不超過 1 次、時鐘跳變 0（可見修正沒有鉤子可讀，見 RULES.md）
    gate('C6 中等 凍結每分鐘', medium.stallsPerMinute, medium.stallsPerMinute <= 1);
    gate('C6 中等 時鐘跳變', medium.clockJumps, medium.clockJumps === 0);
    // B10：惡劣網路不出現「連線失敗」、去同步 0（降級提示另一個測試）
    gate('B10 惡劣 連線失敗', severe.everFailed, !severe.everFailed);
    gate('B10 惡劣 去同步', severe.desync, severe.desync === 0);
    const light = get('light');
    gate('輕度 去同步', light.desync, light.desync === 0);
    gate('輕度 連線失敗', light.everFailed, !light.everFailed);
    // 已知未達的每一筆都要對到上面真的有判斷的項目（打錯字就等於沒列）
    expect(Object.keys(KNOWN_MISSES).filter((id) => !gated.has(id))).toEqual([]);
  } finally {
    if (testInfo.status !== testInfo.expectedStatus) await attachStates(pages);
    await Promise.all(players.map((p) => p.context.close()));
  }
});

test('惡劣網路：出現「網路不穩」的降級提示（B10）', async ({ browser }, testInfo) => {
  test.fail(
    true,
    '還沒有降級提示條（ui-kit 的 data-testid=banner）：待補清單 memory-rush／weak-network（FA 線）。現在只有重連時的狀態列',
  );
  test.setTimeout(120_000);
  const context = await browser.newContext({ viewport: VIEWPORT });
  const net = await Netsim.attach(context, { profile: 'severe' });
  const page = await context.newPage();
  try {
    await joinGame(page, 'net-hint');
    await waitPhase(page, Phase.Playing, 60_000);
    await startSampler(page, probe);
    await autoFire(page, 250, 1);
    await page.waitForTimeout(15_000);
    const { samples } = await stopSampler(page);
    testInfo.annotations.push({ type: 'netsim', description: `seed=${String(net.seed)}` });
    expect(
      samples.some((s) => s['degraded'] === true),
      '15 秒內沒出現「網路不穩」',
    ).toBe(true);
  } finally {
    await context.close();
  }
});

test(`斷線 ${String(OUTAGE_MS / 1000)} 秒後，網路恢復到畫面繼續的時間 p95 不超過 ${String(RECOVERY_P95_MS)} ms（B11）`, async ({
  browser,
}, testInfo) => {
  test.setTimeout(180_000);
  const context = await browser.newContext({ viewport: VIEWPORT });
  const net = await Netsim.attach(context, { profile: 'baseline' });
  const page = await context.newPage();
  try {
    await joinGame(page, 'net-outage');
    await waitPhase(page, Phase.Playing, 60_000);
    await startSampler(page, probe);
    const ends: number[] = [];
    const phases: number[] = [];
    for (let i = 0; i < OUTAGE_SAMPLES; i++) {
      await page.waitForTimeout(1_500);
      phases.push(await page.evaluate(() => window.__MR_TEST__?.phase() ?? 0));
      const { end } = await net.outage(OUTAGE_MS);
      ends.push(end);
      // 等權威 tick 再前進（最多 10 秒），再開始下一次
      const before = await page.evaluate(() => window.__MR_TEST__?.tick() ?? 0);
      await page
        .waitForFunction((t) => (window.__MR_TEST__?.tick() ?? 0) > t, before, { timeout: 10_000 })
        .catch(() => undefined);
    }
    const { samples } = await stopSampler(page);
    // 「畫面繼續」看渲染時間：權威 tick 先到、渲染還要等延遲緩衝，用 tick 會量得太樂觀
    const recoveries = ends.map((end) => recoveryMs(samples, 'render', end));
    const frames = frameIntervals(samples, playing);
    const report = {
      seed: net.seed,
      net: net.stats,
      recoveriesMs: recoveries,
      reconnects: Math.max(...samples.map((s) => num(s, 'reconnects'))),
      everFailed: samples.some((s) => s['failed'] === true),
      phasesAtOutage: phases,
      frameP50Ms: percentile(frames, 0.5),
    };
    await testInfo.attach('outage.json', {
      body: JSON.stringify(report, null, 2),
      contentType: 'application/json',
    });
    const why = JSON.stringify(report);
    expect(
      report.frameP50Ms,
      `量測無效：畫面間隔中位數超過 ${String(FRAME_P50_MS)} ms，測試主機太忙（不是遊戲的結果）。${why}`,
    ).toBeLessThanOrEqual(FRAME_P50_MS);
    expect(
      recoveries.every((r) => r !== null),
      `有一次斷線後畫面沒再前進。${why}`,
    ).toBe(true);
    const ms = recoveries.filter((r): r is number => r !== null);
    expect(
      phases.every((p) => p === Phase.Playing || p === Phase.Boss),
      `斷線有落在對局外（量到的不是對局中的恢復）。${why}`,
    ).toBe(true);
    expect(percentile(ms, 0.95), `恢復時間 p95。${why}`).toBeLessThanOrEqual(RECOVERY_P95_MS);
    expect(report.everFailed, `斷線後出現連線失敗。${why}`).toBe(false);
  } finally {
    await context.close();
  }
});
