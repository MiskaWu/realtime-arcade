// 一局演出的截圖（不屬於 L4，跟驗算面板的截圖一起跑）：五種視窗尺寸，每種截七張：報點、瞇牌、勝方亮、籌碼飛、演完、
// 發牌中打開「紀錄」的這一局（只有牌桌翻開的牌）、籌碼到了之後的同一局。
// pnpm exec playwright test -c playwright.shots.config.ts show-shots；存到 test-results/shots/。
import { expect, test } from '@playwright/test';
import {
  betBanker,
  fiveCardRound,
  joinAtRoundStart,
  pressSqueeze,
  waitLanded,
  waitNextRound,
  waitPhase,
} from './helpers';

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
    test('報點、瞇牌、勝方亮、籌碼飛、演完、發牌中的紀錄', async ({ page }, info) => {
      const shot = async (name: string): Promise<void> => {
        await page.screenshot({
          path: `${info.project.outputDir}/shots/${size.name}-show-${name}.png`,
        });
      };
      const deal = await fiveCardRound(page);
      await joinAtRoundStart(page);
      await betBanker(page);
      deal.arm();
      await expect(page.locator('[data-call=P]')).toHaveText(/閒 \d 點/, { timeout: 30_000 });
      await shot('call');
      const sq = page.locator('.sq');
      await pressSqueeze(page);
      await expect(sq).toHaveAttribute('data-state', 'peek');
      await expect
        .poll(() =>
          page.evaluate(() =>
            Number(document.querySelector<HTMLElement>('.sq')?.style.getPropertyValue('--peel')),
          ),
        )
        .toBeGreaterThan(0.4);
      await page.mouse.up();
      await shot('squeeze');
      if (await sq.isVisible()) await page.locator('[data-act=sq-open]').click();
      await expect(page.locator('[data-act=main]')).toHaveText('略過', { timeout: 5_000 });
      await shot('win');
      // 飛的時間不到半秒，截圖會慢半拍：一出現就停在飛到一半，截完再放行。
      await page.waitForFunction(
        () => {
          const runs = [...document.querySelectorAll('.fly')].flatMap((e) => e.getAnimations());
          for (const a of runs) {
            a.pause();
            a.currentTime = 150;
          }
          return runs.length > 0;
        },
        undefined,
        { polling: 'raf', timeout: 5_000 },
      );
      await shot('chips');
      await page.evaluate(() => {
        for (const e of document.querySelectorAll('.fly')) {
          for (const a of e.getAnimations()) a.play();
        }
      });
      await waitNextRound(page);
      await shot('done');
      // 下一局發牌中打開「紀錄」：閒家兩張翻開、莊家還沒翻時截一張，籌碼到了再截同一局。
      await waitPhase(page, 'open');
      await waitPhase(page, 'dealing');
      await page.getByTestId('records').click();
      const sheet = page.locator('.vsheet');
      await sheet.locator('.rows button').first().click();
      await page.waitForFunction(
        () => document.querySelectorAll('.vsheet .hand .cd').length === 2,
        undefined,
        { polling: 'raf', timeout: 10_000 },
      );
      await shot('record-dealing');
      await waitPhase(page, 'result');
      await waitLanded(page);
      await expect(sheet.locator('.hand .ann')).toContainText('公布');
      await shot('record-done');
    });
  });
}
