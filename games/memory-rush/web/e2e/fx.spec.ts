// L4：擊破演出（art-direction §6、§6.1、§8；docs/acceptance/m-fx-memory-rush.md）。在 `?gallery=1` 上用 demoFx 播，
// 走和對局相同的路徑（場景的 playKill），讀 fxStats 看演出狀態；閃光量測用 fxProbe 停下畫面時鐘逐幀讀像素。
// 截圖存到這個測試的輸出夾（PR 附圖用），不做基準比對：動畫的畫格對時間太敏感。
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { atLeast, openGame } from './helpers';
import type { FxProbePlan, FxStats } from '../src/app/test-hook';

const ME = 0;
const OTHER = 2;
const Kind = { MemoryCard: 1, RAM: 2, SSD: 3, Refurb: 4, GPUBoss: 5 } as const;

const stats = (page: Page): Promise<FxStats> =>
  page.evaluate(() => {
    const s = window.__MR_TEST__?.fxStats();
    if (s === undefined) throw new Error('沒有測試鉤子');
    return s;
  });

async function demo(page: Page, what: string, kind: number, seat = ME): Promise<void> {
  await page.evaluate(
    ([w, k, s]) => {
      window.__MR_TEST__?.demoFx(w, k, s);
    },
    [what, kind, seat] as const,
  );
}

async function shot(page: Page, name: string): Promise<void> {
  await page.screenshot({ path: test.info().outputPath(`${name}.png`) });
}

test.describe('擊破演出', () => {
  test('自己打下 Boss 才滿版；開頭 1 秒內按開火（空白鍵）不收掉', async ({ page }) => {
    await openGame(page, '?gallery=1');
    // 擊破與按鍵在同一次呼叫裡送出：一定落在開頭 1 秒內，不受機器快慢影響
    await page.evaluate((kind) => {
      window.__MR_TEST__?.demoFx('kill', kind, 0);
      window.dispatchEvent(new KeyboardEvent('keydown', { code: 'Space', bubbles: true }));
      window.dispatchEvent(new KeyboardEvent('keyup', { code: 'Space', bubbles: true }));
    }, Kind.GPUBoss);
    // 擊殺的那一刻就開始：滿版、震動、28 枚金幣
    const s = await stats(page);
    expect(s.bossShow).toBe(true);
    expect(s.shaking).toBe(true);
    expect(s.coins).toBe(28);
    await expect.poll(async () => (await stats(page)).dim).toBeGreaterThan(0.3);
    await atLeast(page, 300); // 讓大字彈完、金幣噴起來再截；被略過的話 150 ms 內就收掉了
    expect((await stats(page)).bossShow).toBe(true);
    await shot(page, 'desktop-boss-kill');
  });

  test('滿版 1 秒後按開火才略過：150 ms 內收掉壓暗與大字，金幣照常飛', async ({ page }) => {
    await openGame(page, '?gallery=1');
    // 等待與按鍵都在頁面裡計時：機器慢時，測試程式和頁面之間的來回不會吃掉滿版剩下的時間
    const r = await page.evaluate(async (kind) => {
      const hook = window.__MR_TEST__;
      if (hook === undefined) throw new Error('沒有測試鉤子');
      const wait = (ms: number): Promise<void> =>
        new Promise((done) => {
          setTimeout(done, ms);
        });
      hook.demoFx('kill', kind, 0);
      await wait(1050);
      const before = hook.fxStats();
      window.dispatchEvent(new KeyboardEvent('keydown', { code: 'Space', bubbles: true }));
      window.dispatchEvent(new KeyboardEvent('keyup', { code: 'Space', bubbles: true }));
      await wait(400);
      return { before, after: hook.fxStats() };
    }, Kind.GPUBoss);
    expect(r.before.bossShow).toBe(true);
    expect(r.after.bossShow).toBe(false);
    expect(r.after.dim).toBe(0);
    // 最後一枚金幣在擊殺後約 2.1 秒才到，滿版自己演完要 2.5 秒：還有金幣在飛，代表是按鍵收掉的
    expect(r.after.coins).toBeGreaterThan(0);
  });

  test('別人的大獎只在他的名牌旁提示，不壓暗、不震、不滿版', async ({ page }) => {
    await openGame(page, '?gallery=1');
    await demo(page, 'kill', Kind.Refurb, OTHER);
    await demo(page, 'kill', Kind.GPUBoss, OTHER);
    await expect.poll(async () => (await stats(page)).badges).toBe(2);
    const s = await stats(page);
    expect(s.bossShow).toBe(false);
    expect(s.shaking).toBe(false);
    expect(s.dim).toBe(0);
    expect(s.coins).toBe(12 + 28);
    await atLeast(page, 500); // 金幣開始往他的名牌飛
    await shot(page, 'desktop-other-big-win');
  });

  test('一般擊破分級：SSD 起有倍率字，假貨不噴金幣', async ({ page }) => {
    await openGame(page, '?gallery=1');
    await demo(page, 'kill', Kind.MemoryCard);
    await demo(page, 'kill', Kind.SSD);
    await demo(page, 'fake', Kind.Refurb);
    const s = await stats(page);
    expect(s.coins).toBe(3 + 8);
    // 記憶卡 +派彩；SSD +派彩、×10；假貨「假貨 +0」
    expect(s.floaters).toBe(4);
    expect(s.badges).toBe(0);
    await atLeast(page, 400);
    await shot(page, 'desktop-tiers');
  });

  test('Boss 警告依固定時刻：2.5 秒的邊緣警告條與壓暗，之後收掉', async ({ page }) => {
    await openGame(page, '?gallery=1');
    expect((await stats(page)).warning).toBe(false);
    await demo(page, 'warning', 0);
    await expect.poll(async () => (await stats(page)).warning).toBe(true);
    await atLeast(page, 1000); // 停在中段（壓暗 30%）再截
    expect((await stats(page)).dim).toBeGreaterThan(0.25);
    await shot(page, 'desktop-boss-warning');
    await expect.poll(async () => (await stats(page)).warning, { timeout: 5_000 }).toBe(false);
    expect((await stats(page)).dim).toBe(0);
  });

  test('分頁回來不補播：特效、金幣、滿版、提示全部收掉', async ({ page }) => {
    await openGame(page, '?gallery=1');
    await demo(page, 'kill', Kind.GPUBoss);
    await demo(page, 'kill', Kind.Refurb, OTHER);
    await expect.poll(async () => (await stats(page)).bossShow).toBe(true);
    // 分頁回到前景時瀏覽器會送 visibilitychange（document.hidden 是 false），走的是遊戲裡真正的那條路
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    const s = await stats(page);
    expect(s).toEqual({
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
  await demo(page, 'kill', Kind.Refurb, OTHER);
  await demo(page, 'kill', Kind.GPUBoss);
  expect((await stats(page)).bossShow).toBe(true);
  expect((await stats(page)).badges).toBe(1);
  await atLeast(page, 400); // 大字彈完、金幣噴起來再截
  await shot(page, 'phone-boss-kill-and-badge');
});

test.describe('減少動態', () => {
  test.use({ reducedMotion: 'reduce' });

  test('不震、沒有粒子與金幣，文字與壓暗照常淡入淡出', async ({ page }) => {
    await openGame(page, '?gallery=1');
    await demo(page, 'hit', Kind.RAM);
    await demo(page, 'kill', Kind.SSD);
    await demo(page, 'kill', Kind.GPUBoss);
    await expect.poll(async () => (await stats(page)).dim).toBeGreaterThan(0.3);
    const s = await stats(page);
    expect(s.particles).toBe(0);
    expect(s.coins).toBe(0);
    expect(s.shaking).toBe(false);
    expect(s.bossShow).toBe(true);
    expect(s.floaters).toBeGreaterThan(0);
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
