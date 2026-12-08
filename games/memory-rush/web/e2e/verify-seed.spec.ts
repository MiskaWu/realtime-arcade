// L4：「我要驗牌」一級（game-rules §12）——打完一局，結算面板出現，六項全部吻合。
// 順便驗結算動作列（art-direction §7），以及連點或按著空白鍵撐到結算都不會按到結算的按鈕（art-direction §8）。
import { expect, test } from '@playwright/test';
import { Phase, autoFire, joinGame, waitPhase, waitResult } from './helpers';

test('結算後驗牌：六項全部打勾', async ({ page }) => {
  await joinGame(page, 'e2e-verify');
  await waitPhase(page, Phase.Playing);
  await autoFire(page, 300, 2);
  await waitResult(page);
  const result = page.getByTestId('result');

  // 收到結算到面板出現之間（renderTick 走到 1800 再加 0.5 秒）按下空白鍵、一路按著。
  // 按下那一刻面板必須還沒出現，否則測的是「對著按鈕按空白鍵」，不是這個情境。
  await page.evaluate(() => {
    window.addEventListener(
      'keydown',
      (e) => {
        if (e.key !== ' ' || e.repeat) return;
        const hidden = document.querySelector('[data-testid="result"]')?.hasAttribute('hidden');
        document.body.dataset['spaceDownResultHidden'] = String(hidden);
      },
      { capture: true, once: true },
    );
    // 還在連點時面板跳出來：出現後的 0.5 秒兩顆按鈕一直被點到
    const panel = document.querySelector('[data-testid="result"]');
    if (panel === null) throw new Error('找不到結算面板');
    new MutationObserver((_, ob) => {
      ob.disconnect();
      let n = 0;
      const timer = setInterval(() => {
        for (const id of ['verify', 'again']) {
          document.querySelector<HTMLElement>(`[data-testid="${id}"]`)?.click();
        }
        document.body.dataset['mashed'] = String(++n);
        if (n === 10) clearInterval(timer);
      }, 50);
    }).observe(panel, { attributes: true, attributeFilter: ['hidden'] });
  });
  await page.keyboard.down(' ');
  await expect(page.locator('body')).toHaveAttribute('data-space-down-result-hidden', 'true');
  await expect(result).toBeVisible({ timeout: 15_000 });
  await expect(page.locator('body')).toHaveAttribute('data-mashed', '10');
  await expect(page.getByTestId('verify-panel')).toBeHidden();
  await expect(result).toBeVisible();
  // 防誤觸的時間過了：按鈕可以按，焦點在主要動作
  const again = page.getByTestId('again');
  await expect(again).toBeEnabled();
  await expect(again).toBeFocused();
  // 結算時押注鈕停用（版面與狀態稿 §5.4）
  for (const b of await page.locator('[data-bet]').all()) await expect(b).toBeDisabled();
  // 按著不放時瀏覽器會一直送 repeat 的 keydown，落在有焦點的按鈕上；放開時 keyup 也落在那裡
  await page.keyboard.down(' ');
  await page.keyboard.up(' ');
  await expect(page.getByTestId('verify-panel')).toBeHidden();
  await expect(result).toBeVisible();

  // 動作列靠右：「再來一局」在最右、主要外觀；「我要驗牌」在它左邊、同一列、次要外觀
  const verify = page.getByTestId('verify');
  await expect(again).toHaveClass(/\bprimary\b/);
  await expect(verify).not.toHaveClass(/\bprimary\b/);
  const a = await again.boundingBox();
  const v = await verify.boundingBox();
  const panelBox = await result.boundingBox();
  if (a === null || v === null || panelBox === null) throw new Error('量不到結算按鈕');
  expect(a.x).toBeGreaterThanOrEqual(v.x + v.width);
  expect(Math.abs(a.y + a.height / 2 - (v.y + v.height / 2))).toBeLessThan(2);
  // 右緣貼著面板內緣（內距 24 + 外框 2，留 2 px 誤差）
  expect(panelBox.x + panelBox.width - (a.x + a.width)).toBeLessThanOrEqual(28);

  // 矮視窗：內容要捲動，動作列仍然整排看得到
  await page.setViewportSize({ width: 667, height: 320 });
  await expect(again).toBeInViewport({ ratio: 1 });
  await expect(verify).toBeInViewport({ ratio: 1 });
  await page.setViewportSize({ width: 1600, height: 900 });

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
