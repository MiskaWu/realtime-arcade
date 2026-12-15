// slots 的 L4 共用：等到能轉、轉一局、讀紀錄頁。等待一律等頁面上的事本身，不用固定秒數。
import { expect } from '@playwright/test';
import type { Page } from '@playwright/test';

/** 固定的玩家種子：測試建置才讀網址的 test_seed（src/app/testSeed.ts）。和 playwright.config.ts 的固定伺服器種子一起，每一局的結果事先就定了。 */
export const TEST_CLIENT_SEED = '0123456789abcdef0123456789abcdef';

const READY = 'button.spin:not([aria-disabled="true"])';

/** 打開一款，等到「旋轉」可以按。 */
export async function open(page: Page, query = ''): Promise<void> {
  await page.goto(`/${query}`);
  await page.waitForSelector(READY);
}

/** 按「旋轉」並等到這一局結束（按鈕先變成不能按、再變回可以按）。 */
export async function spin(page: Page): Promise<void> {
  const button = page.locator('button.spin');
  await button.click();
  await expect(button).toHaveAttribute('aria-disabled', 'true');
  await page.waitForSelector(READY, { timeout: 30_000 });
}

/** 紀錄頁最新一局的明細：承諾、玩家種子、盤面與事實欄，原樣回傳給呼叫端比對。 */
export async function lastRound(
  page: Page,
): Promise<{ facts: string; seeds: string; board: string }> {
  await page.click('button.rec');
  const row = page.locator('.rounds button').first();
  await row.waitFor();
  await row.click();
  await page.waitForSelector('.hdt:not([hidden]) .facts');
  return page.evaluate(() => {
    const text = (s: string): string => document.querySelector(`.hdt ${s}`)?.textContent ?? '';
    return {
      facts: text('.facts'),
      seeds: text('.seeds'),
      board: document.querySelector('.hdt .board')?.innerHTML ?? '',
    };
  });
}
