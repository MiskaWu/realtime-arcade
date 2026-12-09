// L4：占位幾何截圖比對（frontend §12，容許差 1%）。?gallery=1 只在測試建置存在，畫面固定、沒有亂數。
// 第一次執行（或素材刻意改變時）以 `playwright test placeholder-visual --update-snapshots` 產生基準圖並審過再提交。
import { expect, test } from '@playwright/test';
import { atLeast, openGame } from './helpers';

test('占位素材 gallery', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await openGame(page, '?gallery=1');
  await atLeast(page, 500);
  await expect(page.locator('#stage canvas')).toHaveScreenshot('gallery.png', {
    maxDiffPixelRatio: 0.01,
  });
});
