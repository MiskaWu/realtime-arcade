// 示範身分入口（docs/acceptance/g-gm-demo-entry.md D1–D3、D5、D8–D10）：登入頁點一位示範身分進去，
// 走完「Mia 申請 → 頂列換成老周 → 核准 → 稽核紀錄看得到」。預備站（MR_STAGE=next，有正式帳號）與
// 正式站（沒設 MR_STAGE，只有示範身分）各走一次：兩邊是同一套服務，差別只在收不收正式帳號。
import type { Page } from '@playwright/test';
import { expect, findPlayer, test } from './gm';

const PLAYER = 'p-demo';

const persona = (page: Page, name: string) =>
  page.locator('#personas .persona').filter({ hasText: name });
const switchTo = (page: Page, name: string) =>
  page.locator('#switch-list button').filter({ hasText: name });
const token = (page: Page): Promise<string> =>
  page.evaluate(
    () =>
      (JSON.parse(sessionStorage.getItem('gm.session') ?? '{}') as { token?: string }).token ?? '',
  );

/** 從登入頁點 Mia 進去，提出一筆超過門檻的調整（成為申請）；open 時抽屜留著。 */
const miaFiles = async (page: Page, url: string, open = false): Promise<void> => {
  await page.goto(url + '/gm/');
  await expect(page.locator('#personas .persona')).toHaveCount(4);
  await persona(page, 'Mia').click();
  await expect(page.locator('#bench')).toBeVisible();
  await expect(page.locator('#me-name')).toHaveText('Mia');
  await expect(page.locator('#me-roles')).toHaveText('營運・示範');
  await findPlayer(page, PLAYER);
  await page.click('#open-adjust');
  await page.fill('#amount', '5000');
  await page.fill('#reason', '週末活動獎勵');
  // 原因是自由填的字：示範身分提醒這是共用資料（D10）
  await expect(page.locator('#reason-hint')).toContainText('這是共用示範資料，請不要填真實個資');
  await expect(page.locator('#adjust-submit')).toHaveText('送出申請');
  await page.click('#adjust-submit');
  await expect(page.locator('#result-title')).toContainText('已送出申請');
  if (!open) {
    await page.keyboard.press('Escape');
  }
};

for (const stage of ['next', 'prod'] as const) {
  test.describe(stage === 'next' ? '預備站' : '正式站', () => {
    test.use({ stage });

    test('登入頁：示範身分在最上面，帳號＋金鑰收在下面', async ({ page, gm }) => {
      await page.goto(gm.url + '/gm/');
      await expect(page.locator('#demo-title')).toHaveText('用示範身分進入');
      // 頁首的環境標示（D9）與不要填真實個資的提醒（D10）
      await expect(page.locator('#env')).toHaveText(
        stage === 'prod' ? '示範站：資料是示範用，不會動到玩家帳' : '預備環境',
      );
      await expect(page.locator('#demo-entry')).toContainText('這是共用示範資料，請不要填真實個資');
      await expect(page.locator('#demo-entry')).toContainText(
        '示範身分做的事都標成示範，不能動已接上遊戲的真帳',
      );
      await expect(page.locator('#personas .persona .persona-name')).toHaveText([
        '小安',
        '阿哲',
        'Mia',
        '老周',
      ]);
      const more = page.locator('#signin-more');
      if (stage === 'prod') {
        // 正式站沒有正式帳號：帳號＋金鑰整段不出現
        await expect(more).toBeHidden();
      } else {
        await expect(more).toBeVisible();
        await expect(page.locator('#account')).toBeHidden();
        await page.click('#signin-more summary');
        await expect(page.locator('#account')).toBeVisible();
      }
    });

    test('Mia 申請、頂列換成老周、核准，稽核紀錄看得到兩個人', async ({ page, gm }) => {
      await miaFiles(page, gm.url);
      const mia = await token(page);

      await switchTo(page, '老周').click();
      await expect(page.locator('#me-name')).toHaveText('老周');
      await expect(page.locator('#me-roles')).toHaveText('核准・示範');
      await expect(page.locator('#work-msg')).toHaveText('已換成 老周（核准）。');
      // 核准人換進來直接到待決申請
      await expect(page.locator('#nav-requests')).toHaveAttribute('aria-current', 'page');
      // 舊的權杖在新的登入成功之後才登出
      await expect.poll(async () => (await gm.call('GET', 'me', mia)).status).toBe(401);

      const c = page.locator('#req-list .req').first();
      await expect(c.locator('[data-f="by"]')).toHaveText('Mia');
      await expect(c.locator('[data-f="reason"]')).toHaveText('週末活動獎勵');
      await c.locator('[data-act="ask-approve"]').click();
      await c.locator('[data-f="note-input"]').fill('活動名單對過');
      await c.locator('[data-act="confirm"]').click();
      await expect(page.locator('#req-msg')).toContainText('已核准');
      await expect(page.locator('#req-msg')).toContainText('帳已記上');

      await page.click('#nav-audit');
      const rows = page.locator('#audit-rows tr');
      const row = (actor: string, outcome: string) =>
        rows
          .filter({ has: page.locator('[data-f="actor"]', { hasText: actor }) })
          .filter({ has: page.locator(`[data-f="outcome"][data-outcome="${outcome}"]`) });
      await expect(row('Mia', 'pending')).toHaveCount(1);
      await expect(row('Mia', 'pending').locator('[data-f="amount"]')).toHaveText('+5,000');
      await expect(row('老周', 'done')).toHaveCount(1);
      // 示範身分做的事都標成示範
      await expect(rows.first().locator('[data-f="roles"]')).toContainText('示範');
    });

    test('送出申請後右下的主按鈕直接換成老周去核准，核准後稽核紀錄看得到', async ({ page, gm }) => {
      await miaFiles(page, gm.url, true);
      const mia = await token(page);
      const go = page.locator('#adjust-submit');
      await expect(go).toHaveText('換成老周去核准');
      await expect(page.locator('#adjust-cancel')).toHaveText('關閉');
      await expect(page.locator('#adjust-result')).toBeInViewport({ ratio: 1 });
      await go.click();
      await expect(page.locator('#drawer')).toBeHidden();
      await expect(page.locator('#me-name')).toHaveText('老周');
      await expect(page.locator('#nav-requests')).toHaveAttribute('aria-current', 'page');
      await expect.poll(async () => (await gm.call('GET', 'me', mia)).status).toBe(401);

      const c = page.locator('#req-list .req').first();
      await expect(c.locator('[data-f="by"]')).toHaveText('Mia');
      await c.locator('[data-act="ask-approve"]').click();
      await c.locator('[data-act="confirm"]').click();
      await expect(page.locator('#req-msg')).toContainText('已核准');

      await page.click('#nav-audit');
      const rows = page.locator('#audit-rows tr');
      const row = (actor: string, outcome: string) =>
        rows
          .filter({ has: page.locator('[data-f="actor"]', { hasText: actor }) })
          .filter({ has: page.locator(`[data-f="outcome"][data-outcome="${outcome}"]`) });
      await expect(row('Mia', 'pending')).toHaveCount(1);
      await expect(row('老周', 'done')).toHaveCount(1);
    });

    test('主按鈕換人失敗：留在原本的人，原因寫在結果框', async ({ page, gm }) => {
      await miaFiles(page, gm.url, true);
      await page.route('**/v1/demo/sessions', (r) => r.fulfill({ status: 503, body: '{}' }));
      await page.click('#adjust-submit');
      await expect(page.locator('#result-title')).toHaveText('沒有換成老周，還是 Mia');
      await expect(page.locator('#drawer')).toBeVisible();
      await expect(page.locator('#me-name')).toHaveText('Mia');
      await expect(page.locator('#adjust-submit')).toHaveText('換成老周去核准');
      await expect(page.locator('#adjust-submit')).toBeEnabled();
    });

    test('換人失敗：留在原本的人，寫出原因', async ({ page, gm }) => {
      await miaFiles(page, gm.url);
      const mia = await token(page);
      await page.route('**/v1/demo/sessions', (r) => r.fulfill({ status: 503, body: '{}' }));
      await switchTo(page, '老周').click();
      await expect(page.locator('#work-msg')).toBeVisible();
      await expect(page.locator('#me-name')).toHaveText('Mia');
      await expect(switchTo(page, '老周')).toBeEnabled();
      expect((await gm.call('GET', 'me', mia)).status).toBe(200);
    });

    test('遊戲選單：示範身分不能動的停用並寫明，預設第一款能動的', async ({ page, gm }) => {
      // 本機沒有接遊戲，每一款都是替身：把百家樂改成「已接上」，看選單怎麼標
      await page.route('**/v1/info', async (r) => {
        const res = await r.fetch();
        const body = (await res.json()) as {
          games: { id: string; connected: boolean; demo: boolean }[];
        };
        for (const g of body.games) {
          if (g.id === 'baccarat') {
            g.connected = true;
            g.demo = false;
          }
        }
        await r.fulfill({ response: res, json: body });
      });
      await page.goto(gm.url + '/gm/');
      await persona(page, '阿哲').click();
      await expect(page.locator('#bench')).toBeVisible();
      const bac = page.locator('#game option[value="baccarat"]');
      await expect(bac).toBeDisabled();
      await expect(bac).toContainText('已接上遊戲，示範身分不能動');
      await expect(page.locator('#game')).not.toHaveValue('baccarat');
      const enabled = page.locator('#game option:not([disabled])');
      expect(await enabled.count()).toBeGreaterThan(0);
      await expect(page.locator('#game')).toHaveValue(
        (await enabled.first().getAttribute('value')) ?? '',
      );
    });
  });
}

// 預備站把每一款都接上之後（驗收 g-gm-demo-entry D12，lessons L-1314）：示範身分不能動接上的款，搶記憶體沒有積分，
// 示範流程走只在預備站出現的示範帳本。本機沒有接遊戲，把示範帳本以外的每一款改成「已接上、示範身分不能動」，照預備站上線後的樣子走一遍。
test.describe('預備站全部接上', () => {
  test.use({ stage: 'next' });

  test('示範身分預設示範帳本、標明示範，Mia 申請、老周核准走得完', async ({ page, gm }) => {
    await page.route('**/v1/info', async (r) => {
      const res = await r.fetch();
      const body = (await res.json()) as {
        games: { id: string; connected: boolean; demo: boolean }[];
      };
      for (const g of body.games) {
        if (g.id !== 'demo-ledger') {
          g.connected = true;
          g.demo = false;
        }
      }
      await r.fulfill({ response: res, json: body });
    });
    const note = '示範用：只記在後台，不連任何遊戲，玩家看不到。';
    await page.goto(gm.url + '/gm/');
    await persona(page, 'Mia').click();
    await expect(page.locator('#bench')).toBeVisible();
    await expect(page.locator('#game')).toHaveValue('demo-ledger');
    await expect(page.locator('#game option:not([disabled])')).toHaveCount(1);
    await expect(page.locator('#game option[value="demo-ledger"]')).toHaveText(
      '示範帳本（只在後台）',
    );
    await expect(page.locator('#game-hint')).toHaveText(note);
    await findPlayer(page, PLAYER);
    await expect(page.locator('#p-label')).toHaveText('玩家・示範帳本');
    await expect(page.locator('#p-kind-note')).toHaveText(note);
    await page.click('#open-adjust');
    await page.fill('#amount', '5000');
    await page.fill('#reason', '週末活動獎勵');
    await page.click('#adjust-submit');
    await expect(page.locator('#result-title')).toContainText('已送出申請');
    await expect(page.locator('#adjust-submit')).toHaveText('換成老周去核准');
    await page.click('#adjust-submit');
    await expect(page.locator('#me-name')).toHaveText('老周');
    const c = page.locator('#req-list .req').first();
    await expect(c.locator('[data-f="by"]')).toHaveText('Mia');
    await c.locator('[data-act="ask-approve"]').click();
    await c.locator('[data-act="confirm"]').click();
    await expect(page.locator('#req-msg')).toContainText('已核准');
    const p = await gm.call('GET', 'players/demo-ledger/' + PLAYER, await token(page));
    expect(p.status).toBe(200);
    expect(p.data['balance']).toBe(5000);
  });
});
