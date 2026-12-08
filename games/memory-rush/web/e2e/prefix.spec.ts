// L4：掛在網址前綴 /memory-rush/ 底下打完一局（protocol.md §4「網址的基準」）。
// prefix 專案經過剝前綴代理（cmd/stripprefix，模擬 edge-caddy 的 handle_path），前綴以外一律 404：
// 頁面資產、API、WebSocket 只要有一個打回網站根目錄，這一局就打不完。
import { expect, test } from '@playwright/test';
import { Phase, autoFire, joinGame, waitPhase, waitResult } from './helpers';

test('前綴底下打完一局：資產、API、WebSocket 都留在前綴裡，驗牌六項全過', async ({
  page,
  baseURL,
}) => {
  const root = new URL(baseURL ?? '');
  expect(root.pathname, 'prefix 專案的 baseURL 要在前綴底下').toBe('/memory-rush/');
  const outside: string[] = [];
  const sockets: string[] = [];
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (u.origin === root.origin && !u.pathname.startsWith(root.pathname)) outside.push(u.pathname);
  });
  page.on('websocket', (ws) => sockets.push(ws.url()));

  await joinGame(page, 'e2e-prefix');
  await waitPhase(page, Phase.Playing);
  await autoFire(page, 300, 2);
  await waitResult(page);

  await expect(page.getByTestId('result')).toBeVisible({ timeout: 15_000 });
  await page.getByTestId('verify').click();
  const panel = page.getByTestId('verify-panel');
  for (const key of ['commit', 'market', 'spawn', 'roll', 'refurb', 'score']) {
    await expect(panel.locator(`[data-verify-item="${key}"]`)).toHaveAttribute('data-ok', 'true');
  }
  expect(await page.evaluate(() => window.__MR_TEST__?.desyncCount())).toBe(0);
  expect(await page.evaluate(() => window.__MR_TEST__?.errorCount())).toBe(0);

  expect(outside, '打到前綴以外的請求').toEqual([]);
  expect(sockets.length).toBeGreaterThan(0);
  for (const u of sockets) expect(u).toBe(`ws://${root.host}/memory-rush/v1/ws`);
});
