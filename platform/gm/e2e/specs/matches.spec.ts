// 工作台的局紀錄畫面（驗收 g-gm-match-screen）。回應怎麼來見 matches.ts。
import { expect, findPlayer, openAs, test } from './gm';
import {
  connectRush,
  day,
  fakeRush,
  fromSamples,
  lookUp,
  MATCHES,
  PLAYER,
  sample,
  type Reply,
} from './matches';

const DEMO_BLOCKED =
  '示範身分不能查局紀錄：這裡查的是真人的遊玩紀錄，示範身分人人都能用，所以不開放。要用管理者發給你的客服或營運帳號登入。';

test.describe('誰看得到（MS1、MS2）', () => {
  test('手機直拿：四項導覽都在畫面內', async ({ page, gm }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await openAs(page, gm, 'ops');
    for (const v of ['player', 'matches', 'requests', 'audit']) {
      await expect(page.locator(`#nav-${v}`)).toBeInViewport({ ratio: 1 });
    }
  });

  for (const stage of ['next', 'prod'] as const) {
    test.describe(stage, () => {
      test.use({ stage });
      test(`${stage}：示範身分原地說明為什麼查不到，沒有表單、不送查詢`, async ({ page, gm }) => {
        const asked: string[] = [];
        page.on('request', (r) => {
          if (/\/v1\/match(es)?$/.test(r.url())) {
            asked.push(r.url());
          }
        });
        if (stage === 'next') {
          await connectRush(page);
        }
        await page.goto(gm.url + '/gm/');
        for (const name of ['阿哲', 'Mia']) {
          await page.locator('#personas .persona').filter({ hasText: name }).click();
          await page.click('#nav-matches');
          await expect(page.locator('#match-blocked')).toHaveText(DEMO_BLOCKED);
          await expect(page.locator('#match-search')).toBeHidden();
          await page.click('#signout');
        }
        await page.locator('#personas .persona').filter({ hasText: '老周' }).click();
        await expect(page.locator('#nav-matches')).toBeHidden();
        expect(asked).toEqual([]);
      });
    });
  }

  test('正式帳號在沒接上遊戲的環境：說明沒有接上', async ({ page, gm }) => {
    await openAs(page, gm, 'sup');
    await page.click('#nav-matches');
    await expect(page.locator('#match-blocked')).toHaveText(
      '這個環境沒有接上搶記憶體，查不到局紀錄。',
    );
    await expect(page.locator('#match-search')).toBeHidden();
  });
});

test.describe('表單（MS3）', () => {
  test('預設最近 7 天；改一天，另一天跟著移動，範圍不超過 7 天', async ({ page, gm }) => {
    await fakeRush(page);
    await openAs(page, gm, 'sup');
    await page.click('#nav-matches');
    const from = page.locator('#m-from');
    const to = page.locator('#m-to');
    await expect(from).toHaveValue(day(6));
    await expect(to).toHaveValue(day(0));
    await expect(from).toHaveAttribute('min', day(90));
    await expect(to).toHaveAttribute('max', day(0));
    await from.fill(day(30));
    await expect(to).toHaveValue(day(24));
    await to.fill(day(26));
    await expect(from).toHaveValue(day(30));
    await to.fill(day(10));
    await expect(from).toHaveValue(day(16));
    await to.fill(day(89));
    await expect(from).toHaveValue(day(90));
    await from.fill(day(2));
    await expect(to).toHaveValue(day(0));
    await expect(page.locator('#m-range-hint')).toContainText('共 3 天');
  });

  test('識別碼、日期、原因不對：問題寫在那一欄下面，不送出', async ({ page, gm }) => {
    const asked = await fakeRush(page);
    await openAs(page, gm, 'sup');
    await page.click('#nav-matches');
    const go = page.locator('#match-go');
    await go.click();
    await expect(page.locator('#m-player-hint')).toContainText('識別碼是 1 到 128 個英數字');
    await expect(page.locator('#m-player')).toBeFocused();
    await expect(page.locator('#m-reason-hint')).toHaveText('請寫原因');
    await page.fill('#m-player', PLAYER);
    await go.click();
    await expect(page.locator('#m-reason')).toBeFocused();
    await page.fill('#m-reason', '客訴 1024');
    await page.fill('#m-from', '');
    await go.click();
    await expect(page.locator('#m-range-hint')).toHaveText('起日和訖日都要選');
    await expect(page.locator('#m-from')).toBeFocused();
    await page.fill('#m-from', day(91));
    await go.click();
    await expect(page.locator('#m-range-hint')).toContainText('只查得到最近 90 天');
    await page.fill('#m-from', day(1));
    await page.fill('#m-to', day(-1));
    await go.click();
    await expect(page.locator('#m-range-hint')).toHaveText('訖日不能晚於今天');
    expect(asked).toEqual([]);
    await page.fill('#m-to', day(0));
    await go.click();
    await expect(page.locator('#match-rows tr')).toHaveCount(2);
    expect(asked).toEqual([
      {
        kind: 'matches',
        body: {
          game: 'memory-rush',
          player: PLAYER,
          reason: '客訴 1024',
          from: day(1),
          to: day(0),
        },
      },
    ]);
  });

  for (const missing of ['lookup_range_days', 'lookup_age_days', 'lookups_per_hour'] as const) {
    test(`服務的上限少了 ${missing}：不給查並寫明（MS8）`, async ({ page, gm }) => {
      await fakeRush(page);
      await page.route('**/v1/me', async (route) => {
        const r = await route.fetch();
        const me = (await r.json()) as { limits: Record<string, unknown> };
        me.limits = Object.fromEntries(Object.entries(me.limits).filter(([k]) => k !== missing));
        await route.fulfill({ response: r, json: me });
      });
      await openAs(page, gm, 'sup');
      await page.click('#nav-matches');
      await expect(page.locator('#match-blocked')).toContainText('GM 服務沒有給查詢的上限');
      await expect(page.locator('#match-search')).toBeHidden();
    });
  }
});

test.describe('清單與明細（MS4、MS5、MS7）', () => {
  test('清單：欄位、再查更舊的局接在下面', async ({ page, gm }) => {
    const asked = await fakeRush(page);
    await openAs(page, gm, 'sup');
    await lookUp(page);
    const rows = page.locator('#match-rows tr');
    await expect(rows).toHaveCount(2);
    await expect(page.locator('#match-count')).toContainText('還有更舊的');
    const first = rows.first();
    for (const [f, text] of [
      ['at', '12/16 11:12'],
      ['net', '+325'],
      ['wagered', '2,400'],
      ['paid', '2,725'],
      ['chips', '1,325'],
      ['score', '1,840'],
    ] as const) {
      await expect(first.locator(`[data-f="${f}"]`)).toHaveText(text);
    }
    await expect(first.locator('[data-f="match"]')).toHaveAttribute('title', MATCHES[0]);
    await expect(rows.nth(1).locator('[data-f="net"]')).toHaveText('−1,000');
    await expect(rows.nth(1).locator('[data-f="net"]')).toHaveClass(/neg/);
    // 欄位改了也照原本那一次查：下一頁不能混到別的玩家
    await page.fill('#m-player', 'someone-else');
    await page.click('#match-more');
    await expect(rows).toHaveCount(3);
    await expect(page.locator('#match-more')).toBeHidden();
    await expect(page.locator('#match-count')).toContainText('共 3 局');
    expect(asked[1]).toEqual({
      kind: 'matches',
      body: { ...asked[0]?.body, before: sample('清單：一頁').json['next'] },
    });
  });

  test('明細：結算與退款依序號排成一張表；回到清單不重查、焦點回到那一列', async ({ page, gm }) => {
    const asked = await fakeRush(page);
    await openAs(page, gm, 'sup');
    await lookUp(page, '客訴 7');
    const open = page.locator('#match-rows tr').first().locator('button');
    await open.click();
    await expect(page.locator('#match-detail-title')).toBeFocused();
    await expect(page.locator('#match-list')).toBeHidden();
    await expect(page.locator('#match-search')).toBeHidden();
    const shots = page.locator('#shot-rows tr');
    await expect(shots).toHaveCount(3);
    const text = async (i: number): Promise<string[]> =>
      (await shots.nth(i).locator('td').allTextContents()).map((s) => s.trim());
    expect(await text(0)).toEqual(['0', '11:11:15.3', '記憶卡', '100', '0']);
    expect(await text(1)).toEqual(['1', '11:11:15.5', '顯示卡 Boss', '200', '450']);
    expect(await text(2)).toEqual(['2', '11:11:15.7', '退款', '100', '退回 100']);
    await expect(page.locator('#shot-note')).toHaveText(
      '結算 2 筆；退款 1 筆共 100，退款的押注不算進押注總額。',
    );
    await expect(page.locator('#match-facts')).toContainText(MATCHES[0]);
    await expect(page.locator('#match-facts')).toContainText('v1.4.0');
    expect(asked[1]).toEqual({
      kind: 'match',
      body: { game: 'memory-rush', player: PLAYER, reason: '客訴 7', match: MATCHES[0] },
    });
    await page.locator('#match-back').click();
    await expect(page.locator('#match-rows tr')).toHaveCount(2);
    await expect(open).toBeFocused();
    expect(asked).toHaveLength(2);
  });

  test('沒有逐筆紀錄：分得出整局沒開火與只留下總額', async ({ page, gm }) => {
    await fakeRush(page, (q) => {
      const r = fromSamples(q);
      if (q.kind === 'match' && q.body['match'] === MATCHES[0]) {
        r.json['settlements'] = [];
        r.json['refunds'] = [];
      }
      return r;
    });
    await openAs(page, gm, 'sup');
    await lookUp(page);
    const rows = page.locator('#match-rows tr');
    await rows.nth(1).locator('button').click();
    await expect(page.locator('#shot-empty')).toHaveText('這位玩家整局沒有任何一筆結算或退款。');
    await page.locator('#match-back').click();
    await rows.first().locator('button').click();
    await expect(page.locator('#shot-empty')).toHaveText(
      '這一局只留下總額，沒有逐筆紀錄，對不了每一發。',
    );
  });

  test('一局都沒有：說明可能的原因', async ({ page, gm }) => {
    await fakeRush(page, () => sample('清單：沒給日期'));
    await openAs(page, gm, 'sup');
    await lookUp(page);
    await expect(page.locator('#match-empty')).toHaveText(
      '這段期間查不到局。請確認識別碼與日期；還在進行的局要等結束才查得到。',
    );
    await expect(page.locator('#match-wrap')).toBeHidden();
    await expect(page.locator('#match-more')).toBeHidden();
  });

  test('遊戲給的字串照字面顯示；清單沒有的目標代號照原樣', async ({ page, gm }) => {
    const bad = '<img/src=x/onerror=alert(1)>';
    await fakeRush(page, (q) => {
      const r = fromSamples(q);
      if (q.kind === 'match') {
        r.json['settlements'] = [
          { seq: 0, at_ms: 1, bet: 1, payout: 0, target: 'new-kind', build: bad },
          { seq: 1, at_ms: 1, bet: 1, payout: 0, target: bad, build: bad },
          { seq: 2, at_ms: 1, bet: 1, payout: 0, target: 'constructor', build: bad },
        ];
      }
      return r;
    });
    await openAs(page, gm, 'sup');
    await lookUp(page);
    await page.locator('#match-rows tr').first().locator('button').click();
    const target = (i: number) => page.locator('#shot-rows tr').nth(i).locator('[data-f="target"]');
    await expect(target(0)).toHaveText('new-kind');
    await expect(target(1)).toHaveText(bad);
    await expect(target(2)).toHaveText('constructor');
    await expect(page.locator('#match-facts')).toContainText(bad);
    await expect(page.locator('#view-matches img')).toHaveCount(0);
  });
});

test.describe('查不到（MS6）', () => {
  const CASES: readonly { name: string; reply: Reply; text: string }[] = [
    {
      name: '遊戲忙',
      reply: { status: 503, json: { code: 'busy' } },
      text: '遊戲那邊查詢的人太多',
    },
    {
      name: '額度用完',
      reply: { status: 429, json: { code: 'rate_limited' } },
      text: '每個帳號每小時最多查 60 次',
    },
    {
      name: '稽核紀錄滿了',
      reply: { status: 503, json: { code: 'store_full' } },
      text: '稽核紀錄滿了',
    },
    {
      name: '遊戲沒回應',
      reply: { status: 503, json: { code: 'unavailable' } },
      text: '遊戲沒有回應',
    },
  ];
  for (const c of CASES) {
    test(`清單：${c.name}`, async ({ page, gm }) => {
      await fakeRush(page, () => c.reply);
      await openAs(page, gm, 'sup');
      await lookUp(page);
      await expect(page.locator('#match-msg')).toContainText(c.text);
      await expect(page.locator('#match-list')).toBeHidden();
      await expect(page.locator('#match-go')).toBeEnabled();
    });
  }

  test('明細與下一頁失敗：原因寫在按鈕旁邊，清單還在，可以再按', async ({ page, gm }) => {
    let down = true;
    await fakeRush(page, (q) =>
      q.body['before'] && down ? { status: 503, json: { code: 'busy' } } : fromSamples(q),
    );
    await openAs(page, gm, 'sup');
    await lookUp(page);
    const rows = page.locator('#match-rows tr');
    await page.click('#match-more');
    await expect(page.locator('#match-more-msg')).toContainText('遊戲那邊查詢的人太多');
    await expect(rows).toHaveCount(2);
    down = false;
    await page.click('#match-more');
    await expect(rows).toHaveCount(3);
    await expect(page.locator('#match-more-msg')).toBeHidden();
    await rows.nth(2).locator('button').click();
    await expect(rows.nth(2).locator('[data-f="err"]')).toHaveText(
      '查不到這一局：這位玩家沒有坐這一局，或它已經超過 90 天。',
    );
    await expect(page.locator('#match-detail')).toBeHidden();
    await expect(rows).toHaveCount(3);
  });

  test('連不上服務：寫明連不上', async ({ page, gm }) => {
    await connectRush(page);
    await page.route('**/v1/matches', (r) => r.abort());
    await openAs(page, gm, 'sup');
    await lookUp(page);
    await expect(page.locator('#match-msg')).toContainText('連不上 GM 服務');
  });
});

test.describe('從玩家查詢過來、離開時清掉（MS9、MS10）', () => {
  test('玩家卡片的「查這位玩家的局紀錄」帶著識別碼過去，焦點在原因', async ({ page, gm }) => {
    await fakeRush(page);
    await openAs(page, gm, 'sup');
    await page.selectOption('#game', 'memory-rush');
    await findPlayer(page, PLAYER);
    await page.click('#to-matches');
    await expect(page.locator('#view-matches')).toBeVisible();
    await expect(page.locator('#m-player')).toHaveValue(PLAYER);
    await expect(page.locator('#m-reason')).toBeFocused();
    await page.click('#nav-player');
    await page.selectOption('#game', 'baccarat');
    await findPlayer(page, 'p-1');
    await expect(page.locator('#to-matches')).toBeHidden();
  });

  test('沒接上、或角色不能查：玩家卡片沒有那顆按鈕', async ({ page, gm }) => {
    await openAs(page, gm, 'sup');
    await page.selectOption('#game', 'memory-rush');
    await findPlayer(page, PLAYER);
    await expect(page.locator('#to-matches')).toBeHidden();
    await page.click('#signout');
    await connectRush(page);
    await openAs(page, gm, 'view');
    await page.selectOption('#game', 'memory-rush');
    await findPlayer(page, PLAYER);
    await expect(page.locator('#to-matches')).toBeHidden();
  });

  test('登出：查到的局、識別碼與原因都清掉', async ({ page, gm }) => {
    await fakeRush(page);
    await openAs(page, gm, 'sup');
    await lookUp(page);
    await page.locator('#match-rows tr').first().locator('button').click();
    await expect(page.locator('#shot-rows tr')).toHaveCount(3);
    await page.click('#signout');
    await expect(page.locator('#match-rows tr')).toHaveCount(0);
    await expect(page.locator('#shot-rows tr')).toHaveCount(0);
    await expect(page.locator('#m-player')).toHaveValue('');
    await expect(page.locator('#m-reason')).toHaveValue('');
    expect(await page.locator('#view-matches').textContent()).not.toContain(MATCHES[0]);
  });

  test('登出之後才回來的查詢結果丟掉', async ({ page, gm }) => {
    let release = (): void => undefined;
    const hold = new Promise<void>((r) => {
      release = r;
    });
    await fakeRush(page, async (q) => {
      await hold;
      return fromSamples(q);
    });
    await openAs(page, gm, 'sup');
    await lookUp(page);
    await expect(page.locator('#match-go')).toBeDisabled();
    await page.click('#signout');
    const late = page.waitForResponse('**/v1/matches');
    release();
    await (await late).finished();
    await page.evaluate(() => new Promise((r) => setTimeout(r, 50)));
    await expect(page.locator('#match-rows tr')).toHaveCount(0);
    await expect(page.locator('#match-go')).toBeEnabled();
  });

  test('查詢途中登入失效：回到登入頁並說明，畫面清掉', async ({ page, gm }) => {
    await fakeRush(page);
    const s = await openAs(page, gm, 'sup');
    await lookUp(page);
    await expect(page.locator('#match-rows tr')).toHaveCount(2);
    expect((await gm.call('DELETE', 'session', s.token)).status).toBe(204);
    await page.locator('#match-rows tr').first().locator('button').click();
    await expect(page.locator('#signin-msg')).toContainText('登入已過期');
    await expect(page.locator('#match-rows tr')).toHaveCount(0);
  });
});
