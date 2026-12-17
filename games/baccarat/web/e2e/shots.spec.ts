// 驗算面板的截圖（不屬於 L4）：四種視窗尺寸（tools/uicheck 的 phoneLandscapeS、phoneLandscapeL、desktop、desktopL）
// 加上平板直拿（觸控為主、照目前的轉向規則轉 90 度）。每種截四張：牌桌（入口）、牌被換過那局驗算完（不符）、清單、下一局驗算完（相符）。
// pnpm exec playwright test -c playwright.shots.config.ts；存到 test-results/shots/。
import { expect, test } from '@playwright/test';
import { betBanker, joinAtRoundStart, swapBankerSecond, waitLanded, waitPhase } from './helpers';

const SIZES = [
  { name: 'phoneLandscapeS', width: 844, height: 390, touch: true },
  { name: 'phoneLandscapeL', width: 915, height: 412, touch: true },
  { name: 'desktop', width: 1280, height: 720, touch: false },
  { name: 'desktopL', width: 1920, height: 1080, touch: false },
  { name: 'tabletPortrait', width: 820, height: 1180, touch: true },
] as const;

for (const size of SIZES) {
  test.describe(size.name, () => {
    test.use({
      viewport: { width: size.width, height: size.height },
      hasTouch: size.touch,
      isMobile: size.touch,
    });
    test('清單、不符、相符', async ({ page }, info) => {
      const shot = async (name: string): Promise<void> => {
        await page.screenshot({ path: `${info.project.outputDir}/shots/${size.name}-${name}.png` });
      };
      const swap = await swapBankerSecond(page);
      await joinAtRoundStart(page);
      swap.arm();
      await waitPhase(page, 'result');
      await waitLanded(page);
      expect(swap.swapped()).toBe(true);
      const panel = page.getByTestId('verify-panel');
      await shot('table');
      // 牌被換過的那一局：從路單打開
      await page.locator('.top button.dots').click();
      await panel.getByRole('button', { name: '驗算這一局' }).click();
      await expect(panel.getByTestId('verdict')).toContainText('不符');
      await shot('mismatch');
      await page.keyboard.press('Escape');
      // 下一局押一注、玩完：從「紀錄」打開
      await waitPhase(page, 'open');
      await betBanker(page);
      await waitPhase(page, 'result');
      await waitLanded(page);
      await page.getByTestId('records').click();
      const row = panel.locator('.rows button').filter({ hasText: '可驗算' }).first();
      await expect(row).toBeVisible();
      await shot('list');
      await row.click();
      await panel.getByRole('button', { name: '驗算這一局' }).click();
      await expect(panel.getByTestId('verdict')).toContainText('相符');
      await shot('match');
    });
  });
}
