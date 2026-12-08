// L4：行動版（frontend §10）——橫向可玩、觸控按下即開火、按鈕 ≥ 44 px、直向顯示轉向提示。
import { expect, test } from '@playwright/test';
import { Phase, joinGame, waitPhase } from './helpers';

test('橫向手機：觸控開火、按鈕夠大', async ({ page }) => {
  await joinGame(page, 'e2e-mobile');
  await expect(page.locator('.rotate-hint')).toBeHidden();
  await waitPhase(page, Phase.Playing);
  await page.waitForTimeout(300);

  for (const b of await page.locator('[data-bet]').all()) {
    const box = await b.boundingBox();
    expect(box?.width ?? 0).toBeGreaterThanOrEqual(44);
    expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);
  }
  await page.locator('[data-bet="2"]').tap();
  await expect(page.locator('[data-bet="2"]')).toHaveAttribute('aria-pressed', 'true');

  // 點在場地中央偏上：按下就開火（art-direction §8）
  const vp = page.viewportSize();
  if (vp === null) throw new Error('no viewport');
  await page.touchscreen.tap(vp.width / 2, vp.height / 3);
  await page.waitForFunction(() => (window.__MR_TEST__?.predictions().length ?? 0) > 0, undefined, {
    timeout: 2_000,
  });
  const p = await page.evaluate(() => window.__MR_TEST__?.predictions().at(-1));
  expect(p?.bet).toBe(2);
  await page.waitForFunction(
    () => window.__MR_TEST__?.predictions().at(-1)?.status === 'bound',
    undefined,
    { timeout: 2_000 },
  );
});

test('直向手機：顯示「請轉橫向」', async ({ page }) => {
  const vp = page.viewportSize();
  if (vp === null) throw new Error('no viewport');
  await page.setViewportSize({
    width: Math.min(vp.width, vp.height),
    height: Math.max(vp.width, vp.height),
  });
  await page.goto('/');
  await expect(page.locator('.rotate-hint')).toBeVisible();
});
