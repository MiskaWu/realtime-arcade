// 驗收 g-gm-takeover TO8、TO9：停用的帳號留下的半途調整，核准人在「待決申請」最上面接手完成。
import { ACCOUNTS, expect, openAs, test } from './gm';
import { sideways } from './measure';

const SIZES = [
  { width: 390, height: 844 },
  { width: 844, height: 390 },
  { width: 1280, height: 800 },
];

test('營運停用前的直接調整：核准人接手後帳記上，卡片消失，調整明細寫誰接手', async ({
  page,
  gm,
}) => {
  const ops = await gm.login('ops');
  await gm.adjust(ops, 'p-stuck', 300, '斷線補償');
  await gm.strand('ops');
  const s = await openAs(page, gm, 'apv');
  await page.click('#nav-requests');
  const box = page.locator('#stuck');
  await expect(box).toBeVisible();
  await expect(page.locator('#open-count')).toHaveText('1');
  const card = box.locator('article');
  await expect(card).toHaveCount(1);
  await expect(card).toContainText(`${ACCOUNTS.ops.name}（已停用）直接調整`);
  await expect(card).toContainText('p-stuck');
  await expect(card).toContainText('+300');
  await expect(card).toContainText('斷線補償');
  for (const size of SIZES) {
    await page.setViewportSize(size);
    expect(await sideways(page), `${String(size.width)} 寬`).toBe(false);
  }

  await card.getByRole('button', { name: '接手完成' }).click();
  await expect(card).toContainText('給 p-stuck 補發 300');
  await card.getByRole('button', { name: '取消' }).click();
  expect(await gm.balance(s, 'p-stuck')).toBe(0);
  await card.getByRole('button', { name: '接手完成' }).click();
  await card.getByRole('button', { name: '確定接手' }).click();
  await expect(page.locator('#req-msg')).toHaveText('已接手 p-stuck +300，帳已記上。');
  await expect(box).toBeHidden();
  await expect(page.locator('#open-count')).toHaveText('0');
  expect(await gm.balance(s, 'p-stuck')).toBe(300);

  await page.click('#nav-player');
  await page.fill('#player-id', 'p-stuck');
  await page.click('#search button[type="submit"]');
  await expect(page.locator('#adj-rows')).toContainText(
    `${ACCOUNTS.ops.name}，接手：${ACCOUNTS.apv.name}`,
  );
});

test('核准人停用，申請停在套用中：另一位核准人接手後變成已核准', async ({ page, gm }) => {
  const sup = await gm.login('sup');
  const req = await gm.adjust(sup, 'p-half', 5000, '活動獎勵');
  await gm.decide(await gm.login('apv'), 'approve', req.request, '已確認');
  await gm.strand('apv');
  await openAs(page, gm, 'apv2');
  await page.click('#nav-requests');
  const card = page.locator('#stuck article');
  await expect(card).toContainText(`${ACCOUNTS.apv.name}（已停用）核准，${ACCOUNTS.sup.name}提出`);
  await expect(card).toContainText('+5,000');
  await expect(page.locator('#req-list article')).toContainText('核准的人停用了');
  await card.getByRole('button', { name: '接手完成' }).click();
  await card.getByRole('button', { name: '確定接手' }).click();
  await expect(page.locator('#req-done li')).toContainText(
    `${ACCOUNTS.apv.name}，${ACCOUNTS.apv2.name}接手完成`,
  );
  await expect(page.locator('#req-list article')).toHaveCount(0);
});

// 卡住的核准只帶申請編號，給誰多少要從申請清單找。清單裡找不到時（這裡攔下清單、拿掉那一筆）不寫金額與玩家，
// 不把核准時的備註當成原因，也不寫成「扣回 0」；確認那句請人先重新整理。接手照樣完成。
test('申請清單裡找不到對應的申請：卡片不寫金額，不寫成扣回 0', async ({ page, gm }) => {
  const sup = await gm.login('sup');
  const req = await gm.adjust(sup, 'p-half', 5000, '活動獎勵');
  await gm.decide(await gm.login('apv'), 'approve', req.request, '已確認');
  await gm.strand('apv');
  await page.route('**/v1/requests', async (route) => {
    const r = await route.fetch();
    const body = (await r.json()) as { requests?: { id: string }[] };
    await route.fulfill({
      response: r,
      json: { ...body, requests: (body.requests ?? []).filter((q) => q.id !== req.request) },
    });
  });
  await openAs(page, gm, 'apv2');
  const short = req.request.slice(req.request.lastIndexOf(':') + 1).slice(0, 8); // 畫面上的申請編號只寫前 8 碼
  await page.click('#nav-requests');
  const card = page.locator('#stuck article');
  await expect(card.locator('[data-f="who"]')).toHaveText(`${ACCOUNTS.apv.name}（已停用）核准`);
  await expect(card.locator('[data-f="amount"]')).toBeHidden();
  await expect(card.locator('[data-f="player"]')).toBeHidden();
  await expect(card).not.toContainText('已確認');
  await card.getByRole('button', { name: '接手完成' }).click();
  await expect(card.locator('[data-f="confirm-text"]')).toHaveText(
    `照${ACCOUNTS.apv.name}的決定完成申請 ${short}。這筆申請的內容沒有載入，確定之前先按「重新整理」看清楚給誰多少。稽核紀錄會寫是你接手的，完成後不能撤回。`,
  );
  await card.getByRole('button', { name: '確定接手' }).click();
  await expect(page.locator('#req-msg')).toHaveText(`已接手申請 ${short}，帳已記上。`);
});

test('沒有卡住的、或不能接手的角色：看不到這一塊', async ({ page, gm }) => {
  await openAs(page, gm, 'apv');
  await page.click('#nav-requests');
  await expect(page.locator('#req-empty')).toBeVisible();
  await expect(page.locator('#stuck')).toBeHidden();
  const ops = await gm.login('ops');
  await gm.adjust(ops, 'p-stuck', 300, '斷線補償');
  await gm.strand('ops');
  await openAs(page, gm, 'sup');
  await page.click('#nav-requests');
  await expect(page.locator('#req-empty')).toBeVisible();
  await expect(page.locator('#stuck')).toBeHidden();
});
