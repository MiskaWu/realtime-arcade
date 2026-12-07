// README 截圖（不是驗證層）：由 `make readme-shots` 以 playwright.readme.config.ts 執行，L4 不會跑到。
// 四個頁面同房打一局：第 1 頁在遊戲中段截一張，結算後按「我要驗牌」再截一張，存到 docs/images/。
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { Phase, autoFire, joinGame, waitPhase, waitResult } from './helpers';

const OUT = '../docs/images';

test('README 截圖：遊戲中與驗牌', async ({ browser }) => {
  test.setTimeout(200_000);
  const contexts = await Promise.all(
    [0, 1, 2, 3].map(() => browser.newContext({ viewport: { width: 1600, height: 900 } })),
  );
  const pages: Page[] = await Promise.all(contexts.map((c) => c.newPage()));
  try {
    await Promise.all(
      pages.map((p, i) => joinGame(p, ['小明', '阿華', 'Mina', 'Kenji'][i] ?? 'P')),
    );
    await Promise.all(pages.map((p) => waitPhase(p, Phase.Playing)));
    await Promise.all(pages.map((p, i) => autoFire(p, 260 + i * 35, [1, 2, 5, 2][i] ?? 1)));

    const first = pages[0];
    if (first === undefined) throw new Error('no page');
    // 30 秒左右場上目標、子彈與行情都有了
    await first.waitForTimeout(30_000);
    await first.screenshot({ path: `${OUT}/gameplay.png` });

    await Promise.all(pages.map((p) => waitResult(p)));
    await expect(first.getByTestId('result')).toBeVisible({ timeout: 15_000 });
    await first.getByTestId('verify').click();
    await expect(first.locator('[data-verify-item]')).toHaveCount(6);
    await expect(first.locator('[data-verify-item][data-ok="false"]')).toHaveCount(0);
    await first.screenshot({ path: `${OUT}/verify.png` });
  } finally {
    await Promise.all(contexts.map((c) => c.close()));
  }
});
