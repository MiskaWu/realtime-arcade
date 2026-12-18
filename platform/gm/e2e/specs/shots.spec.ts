// E11 README 與驗收條件 O10 的截圖（make gm-shots；不屬於 L4）：寫進 platform/gm/screens/。
// 示範身分入口（登入頁、Mia 送出申請、換成老周核准；照正式站截，面試官看到的是它）、登入表單（問題標在欄位下方）、
// 玩家查詢、抽屜（填好會成為申請的一筆）、待決申請（核准角色展開第一筆的確認）、卡住的調整（核准人展開接手的確認）、查帳結案（遊戲換了位子，選了結果、寫了備註）、登入紀錄已滿的頁首、稽核紀錄、沒有積分的遊戲（搶記憶體）、局紀錄（清單、明細、示範身分的說明）、預備站全部接上後的示範帳本、分成兩份之後只正式與只示範的登入頁，各三種尺寸。
import type { Page } from '@playwright/test';
import { fileURLToPath } from 'node:url';
import { expect, findPlayer, openAs, openForm, settled, SIZES, test } from './gm';
import { busyDay, fakeRush, lookUp } from './matches';
import { seedDemo } from './measure';

const out = fileURLToPath(new URL('../../screens/', import.meta.url));

for (const size of SIZES) {
  test.describe(size.name, () => {
    const phone = size.width < 720;
    test.use({
      viewport: { width: size.width, height: size.height },
      isMobile: phone,
      hasTouch: phone,
    });

    const shot = async (page: Page, name: string, fullPage: boolean): Promise<void> => {
      await settled(page);
      await page.evaluate(() => {
        window.scrollTo(0, 0);
      });
      await page.screenshot({ path: `${out}${name}-${size.name}.png`, fullPage });
    };

    test.describe('正式站', () => {
      test.use({ stage: 'prod' });

      // 示範身分入口（驗收 g-gm-demo-entry D7–D9）：登入頁、Mia 送出申請（主按鈕是「換成老周去核准」）、按它換成老周核准
      test('示範身分入口', async ({ page, gm }) => {
        await page.goto(gm.url + '/gm/');
        await expect(page.locator('#personas .persona')).toHaveCount(4);
        await expect(page.locator('#env')).toHaveText('示範站：資料是示範用，不會動到玩家帳');
        await shot(page, 'gm-demo-signin', true);
        await page.locator('#personas .persona').filter({ hasText: 'Mia' }).click();
        await findPlayer(page, 'p-1024');
        await page.click('#open-adjust');
        await page.fill('#amount', '5000');
        await page.fill('#reason', '週末活動獎勵');
        await page.click('#adjust-submit');
        await expect(page.locator('#result-title')).toContainText('已送出申請');
        await expect(page.locator('#adjust-submit')).toHaveText('換成老周去核准');
        await shot(page, 'gm-demo-request', false);
        await page.click('#adjust-submit');
        await expect(page.locator('#me-name')).toHaveText('老周');
        await page.locator('#req-list .req').first().locator('[data-act="ask-approve"]').click();
        await page
          .locator('#req-list .req')
          .first()
          .locator('[data-f="note-input"]')
          .fill('活動名單對過');
        await shot(page, 'gm-demo-approve', true);
      });
    });

    test('正式帳號', async ({ page, gm }) => {
      await page.goto(gm.url + '/gm/');
      await openForm(page);
      await page.fill('#account', 'Ops Ming');
      await page.click('#signin button[type="submit"]');
      await expect(page.locator('#account')).toHaveAttribute('aria-invalid', 'true');
      await shot(page, 'gm-console-signin', true);

      await seedDemo(gm);
      await openAs(page, gm, 'ops');
      await findPlayer(page, 'p-7f3a2c');
      await shot(page, 'gm-ops-player', true);
      await page.click('#open-adjust');
      await page.fill('#amount', '2，000');
      await page.fill('#reason', '連線中斷補償');
      await shot(page, 'gm-ops-drawer', false);
      await page.keyboard.press('Escape');

      await page.click('#signout');
      await openAs(page, gm, 'apv');
      await page.click('#nav-requests');
      await page.locator('#req-list .req').first().locator('[data-act="ask-approve"]').click();
      await expect(
        page.locator('#req-list .req').first().locator('[data-f="confirm-text"]'),
      ).toContainText('核准後');
      await shot(page, 'gm-ops-requests', true);
      await page.click('#nav-audit');
      await expect(page.locator('#audit-rows tr').first()).toBeVisible();
      await shot(page, 'gm-ops-audit', !phone);
    });

    // 卡住的調整（驗收 g-gm-takeover TO8、TO9）：營運停用前留下的直接調整，核准人展開「接手完成」的確認。
    test('卡住的調整', async ({ page, gm }) => {
      const ops = await gm.login('ops');
      await gm.adjust(ops, 'p-7f3a2c', 300, '連線中斷補償');
      await gm.strand('ops');
      await openAs(page, gm, 'apv');
      await page.click('#nav-requests');
      const card = page.locator('#stuck article');
      await card.getByRole('button', { name: '接手完成' }).click();
      await expect(card.getByRole('button', { name: '確定接手' })).toBeVisible();
      await shot(page, 'gm-takeover', true);
    });

    // 查帳結案（驗收 g-gm-closeout CO6）：遊戲換了位子，核准人選了查到的結果、寫了備註，正要結案。本機的帳本不換位子，攔下清單標上。
    test('查帳結案', async ({ page, gm }) => {
      const ops = await gm.login('ops');
      await gm.adjust(ops, 'p-7f3a2c', 300, '連線中斷補償');
      await page.route('**/v1/audit/dangling', async (route) => {
        const r = await route.fetch();
        const body = (await r.json()) as { records?: Record<string, unknown>[] };
        const records = (body.records ?? []).map((x) => ({ ...x, moved: true }));
        await route.fulfill({ response: r, json: { records } });
      });
      await gm.strand('ops');
      await openAs(page, gm, 'apv');
      await page.click('#nav-requests');
      const card = page.locator('#stuck article');
      await card.getByRole('button', { name: '查帳結案' }).click();
      const form = card.locator('[data-f="closeout"]');
      await form.getByLabel('沒有', { exact: true }).check();
      await form
        .getByLabel('查了哪裡、哪張工單')
        .fill('查了百家樂的帳，沒有這個交易鍵；工單 OPS-1182');
      await shot(page, 'gm-closeout', true);
    });

    // 登入紀錄已滿（驗收 g-gm-signin-audit SA7、SA8）：頁首寫上次登入不準。旗標由伺服器判斷，這裡攔下 /v1/me 加上去。
    test('登入紀錄已滿的頁首', async ({ page, gm }) => {
      await page.route('**/v1/me', async (route) => {
        const r = await route.fetch();
        const me = (await r.json()) as Record<string, unknown>;
        await route.fulfill({ response: r, json: { ...me, sign_ins_full: true } });
      });
      await openAs(page, gm, 'apv');
      await expect(page.locator('#me-last')).toHaveText('登入紀錄已滿，上次登入不準');
      await shot(page, 'gm-signins-full', false);
    });

    // 沒有積分的遊戲（驗收 g-mr-gm-lookup ML3）：沒有調整按鈕與抽屜，原地顯示說明。
    test('沒有積分的遊戲', async ({ page, gm }) => {
      await openAs(page, gm, 'sup');
      await page.selectOption('#game', 'memory-rush');
      await findPlayer(page, '0c5b2f9e-7d1a-4e3b-9f2c-5a6b7c8d9e0f');
      await expect(page.locator('#open-adjust')).toHaveCount(0);
      await shot(page, 'gm-no-points', true);
    });

    // 局紀錄（驗收 g-gm-match-screen MS12）：查到的局、一局的明細、示範身分看到的說明與範例（清單、明細）。
    test('局紀錄', async ({ page, gm }) => {
      await fakeRush(page, busyDay);
      await openAs(page, gm, 'sup');
      await lookUp(page);
      await expect(page.locator('#match-rows tr')).toHaveCount(6);
      await shot(page, 'gm-match-list', true);
      await page.locator('#match-rows tr').first().locator('button').click();
      await expect(page.locator('#shot-rows tr')).toHaveCount(14);
      await shot(page, 'gm-match-detail', true);
      await page.click('#signout');
      await page.locator('#personas .persona').filter({ hasText: '阿哲' }).click();
      await page.click('#nav-matches');
      await expect(page.locator('#match-rows tr')).toHaveCount(3);
      await shot(page, 'gm-match-demo', true);
      await page.locator('#match-rows tr').first().locator('button').click();
      await expect(page.locator('#shot-rows tr')).toHaveCount(14);
      await shot(page, 'gm-match-demo-detail', true);
    });

    // 預備站全部接上之後（驗收 g-gm-demo-entry D12）：示範身分只剩示範帳本，選單與玩家卡片寫明示範。
    test('示範帳本', async ({ page, gm }) => {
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
      await page.goto(gm.url + '/gm/');
      await page.locator('#personas .persona').filter({ hasText: 'Mia' }).click();
      await expect(page.locator('#game')).toHaveValue('demo-ledger');
      await findPlayer(page, 'p-1024');
      await shot(page, 'gm-demo-ledger', true);
    });

    // 分成兩份之後的登入頁（驗收 g-gm-split-modes SM8）：只正式的最上面一顆帶到示範那一份、帳號＋金鑰直接展開；只示範的只有示範人物。
    test.describe('只正式', () => {
      test.use({ mode: 'official' });
      test('登入頁', async ({ page, gm }) => {
        await page.goto(gm.url + '/gm/');
        await expect(page.locator('#demo-link')).toBeVisible();
        await expect(page.locator('#account')).toBeVisible();
        await shot(page, 'gm-mode-official', true);
      });
    });
    test.describe('只示範', () => {
      test.use({ mode: 'demo', stage: 'prod' });
      test('登入頁', async ({ page, gm }) => {
        await page.goto(gm.url + '/gm/');
        await expect(page.locator('#personas .persona')).toHaveCount(4);
        await shot(page, 'gm-mode-demo', true);
      });
    });
  });
}
