// L4：「我要驗牌」一級（game-rules §12）——打完一局，結算面板出現，六項全部吻合。
import { expect, test } from '@playwright/test';
import { Phase, autoFire, joinGame, waitPhase, waitResult } from './helpers';

test('結算後驗牌：六項全部打勾', async ({ page }) => {
  await joinGame(page, 'e2e-verify');
  await waitPhase(page, Phase.Playing);
  await autoFire(page, 300, 2);
  await waitResult(page);

  const result = page.getByTestId('result');
  await expect(result).toBeVisible({ timeout: 15_000 });
  await expect(result.locator('tr.me')).toHaveCount(1);
  await page.getByTestId('verify').click();
  const panel = page.getByTestId('verify-panel');
  await expect(panel).toBeVisible();
  for (const key of ['commit', 'market', 'spawn', 'roll', 'refurb', 'score']) {
    await expect(panel.locator(`[data-verify-item="${key}"]`)).toHaveAttribute('data-ok', 'true');
  }
  expect(await page.evaluate(() => window.__MR_TEST__?.verify().every((i) => i.ok))).toBe(true);
  expect(await page.evaluate(() => window.__MR_TEST__?.desyncCount())).toBe(0);
});
