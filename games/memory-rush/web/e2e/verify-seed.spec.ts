// L4：「我要驗牌」一級（game-rules §12）——打完一局，結算面板出現，六項全部吻合。
// 順便驗結算動作列（art-direction §7），以及連點或按著空白鍵撐到結算都不會按到結算的按鈕（art-direction §8）。
import { expect, test } from '@playwright/test';
import type { Locator } from '@playwright/test';
import { Phase, atLeast, autoFire, joinGame, waitPhase, waitResult } from './helpers';

/** 純積分聲明的完整句（platform/web/ui-kit/design/screens-and-states.md §4 的 block 外觀）。 */
const NOTICE_FULL =
  '這裡的遊戲只使用遊戲內積分：不能儲值、不能兌換成現金或任何有價物，也不能轉讓。';

/** 計算後的 rgb()／rgba() 拆成 [r, g, b, a]。 */
function rgba(s: string): [number, number, number, number] {
  const m = /^rgba?\((\d+), (\d+), (\d+)(?:, ([\d.]+))?\)$/.exec(s);
  if (m === null) throw new Error(`看不懂的顏色：${s}`);
  return [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === undefined ? 1 : Number(m[4])];
}

/** WCAG 2 的對比（兩色都不透明）。 */
function contrast(a: string, b: string): number {
  const lum = (c: string): number => {
    const [r, g, bl] = rgba(c).map((v) => {
      const x = v / 255;
      return x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * (r ?? 0) + 0.7152 * (g ?? 0) + 0.0722 * (bl ?? 0);
  };
  const [hi, lo] = [lum(a), lum(b)].sort((p, q) => q - p);
  return ((hi ?? 0) + 0.05) / ((lo ?? 0) + 0.05);
}

/** 面板的底色不透明（art-direction §2：半透明時底下經過亮的物件，文字會低於 4.5:1）。 */
async function expectOpaque(panel: Locator, what: string): Promise<void> {
  const bg = await panel.evaluate((e) => getComputedStyle(e).backgroundColor);
  expect(rgba(bg)[3], `${what}的底色 ${bg} 不是不透明的`).toBe(1);
}

test('結算後驗牌：六項全部打勾', async ({ page }) => {
  // 開局倒數（版面稿 §5.2）：頁面一載入就記下中央大字的每一次變化，倒數只有 3 秒，等到才開始看會漏掉
  await page.addInitScript(() => {
    const seen: string[] = [];
    (window as unknown as { __e2eCountdown: string[] }).__e2eCountdown = seen;
    const read = (): void => {
      const box = document.querySelector<HTMLElement>('[data-testid="start-countdown"]');
      const digit = box === null || box.hidden ? '' : (box.querySelector('b')?.textContent ?? '');
      if (digit !== '' && seen.at(-1) !== digit) seen.push(digit);
    };
    new MutationObserver(read).observe(document, {
      subtree: true,
      childList: true,
      characterData: true,
      attributes: true,
    });
  });
  await joinGame(page, 'e2e-verify');
  await waitPhase(page, Phase.Playing);
  const startCountdown = page.getByTestId('start-countdown');
  await expect(startCountdown).toBeHidden();
  expect(
    await page.evaluate(() => (window as unknown as { __e2eCountdown: string[] }).__e2eCountdown),
    '開局倒數要依序顯示 3、2、1',
  ).toEqual(['3', '2', '1']);
  const result = page.getByTestId('result');
  // 開局就按下空白鍵、一路按著撐到結算：按下時面板一定還沒出現，不用趕在結算前的一小段時間內按（lessons L-040）
  await page.keyboard.down(' ');
  await autoFire(page, 300, 2);

  // Boss 的漲價紅脈動（版面稿 §5.3）：倒數有不透明底板，脈動只放大、不調淡，一整個週期都不低於 4.5:1
  await waitPhase(page, Phase.Boss, 90_000);
  const cd = page.locator('.hud .countdown');
  await expect(cd).toHaveClass(/\bpulse\b/);
  await expectOpaque(cd, '局時倒數');
  const pulse = await cd.evaluate(async (e) => {
    const out: { opacity: string; color: string; bg: string; anim: string }[] = [];
    for (let i = 0; i < 12; i++) {
      const s = getComputedStyle(e);
      out.push({
        opacity: s.opacity,
        color: s.color,
        bg: s.backgroundColor,
        anim: s.animationName,
      });
      await new Promise((r) => setTimeout(r, 90));
    }
    return out;
  });
  for (const p of pulse) {
    expect(p.anim, 'Boss 階段的倒數要脈動').toBe('pulse');
    expect(p.opacity, '脈動不得調淡倒數的字').toBe('1');
    expect(rgba(p.color)[3], `倒數的字 ${p.color} 不是不透明的`).toBe(1);
    expect(contrast(p.color, p.bg), `倒數 ${p.color} 對底板 ${p.bg}`).toBeGreaterThanOrEqual(4.5);
  }

  await waitResult(page);
  await expect(result).toBeVisible({ timeout: 15_000 });
  await expectOpaque(result, '結算面板');
  await expect(result.getByTestId('points-only-notice')).toHaveText(NOTICE_FULL);
  // 聲明在固定的動作列裡：不用捲動就整句看得到（放在捲動的內容裡時，矮螢幕上會被動作列蓋住）
  await expect(result.locator('.row.actions [data-testid="points-only-notice"]')).toBeInViewport({
    ratio: 1,
  });
  // 防誤觸（state/result-guard.ts）：還按著就不開放，按多久都一樣；等的時間比「至少 1 秒」長就好
  const again = page.getByTestId('again');
  await atLeast(page, 1_500);
  await expect(again).toBeDisabled();
  // 換成在「再來一局」上按住滑鼠，再放開空白鍵：按著不放時瀏覽器會一直送 repeat 的 keydown
  const target = await again.boundingBox();
  if (target === null) throw new Error('量不到「再來一局」');
  await page.mouse.move(target.x + target.width / 2, target.y + target.height / 2);
  await page.mouse.down();
  await page.keyboard.down(' ');
  // 放開時按著 Option：macOS 送的 key 是不換行空白，認不出來的話會以為還按著，按鈕就永遠不開放
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('Input.dispatchKeyEvent', {
    type: 'keyUp',
    key: '\u00a0',
    code: 'Space',
    windowsVirtualKeyCode: 32,
    modifiers: 1,
  });
  await atLeast(page, 1_500);
  await expect(again).toBeDisabled();
  await page.mouse.up();
  // 停手之後才開放，焦點在主要動作；放開的那兩下都沒有按到
  await expect(again).toBeEnabled();
  await expect(again).toBeFocused();
  await expect(result).toBeVisible();
  await expect(page.getByTestId('verify-panel')).toBeHidden();
  // 結算時押注鈕停用（版面與狀態稿 §5.4）
  for (const b of await page.locator('[data-bet]').all()) await expect(b).toBeDisabled();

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
  await expectOpaque(panel, '驗牌面板');
  await expect(panel.getByTestId('points-only-notice')).toHaveText(NOTICE_FULL);
  await expect(panel.locator('.row.actions [data-testid="points-only-notice"]')).toBeInViewport({
    ratio: 1,
  });

  // 驗牌的動作列（版面稿 §5.5）：「回結算」是主要動作、在最右；焦點跟著畫面走，不掉到頁面本身（#69）
  await expect(panel.locator('#verify-title')).toBeFocused();
  const back = panel.getByTestId('verify-close');
  await expect(back).toHaveText('回結算');
  await expect(back).toHaveClass(/\bprimary\b/);
  const b = await back.boundingBox();
  const vp = await panel.boundingBox();
  if (b === null || vp === null) throw new Error('量不到「回結算」');
  expect(vp.x + vp.width - (b.x + b.width)).toBeLessThanOrEqual(28);
  await back.click();
  await expect(panel).toBeHidden();
  await expect(result).toBeVisible();
  await expect(verify).toBeFocused();
});
