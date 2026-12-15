// E5 抽屜的焦點與版面；E6 金額與原因的檢查、上限、預覽與門檻說明。
import { expect, findPlayer, LIMIT, openAs, settled, SIZES, test } from './gm';

const PLAYER = 'p-drawer';

test.describe('焦點', () => {
  // 抽屜是瀏覽器原生的強制回應對話框：最後一個欄位之後焦點交給瀏覽器本身（頁面上看到的是 body），再按一次回到抽屜。
  // 要擋的是焦點落到抽屜外的頁面元件（導覽、查詢欄）。
  test('打開時焦點在金額、Tab 不會落到抽屜外、Esc 關掉後回到「調整積分」', async ({ page, gm }) => {
    await openAs(page, gm, 'ops');
    await findPlayer(page, PLAYER);
    await page.click('#open-adjust');
    await expect(page.locator('#drawer')).toBeVisible();
    await expect(page.locator('#amount')).toBeFocused();
    const where: string[] = [];
    for (let i = 0; i < 12; i++) {
      await page.keyboard.press(i < 8 ? 'Tab' : 'Shift+Tab');
      where.push(
        await page.evaluate(() => {
          const a = document.activeElement;
          return !a || a === document.body
            ? 'browser'
            : a.closest('#drawer')
              ? 'drawer'
              : 'outside:' + (a.id || a.tagName);
        }),
      );
    }
    expect(
      where.filter((w) => w.startsWith('outside')),
      where.join(' '),
    ).toEqual([]);
    // 繞一圈回到抽屜：交給瀏覽器之後的下一步又在抽屜裡
    const back = where.findIndex((w, i) => w === 'browser' && where[i + 1] === 'drawer');
    expect(back, where.join(' ')).toBeGreaterThanOrEqual(0);
    await page.keyboard.press('Escape');
    await expect(page.locator('#drawer')).toBeHidden();
    await expect(page.locator('#open-adjust')).toBeFocused();
  });
});

test.describe('版面', () => {
  for (const size of SIZES) {
    test(`${size.name}：送出鈕不用捲就在畫面內，取消在它左邊`, async ({ page, gm }) => {
      await page.setViewportSize({ width: size.width, height: size.height });
      await openAs(page, gm, 'ops');
      await findPlayer(page, PLAYER);
      await page.click('#open-adjust');
      await page.fill('#amount', '2,000');
      await page.fill('#reason', '連線中斷補償');
      await settled(page);
      const submit = await page.locator('#adjust-submit').boundingBox();
      const cancel = await page.locator('#adjust-cancel').boundingBox();
      expect(submit).not.toBeNull();
      expect(cancel).not.toBeNull();
      const s = submit!;
      expect(s.y).toBeGreaterThanOrEqual(0);
      expect(s.y + s.height).toBeLessThanOrEqual(size.height);
      expect(s.x + s.width).toBeLessThanOrEqual(size.width);
      expect(cancel!.x + cancel!.width).toBeLessThanOrEqual(s.x);
    });

    // 介面審查擋交付的那一項（D8）：示範身分送出申請後，結果框整個在畫面內、在按鈕正上方（橫放 844×390 也是），
    // 右下的主按鈕換成「換成老周去核准」，「關閉」在它左邊
    test(`${size.name}：示範身分送出申請後，結果框在按鈕上方，換人的主按鈕在右下`, async ({
      page,
      gm,
    }) => {
      await page.setViewportSize({ width: size.width, height: size.height });
      await page.goto(gm.url + '/gm/');
      await page.locator('#personas .persona').filter({ hasText: 'Mia' }).click();
      await findPlayer(page, PLAYER);
      await page.click('#open-adjust');
      await page.fill('#amount', '2,000');
      await page.fill('#reason', '連線中斷補償');
      await page.click('#adjust-submit');
      await expect(page.locator('#result-title')).toContainText('已送出申請');
      await expect(page.locator('#adjust-submit')).toHaveText('換成老周去核准');
      await settled(page);
      const result = (await page.locator('#adjust-result').boundingBox())!;
      const submit = (await page.locator('#adjust-submit').boundingBox())!;
      const close = (await page.locator('#adjust-cancel').boundingBox())!;
      expect(result.y, '結果框的上緣在畫面內').toBeGreaterThanOrEqual(0);
      expect(result.y + result.height, '結果框在按鈕上方').toBeLessThanOrEqual(submit.y);
      expect(submit.y + submit.height).toBeLessThanOrEqual(size.height);
      expect(submit.x + submit.width).toBeLessThanOrEqual(size.width);
      expect(close.x + close.width, '關閉在主按鈕左邊').toBeLessThanOrEqual(submit.x);
      await expect(page.locator('#adjust-cancel')).toHaveText('關閉');
    });
  }
});

test.describe('金額', () => {
  const hint = '#amount-hint';

  test('收下千分位、全形逗號與全形數字；預覽與按鈕跟著金額', async ({ page, gm }) => {
    await openAs(page, gm, 'ops');
    await findPlayer(page, PLAYER);
    await page.click('#open-adjust');
    for (const [typed, n] of [
      ['300', '300'],
      ['1,000', '1,000'],
      ['1，000', '1,000'],
      ['１２３', '123'],
    ] as const) {
      await page.fill('#amount', typed);
      await expect(page.locator('#amount')).toHaveAttribute('aria-invalid', 'false');
      await expect(page.locator('#preview')).toHaveText(
        `給 ${PLAYER} 補發 ${n}：餘額 0 → ${n}，送出後直接生效。只記在後台，遊戲畫面看不到。`,
      );
      await expect(page.locator('#adjust-submit')).toHaveText('送出調整');
    }
    await page.fill('#amount', '1001');
    await expect(page.locator('#threshold')).toContainText('超過門檻 1,000：送出後成為申請');
    await expect(page.locator('#preview')).toContainText('核准後才生效');
    await expect(page.locator('#adjust-submit')).toHaveText('送出申請');
  });

  for (const [typed, problem] of [
    ['1,00', '金額只能填正整數'],
    ['0', '金額要大於 0'],
    ['-5', '金額只能填正整數'],
    ['1.5', '金額只能填正整數'],
    [String(LIMIT + 1), '單筆最多 100,000'],
    // 超過 2^53 的整數 Number() 會失真，但一定比上限大：要擋下，不能因為失真而放行（#263 審查的建議）
    ['9007199254740993', '單筆最多 100,000'],
    ['99999999999999999999999', '單筆最多 100,000'],
  ] as const) {
    test(`擋下「${typed}」`, async ({ page, gm }) => {
      let posted = false;
      page.on('request', (r) => {
        if (r.url().endsWith('/v1/adjust')) {
          posted = true;
        }
      });
      await openAs(page, gm, 'ops');
      await findPlayer(page, PLAYER);
      await page.click('#open-adjust');
      await page.fill('#amount', typed);
      await page.fill('#reason', '測試');
      await expect(page.locator(hint)).toContainText(problem);
      await expect(page.locator('#amount')).toHaveAttribute('aria-invalid', 'true');
      await expect(page.locator('#preview')).toBeHidden();
      await page.click('#adjust-submit');
      await expect(page.locator('#amount')).toBeFocused();
      expect(posted).toBe(false);
    });
  }

  // 上限由服務給；少了任何一項（或整個沒給）時頁面不知道該擋多少，一律擋下，不放行（#263 審查的建議）
  for (const missing of [
    'limits',
    'adjust_limit',
    'adjust_threshold',
    'adjust_window_seconds',
    'request_ttl_seconds',
  ] as const) {
    test(`服務的上限少了 ${missing}：金額一律擋下`, async ({ page, gm }) => {
      let posted = false;
      page.on('request', (r) => {
        if (r.url().endsWith('/v1/adjust')) {
          posted = true;
        }
      });
      await page.route('**/v1/me', async (route) => {
        const r = await route.fetch();
        const me = (await r.json()) as { limits?: Record<string, unknown> };
        if (missing === 'limits') {
          delete me.limits;
        } else if (me.limits) {
          me.limits = Object.fromEntries(Object.entries(me.limits).filter(([k]) => k !== missing));
        }
        await route.fulfill({ response: r, json: me });
      });
      await openAs(page, gm, 'ops');
      await findPlayer(page, PLAYER);
      await page.click('#open-adjust');
      await page.fill('#amount', '1');
      await page.fill('#reason', '測試');
      await expect(page.locator(hint)).toContainText('GM 服務沒有給調整的上限');
      await expect(page.locator('#preview')).toBeHidden();
      await page.click('#adjust-submit');
      expect(posted).toBe(false);
    });
  }

  test('扣回超過餘額擋下；扣回在餘額內預覽寫出扣回後的餘額', async ({ page, gm }) => {
    const ops = await gm.login('ops');
    expect((await gm.adjust(ops, PLAYER, 500, '前置')).outcome).toBe('done');
    await openAs(page, gm, 'sup');
    await findPlayer(page, PLAYER);
    await page.click('#open-adjust');
    await page.check('input[name="dir"][value="debit"]');
    await page.fill('#amount', '501');
    await expect(page.locator(hint)).toHaveText('扣回 501 之後餘額會小於 0（目前 500）');
    await page.fill('#amount', '300');
    await expect(page.locator('#preview')).toHaveText(
      `給 ${PLAYER} 扣回 300：餘額 500 → 200，送出後直接生效。只記在後台，遊戲畫面看不到。`,
    );
  });
});

test.describe('原因', () => {
  for (const [typed, problem] of [
    ['', '請寫原因'],
    ['   ', '請寫原因'],
    ['補償\u0007', '原因裡有看不見的控制字元'],
    ['補償​', '原因裡有看不見的控制字元'],
  ] as const) {
    test(`擋下原因 ${JSON.stringify(typed)}`, async ({ page, gm }) => {
      let posted = false;
      page.on('request', (r) => {
        if (r.url().endsWith('/v1/adjust')) {
          posted = true;
        }
      });
      await openAs(page, gm, 'ops');
      await findPlayer(page, PLAYER);
      await page.click('#open-adjust');
      await page.fill('#amount', '100');
      await page.fill('#reason', typed);
      await page.click('#adjust-submit');
      await expect(page.locator('#reason-hint')).toContainText(problem);
      await expect(page.locator('#reason')).toHaveAttribute('aria-invalid', 'true');
      await expect(page.locator('#reason')).toBeFocused();
      expect(posted).toBe(false);
    });
  }
});
