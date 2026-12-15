// 第五款的 L4（驗收 H13、H15）：預備站設定的測試伺服器（e2e/staging）上實際按旋轉到滿格一次。
// 固定的伺服器種子加上這裡的玩家種子，第 11 局滿格、第 10 局局後 17 格存 136：internal/app 的 TestNeonHiveL4Seed
// 走同一條結算釘住這個前提，資料檔或開獎改了那條先紅，這條不會默默變成測不到滿格。
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { open, spin } from '../helpers';

const HIVE_SEED = '00000000000000000000000000047bec';
const URL = `?title=neon-hive&test_seed=${HIVE_SEED}`;

/** 記下播放裡看得到的事：花蜜格標出、飛進蜂巢的光點、整條亮起。只看畫面本身，不碰程式內部。 */
async function watch(page: Page): Promise<void> {
  await page.evaluate(() => {
    const seen = new Set<string>();
    (window as unknown as { hiveSeen: Set<string> }).hiveSeen = seen;
    new MutationObserver(() => {
      if (document.querySelector('.nectar:not([hidden]) .c.on') !== null) seen.add('marked');
      if (document.querySelector('.spark') !== null) seen.add('spark');
      if (document.querySelector('.hive.full') !== null) seen.add('full');
    }).observe(document.body, { subtree: true, childList: true, attributes: true });
  });
}

const seen = (page: Page): Promise<string[]> =>
  page.evaluate(() => [...(window as unknown as { hiveSeen: Set<string> }).hiveSeen].sort());

test('轉到滿格一次：播放、付出那一行、總贏分與紀錄頁一致，驗算相符；重新整理後蜂巢還在', async ({
  page,
}) => {
  // 實際轉 11 局（每局含停輪與蜂巢的播放約 3 秒），加上重新整理、紀錄頁與換種子，超過共用的 60 秒
  test.setTimeout(180_000);
  await open(page, URL);
  const hive = page.getByTestId('meter');
  await expect(hive).toContainText('還差 19 格 · 存了 0');
  await watch(page);
  for (let i = 0; i < 10; i++) await spin(page);
  await expect(hive).toContainText('還差 2 格 · 存了 136');
  // 有花蜜的局：花蜜格標出、飛進蜂巢；還沒滿格，不整條亮起
  expect(await seen(page)).toEqual(['marked', 'spark']);

  // 重新整理：照伺服器的狀態恢復，和這個瀏覽器上次看到的相同，不寫「不同」那一句
  await page.reload();
  await page.waitForSelector('button.spin:not([aria-disabled="true"])');
  await expect(hive).toContainText('還差 2 格 · 存了 136');
  await expect(page.locator('.why')).not.toContainText('上次看到的不同');

  await watch(page);
  await spin(page);
  expect(await seen(page)).toContain('full');
  await expect(hive).toContainText('還差 19 格 · 存了 0');
  await expect(page.locator('.win .lb')).toHaveText('贏分（含蜂巢 152）');
  await expect(page.locator('.win .num')).toHaveText('192');
  await expect(page.locator('.why')).toContainText('蜂巢滿 · 付出 152');

  // 紀錄頁：判獎贏分之後寫花蜜與存入、付出、局前與局後
  await page.click('button.rec');
  await page.locator('.rounds button').first().click();
  const facts = page.locator('.hdt .facts');
  await expect(facts).toContainText('192');
  await expect(facts).toContainText('花蜜 2 顆，存入 16');
  await expect(facts).toContainText('蜂巢滿 · 付出 152');
  await expect(facts).toContainText('局前 17 格・存了 136，局後 0 格・存了 0');

  // 換種子公開這一期的伺服器種子，再驗算滿格那一局：相符（收集條的轉移與前後局都對過）。
  // 網址的固定玩家種子每次換種子都會送同一個；伺服器也是固定種子，同一個承諾加同一個玩家種子會被當成重送。
  // 先拿掉它重開（登入留在這個瀏覽器），換種子才送隨機的玩家種子、真的換到下一期。
  await open(page, '?title=neon-hive');
  await page.click('button.rec');
  await page.click('.seedbox .reseed');
  await expect(page.locator('.seedbox')).toContainText('上一期公開的伺服器種子');
  await page.locator('.rounds button').first().click();
  await page.click('.hdt .run');
  await expect(page.locator('.hdt .verdict')).toHaveText(/^相符：/);
  await expect(page.locator('.hdt .steps')).toContainText('收集條的前後局');
});
