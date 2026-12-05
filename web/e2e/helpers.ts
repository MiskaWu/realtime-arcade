// L4 共用：開頁、配對、等階段、讀測試鉤子（netcode §12）。
import { expect, test } from '@playwright/test';
import type { APIRequestContext, Page } from '@playwright/test';

export const Phase = { Waiting: 1, Countdown: 2, Playing: 3, Boss: 4, Settling: 5 } as const;
export const ROUND_TICKS = 1800;

/** 開首頁、等 PixiJS 與測試鉤子就緒。 */
export async function openGame(page: Page, query = ''): Promise<void> {
  await page.goto(`/${query}`);
  await page.waitForSelector('body[data-ready="1"]');
  await page.waitForFunction(() => window.__MR_TEST__ !== undefined);
}

/** 在大廳輸入名稱、按開始配對，等到拿到房間與座位。 */
export async function joinGame(page: Page, name: string): Promise<void> {
  await openGame(page);
  await page.getByTestId('name').fill(name);
  await page.getByTestId('start').click();
  await page.waitForFunction(() => (window.__MR_TEST__?.roomId() ?? '') !== '', undefined, {
    timeout: 20_000,
  });
}

export async function waitPhase(page: Page, phase: number, timeout = 20_000): Promise<void> {
  await page.waitForFunction((p) => (window.__MR_TEST__?.phase() ?? 0) >= p, phase, { timeout });
}

export async function waitResult(page: Page, timeout = 130_000): Promise<void> {
  await page.waitForFunction(() => window.__MR_TEST__?.result() !== null, undefined, { timeout });
}

/** 合法角度範圍的中間值加上偏移（夾在範圍內）。 */
export async function aimAt(page: Page, offset: number): Promise<number> {
  const [lo, hi] = await page.evaluate(() => window.__MR_TEST__?.aimRange() ?? [0, 0]);
  return Math.max(lo, Math.min(hi, Math.round((lo + hi) / 2 + offset)));
}

/** 在頁面內每 intervalMs 以隨機角度開一槍（走與 UI 相同的路徑），直到結算。 */
export async function autoFire(page: Page, intervalMs: number, bet: number): Promise<void> {
  await page.evaluate(
    ([ms, b]) => {
      const hook = window.__MR_TEST__;
      if (hook === undefined) return;
      const [lo, hi] = hook.aimRange();
      const id = window.setInterval(() => {
        if (hook.result() !== null) {
          window.clearInterval(id);
          return;
        }
        hook.fire(Math.round(lo + Math.random() * (hi - lo)), b);
      }, ms);
    },
    [intervalMs, bet] as const,
  );
}

/** 伺服器在測試模式提供的狀態雜湊（保留最近 200 tick；沒有回 null）。 */
export async function serverHash(
  request: APIRequestContext,
  room: string,
  tick: number,
): Promise<string | null> {
  const res = await request.get(
    `/debug/hash?room=${encodeURIComponent(room)}&tick=${String(tick)}`,
  );
  if (res.status() === 404) return null;
  expect(res.status()).toBe(200);
  return (await res.text()).trim();
}

/** 失敗時把每頁的 publicState() 附到報告（L4：失敗時保存四頁狀態）。 */
export async function attachStates(pages: readonly Page[]): Promise<void> {
  for (const [i, p] of pages.entries()) {
    const state = await p
      .evaluate(() => JSON.stringify(window.__MR_TEST__?.publicState() ?? null))
      .catch((e: unknown) => `讀不到：${String(e)}`);
    await test.info().attach(`publicState-${String(i + 1)}.json`, {
      body: state,
      contentType: 'application/json',
    });
  }
}
