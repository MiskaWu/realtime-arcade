// L4：擊破演出（art-direction §6、§6.1、§8；docs/acceptance/m-fx-memory-rush.md）。在 `?gallery=1` 上用 demoFx 播，
// 走和對局相同的路徑（場景的 playKill），讀 fxStats 看演出狀態。播和讀一律經 helpers.ts 的 runFx 在頁面裡一次做完：
// 演出照畫面時間走，分成兩次呼叫就會跟機器快慢賽跑（lessons L-040）。閃光量測用 fxProbe 停下畫面時鐘逐幀讀像素。
// 截圖存到這個測試的輸出夾（PR 附圖用），不做基準比對：動畫的畫格對時間太敏感。
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { openGame, runFx } from './helpers';
import type { FxRun } from './helpers';
import type { FxProbePlan } from '../src/app/test-hook';

const ME = 0;
const OTHER = 2;
const Kind = { MemoryCard: 1, RAM: 2, SSD: 3, Refurb: 4, GPUBoss: 5 } as const;

/** 看的這段時間裡最暗壓到多少。 */
const darkest = (r: FxRun): number => Math.max(...r.frames.map((f) => f.dim));

async function shot(page: Page, name: string): Promise<void> {
  await page.screenshot({ path: test.info().outputPath(`${name}.png`) });
}

test.describe('擊破演出', () => {
  test('自己打下 Boss 才滿版；開頭 1 秒內按開火（空白鍵）不收掉', async ({ page }) => {
    await openGame(page, '?gallery=1');
    const r = await runFx(page, [{ play: ['kill', Kind.GPUBoss] }, { press: true }], 500);
    // 擊殺的那一刻就開始：滿版、震動、28 枚金幣
    expect(r.start.bossShow).toBe(true);
    expect(r.start.shaking).toBe(true);
    expect(r.start.coins).toBe(28);
    expect(darkest(r)).toBeGreaterThan(0.3);
    // 被略過的話 150 ms 內就收掉了
    expect(r.frames.every((f) => f.bossShow)).toBe(true);
    await shot(page, 'desktop-boss-kill'); // 大字彈完、金幣噴起來了
  });

  test('滿版 1 秒後按開火才略過：150 ms 內收掉壓暗與大字，金幣照常飛', async ({ page }) => {
    await openGame(page, '?gallery=1');
    const r = await runFx(page, [{ play: ['kill', Kind.GPUBoss] }, { at: 1050, press: true }], 400);
    expect(r.before[0]?.bossShow).toBe(true);
    const closed = r.frames.find((f) => !f.bossShow);
    expect(closed?.dim).toBe(0);
    // 最後一枚金幣在擊殺後約 2.1 秒才到，滿版自己演完要 2.5 秒：還有金幣在飛，代表是按鍵收掉的
    expect(closed?.coins).toBeGreaterThan(0);
    expect(r.frames.at(-1)?.bossShow).toBe(false);
  });

  test('別人的大獎只在他的名牌旁提示，不壓暗、不震、不滿版', async ({ page }) => {
    await openGame(page, '?gallery=1');
    const r = await runFx(
      page,
      [{ play: ['kill', Kind.Refurb, OTHER] }, { play: ['kill', Kind.GPUBoss, OTHER] }],
      500,
    );
    expect(r.start.badges).toBe(2);
    expect(r.start.coins).toBe(12 + 28);
    // 滿版與震動一開始就看得出來；壓暗要等下一幀才畫，所以看整段（自己打下 Boss 時同樣 500 ms 會壓到 0.3 以上）
    for (const f of [r.start, ...r.frames]) {
      expect(f).toMatchObject({ bossShow: false, shaking: false, dim: 0 });
    }
    await shot(page, 'desktop-other-big-win'); // 金幣開始往他的名牌飛
  });

  test('一般擊破分級：SSD 起有倍率字，假貨不噴金幣', async ({ page }) => {
    await openGame(page, '?gallery=1');
    const r = await runFx(
      page,
      [
        { play: ['kill', Kind.MemoryCard] },
        { play: ['kill', Kind.SSD] },
        { play: ['fake', Kind.Refurb] },
      ],
      400,
    );
    expect(r.start.coins).toBe(3 + 8);
    // 記憶卡 +派彩；SSD +派彩、×10；假貨「假貨 +0」
    expect(r.start.floaters).toBe(4);
    expect(r.start.badges).toBe(0);
    await shot(page, 'desktop-tiers');
  });

  test('Boss 警告依固定時刻：2.5 秒的邊緣警告條與壓暗，之後收掉', async ({ page }) => {
    await openGame(page, '?gallery=1');
    expect((await runFx(page, [], 0)).start.warning).toBe(false);
    const mid = (await runFx(page, [{ play: ['warning', 0] }], 1000)).frames.at(-1);
    expect(mid?.warning).toBe(true);
    expect(mid?.dim).toBeGreaterThan(0.25); // 中段壓暗 30%
    await shot(page, 'desktop-boss-warning');
    const end = (await runFx(page, [], 2500)).frames.at(-1);
    expect(end).toMatchObject({ warning: false, dim: 0 });
  });

  test('分頁回來不補播：特效、金幣、滿版、提示全部收掉', async ({ page }) => {
    await openGame(page, '?gallery=1');
    const r = await runFx(
      page,
      [
        { play: ['kill', Kind.GPUBoss] },
        { play: ['kill', Kind.Refurb, OTHER] },
        { at: 300, resume: true },
      ],
      100,
    );
    // 回來的前一刻都還在演
    expect(r.before[0]).toMatchObject({ coins: 28 + 12, badges: 1, bossShow: true });
    expect(r.before[0]?.dim).toBeGreaterThan(0);
    expect(r.frames.at(-1)).toMatchObject({
      particles: 0,
      coins: 0,
      floaters: 0,
      badges: 0,
      dim: 0,
      warning: false,
      bossShow: false,
      shaking: false,
    });
  });
});

test('手機橫拿（852×393）：滿版與別人的提示都在畫面內', async ({ page }) => {
  await page.setViewportSize({ width: 852, height: 393 });
  await openGame(page, '?gallery=1');
  const r = await runFx(
    page,
    [{ play: ['kill', Kind.Refurb, OTHER] }, { play: ['kill', Kind.GPUBoss] }],
    400,
  );
  expect(r.start.bossShow).toBe(true);
  expect(r.start.badges).toBe(1);
  await shot(page, 'phone-boss-kill-and-badge'); // 大字彈完、金幣噴起來了
});

test.describe('減少動態', () => {
  test.use({ reducedMotion: 'reduce' });

  test('不震、沒有粒子與金幣，文字與壓暗照常淡入淡出', async ({ page }) => {
    await openGame(page, '?gallery=1');
    const r = await runFx(
      page,
      [{ play: ['hit', Kind.RAM] }, { play: ['kill', Kind.SSD] }, { play: ['kill', Kind.GPUBoss] }],
      400,
    );
    expect(r.start.bossShow).toBe(true);
    expect(r.start.floaters).toBeGreaterThan(0);
    for (const f of [r.start, ...r.frames]) {
      expect(f).toMatchObject({ particles: 0, coins: 0, shaking: false });
    }
    expect(darkest(r)).toBeGreaterThan(0.3);
    await shot(page, 'desktop-reduced-motion');
  });
});

/**
 * 亮暗反轉（WCAG 2.3.1 的一般閃光）：相對亮度往反方向變了 0.1 以上、且暗的那端低於 0.8，算一次反轉；
 * 一亮一暗兩次反轉是一次閃光。回傳每次反轉發生在第幾幀。
 */
function reversals(series: readonly number[]): number[] {
  const out: number[] = [];
  let dir = 0;
  let lo = series[0] ?? 0;
  let hi = lo;
  series.forEach((v, i) => {
    if (dir >= 0) hi = Math.max(hi, v);
    if (dir <= 0) lo = Math.min(lo, v);
    if (dir >= 0 && hi - v >= 0.1 && v < 0.8) {
      out.push(i);
      dir = -1;
      lo = v;
    } else if (dir <= 0 && v - lo >= 0.1 && lo < 0.8) {
      out.push(i);
      dir = 1;
      hi = v;
    }
  });
  return out;
}

/** 任何連續 framesPerSecond 幀內最多幾次反轉。 */
function worstWindow(at: readonly number[], framesPerSecond: number): number {
  let worst = 0;
  for (let i = 0; i < at.length; i++) {
    let n = 0;
    for (let j = i; j < at.length && (at[j] ?? 0) - (at[i] ?? 0) < framesPerSecond; j++) n++;
    worst = Math.max(worst, n);
  }
  return worst;
}

test('閃光量測：同一區域任何 1 秒內亮暗反轉不超過 6 次（3 次閃光）', async ({ page }) => {
  await openGame(page, '?gallery=1');
  const FPS = 60;
  const every = (frames: number, gap: number, what: string, kind: number): FxProbePlan['events'] =>
    Array.from({ length: Math.floor(frames / gap) }, (_, i) => ({
      frame: i * gap,
      what,
      kind,
      seat: ME,
    }));
  const QUARTERS = ['q0', 'q1', 'q2', 'q3'];
  // 四人同時打同一隻：每 4 幀（67 ms）一發，比四人各自冷卻 233 ms 加起來還密
  const plans: { name: string; plan: FxProbePlan }[] = [
    {
      name: '一般目標連續被打',
      plan: {
        frames: 180,
        stepMs: 1000 / FPS,
        events: every(180, 4, 'hit', Kind.RAM),
        regions: ['t2', ...QUARTERS],
      },
    },
    {
      name: 'Boss 連續被打',
      plan: {
        frames: 180,
        stepMs: 1000 / FPS,
        events: every(180, 4, 'hit', Kind.GPUBoss),
        regions: ['t5', ...QUARTERS],
      },
    },
    {
      name: '四種一起擊破（含別人的大獎）',
      plan: {
        frames: 120,
        stepMs: 1000 / FPS,
        events: [
          { frame: 0, what: 'kill', kind: Kind.MemoryCard, seat: ME },
          { frame: 0, what: 'kill', kind: Kind.RAM, seat: 1 },
          { frame: 2, what: 'kill', kind: Kind.SSD, seat: ME },
          { frame: 4, what: 'kill', kind: Kind.Refurb, seat: OTHER },
        ],
        regions: QUARTERS,
      },
    },
    {
      name: '自己打下 Boss（滿版）',
      plan: {
        frames: 180,
        stepMs: 1000 / FPS,
        events: [{ frame: 0, what: 'kill', kind: Kind.GPUBoss, seat: ME }],
        regions: QUARTERS,
      },
    },
    {
      name: 'Boss 警告',
      plan: {
        frames: 180,
        stepMs: 1000 / FPS,
        events: [{ frame: 0, what: 'warning', kind: 0, seat: ME }],
        regions: QUARTERS,
      },
    },
  ];
  const report: string[] = [];
  for (const { name, plan } of plans) {
    const series = await page.evaluate((p) => window.__MR_TEST__?.fxProbe(p) ?? [], plan);
    expect(series).toHaveLength(plan.regions.length);
    series.forEach((s, i) => {
      const at = reversals(s);
      const worst = worstWindow(at, FPS);
      const span = Math.max(...s) - Math.min(...s);
      report.push(
        `${name} ${plan.regions[i] ?? '?'}：反轉 ${String(at.length)} 次、任 1 秒最多 ${String(worst)} 次、亮度幅度 ${span.toFixed(3)}`,
      );
      expect(worst, `${name} ${plan.regions[i] ?? '?'}`).toBeLessThanOrEqual(6);
    });
  }
  // 量到的數字附在報告裡（PR 與 art-direction §8 引用）
  await test
    .info()
    .attach('flash-report.txt', { body: report.join('\n'), contentType: 'text/plain' });
});
