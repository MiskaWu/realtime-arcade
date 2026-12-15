// L4 共用：開牌桌、等階段、押一注、打開驗算面板。
import { fromBinary, toBinary } from '@bufbuild/protobuf';
import { expect } from '@playwright/test';
import type { Page } from '@playwright/test';
import { ServerMessageSchema } from '../src/gen/baccarat/v1/realtime_pb';

// tsconfig 沒有 Node 型別，只宣告用到的：Playwright 送二進位的框要 Node 的 Buffer，Uint8Array 會被當成字串送出。
declare const Buffer: { from(bytes: Uint8Array): Uint8Array };

type Phase = 'open' | 'closing' | 'dealing' | 'result' | 'paused';

/** 等牌桌進到某個階段（舞台的 data-phase）。 */
export async function waitPhase(page: Page, phase: Phase, timeout = 40_000): Promise<void> {
  await expect(page.locator('.stage')).toHaveAttribute('data-phase', phase, { timeout });
}

/** 開牌桌，等到一局剛開始收注：從頭看完一局，承諾才算「押注前」拿到的，押注也來得及。 */
export async function joinAtRoundStart(page: Page): Promise<void> {
  await page.goto('./');
  await expect(page.locator('.stage')).toHaveAttribute(
    'data-phase',
    /open|closing|dealing|result/,
    {
      timeout: 20_000,
    },
  );
  await expect(page.locator('.stage')).not.toHaveAttribute('data-phase', 'open', {
    timeout: 30_000,
  });
  await waitPhase(page, 'open');
}

/** 押莊 100 並確認。 */
export async function betBanker(page: Page): Promise<void> {
  await page.locator('[data-chip="100"]').click();
  await page.locator('button[data-area=B]').click();
  await page.locator('[data-act=main]').click();
  await expect(page.locator('[data-my=B]')).toContainText('100');
}

/** 在瀏覽器和伺服器之間改發牌訊息的開關：arm 之後的第一則發牌訊息被換掉一張，swapped 說換了沒。 */
export interface CardSwap {
  readonly arm: () => void;
  readonly swapped: () => boolean;
}

/**
 * 模擬伺服器送出和種子不符的牌：arm 之後的第一則發牌訊息，莊的第 2 張（翻牌順序閒、莊、閒、莊）換成下一張牌。
 * 要在開頁之前呼叫（攔的是之後建立的連線）；進桌後等一局開始再 arm，換到的才是從頭看完的那一局。
 */
export async function swapBankerSecond(page: Page): Promise<CardSwap> {
  let armed = false;
  let swapped = false;
  await page.routeWebSocket(/\/v1\/ws$/, (ws) => {
    const server = ws.connectToServer();
    ws.onMessage((m) => {
      server.send(m);
    });
    server.onMessage((m) => {
      if (!armed || swapped || typeof m === 'string') {
        ws.send(m);
        return;
      }
      // 不是字串就是 Node 的 Buffer（tsconfig 沒有它的型別）。
      const msg = fromBinary(ServerMessageSchema, new Uint8Array(m as ArrayLike<number>));
      const card = msg.payload.case === 'dealt' ? msg.payload.value.cards[3] : undefined;
      if (card === undefined) {
        ws.send(m);
        return;
      }
      card.card = (card.card + 1) % 416;
      swapped = true;
      ws.send(Buffer.from(toBinary(ServerMessageSchema, msg)));
    });
  });
  return {
    arm: () => {
      armed = true;
    },
    swapped: () => swapped,
  };
}

/**
 * 框（`.modal`：離開確認、驗算面板）開著時，框外還按得到或 Tab 得到的元件（L-820）。應該是空的：
 * 框開著時只能操作框裡的東西。看得見、沒被 inert 擋住、沒停用的連結、按鈕、表單元件與可聚焦元素都算。
 */
export function reachableOutsideModal(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const open = Array.from(document.querySelectorAll<HTMLElement>('.modal')).filter(
      (m) => !m.hidden && m.getClientRects().length > 0,
    );
    if (open.length === 0) return ['（沒有開著的框）'];
    const sel = 'a[href], button, input, select, textarea, [tabindex]:not([tabindex="-1"])';
    return Array.from(document.querySelectorAll<HTMLElement>(sel))
      .filter((e) => !open.some((m) => m.contains(e)))
      .filter((e) => e.closest('[inert]') === null && e.getClientRects().length > 0)
      .filter((e) => !(e instanceof HTMLButtonElement && e.disabled))
      .map((e) => e.dataset['testid'] ?? e.getAttribute('aria-label') ?? e.textContent.trim());
  });
}
