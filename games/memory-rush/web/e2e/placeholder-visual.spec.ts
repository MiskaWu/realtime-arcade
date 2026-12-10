// L4：素材展示頁截圖比對（frontend §12，容許差 1%）。?gallery=1 只在測試建置存在，畫面固定、沒有亂數。
// 排出 AI 生成的目標物、砲台、特效素材與程式繪製的子彈（art-direction §9、§12）。
// 基準圖只有 Linux 版（CI 跑在 ubuntu）：第一次執行或素材刻意改變時，在 Linux 上以
// `playwright test placeholder-visual --update-snapshots=all` 重產並審過再提交。檔名沿用占位時期的名字，docs/verification.md 引用它。
import { expect, test } from '@playwright/test';
import { atLeast, openGame } from './helpers';

test('素材 gallery', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await openGame(page, '?gallery=1');
  await atLeast(page, 500);
  await expect(page.locator('#stage canvas')).toHaveScreenshot('gallery.png', {
    maxDiffPixelRatio: 0.01,
  });
});
