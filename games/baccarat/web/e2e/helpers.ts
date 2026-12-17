// L4 共用：開牌桌、等階段、押一注、打開驗算面板。
import { create, fromBinary, toBinary } from '@bufbuild/protobuf';
import { expect } from '@playwright/test';
import type { Page } from '@playwright/test';
import { Area, DealtCardSchema } from '../src/gen/baccarat/v1/common_pb';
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
  // 等伺服器收下（不是草稿的「押 100」）：之後讀到的積分才是扣過的。
  await expect(page.locator('[data-my=B] .placed')).toHaveText('100');
}

/**
 * 讓下注時從籌碼列飛出去的那枚籌碼飛 2 秒（平常 320 ms）：伺服器收下注可能比它落地快，這裡把「注已經收下、籌碼還在飛」
 * 變成每次都發生，不看機器快慢。只動收注階段的；結果演出的籌碼照原樣飛。要在開頁之前呼叫；slowed 說真的放慢過沒有。
 */
export async function slowBetChip(
  page: Page,
): Promise<{ readonly slowed: () => Promise<boolean> }> {
  await page.addInitScript((ms) => {
    // 籌碼加進畫面和開始飛在同一個工作裡，這裡接著就跑：改得到它剛開始的動畫。
    new MutationObserver((changes) => {
      if (document.querySelector<HTMLElement>('.stage')?.dataset['phase'] !== 'open') return;
      for (const n of changes.flatMap((c) => Array.from(c.addedNodes))) {
        if (!(n instanceof HTMLElement) || !n.classList.contains('fly')) continue;
        for (const run of n.getAnimations()) {
          run.effect?.updateTiming({ duration: ms });
          document.documentElement.dataset['betChipSlowed'] = 'yes';
        }
      }
    }).observe(document, { childList: true, subtree: true });
  }, 2_000);
  return {
    slowed: () => page.evaluate(() => document.documentElement.dataset['betChipSlowed'] === 'yes'),
  };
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

/**
 * 演出用的局（art-direction §6.1）：arm 之後的第一則發牌訊息換成閒補牌的五張牌，勝方照伺服器的那一局，
 * 結果與積分都對得上；翻牌時刻排進伺服器的發牌時間裡（第 5 張在發牌開始後 3.2 秒，牌背 2.4 秒發出），一定有瞇牌可以按。
 * 瞇牌只能在牌背發出到翻牌之間按住（不到一秒）：等的時候用 pressSqueeze，不要用一般的輪詢。
 * 閒 3♣ 2♦、莊 K♠ 6♥：閒 5 點補牌、莊 6 點停牌；補 4♠ 閒贏 9:6、補 K♣ 莊贏 6:5、補 A♠ 和局 6:6。
 */
export async function fiveCardRound(page: Page): Promise<CardSwap> {
  const FIRST = [41, 12, 27, 18] as const;
  const THIRD: Readonly<Record<number, readonly [number, number, number]>> = {
    [Area.PLAYER]: [3, 9, 6],
    [Area.BANKER]: [51, 5, 6],
    [Area.TIE]: [0, 6, 6],
  };
  const AT = [700, 1_050, 1_400, 1_750, 3_200] as const;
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
      const msg = fromBinary(ServerMessageSchema, new Uint8Array(m as ArrayLike<number>));
      const d = msg.payload.case === 'dealt' ? msg.payload.value : undefined;
      const third = d === undefined ? undefined : THIRD[d.winner];
      const first = d?.cards[0];
      if (d === undefined || third === undefined || first === undefined) {
        ws.send(m);
        return;
      }
      const start = first.revealAtMs - 700n;
      const sides = [Area.PLAYER, Area.BANKER, Area.PLAYER, Area.BANKER, Area.PLAYER];
      d.cards = [...FIRST, third[0]].map((card, i) =>
        create(DealtCardSchema, {
          card,
          side: sides[i] ?? Area.PLAYER,
          revealAtMs: start + BigInt(AT[i] ?? 0),
        }),
      );
      d.playerPoints = third[1];
      d.bankerPoints = third[2];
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

/** 瞇牌一出現就按住（逐格檢查，不用輪詢：能按住的時間不到一秒）。 */
export async function pressSqueeze(page: Page): Promise<void> {
  await page.waitForFunction(
    () => {
      const box = document.querySelector<HTMLElement>('.sq');
      return box !== null && !box.hidden && box.dataset['state'] === 'offer';
    },
    undefined,
    { polling: 'raf', timeout: 30_000 },
  );
  const card = await page.locator('.sqc').boundingBox();
  if (card === null) throw new Error('瞇牌的牌不在畫面上');
  await page.mouse.move(card.x + card.width / 2, card.y + card.height / 2);
  await page.mouse.down();
}

/**
 * 結果到了之後等籌碼到了：在那之前，「紀錄」與路單的按鈕都還不講這一局（art-direction §6.1 原則 4）。
 * 已經換到下一局也算，上一局一定看得到。
 */
export async function waitLanded(page: Page): Promise<void> {
  await page.waitForFunction(
    () =>
      document.querySelector<HTMLElement>('.stage')?.dataset['phase'] !== 'result' ||
      document.querySelector('[data-act=main]')?.textContent.includes('下一局') === true,
    undefined,
    { polling: 'raf', timeout: 10_000 },
  );
}

/**
 * 等主按鈕出現「下一局」（逐格檢查）：瞇牌拖久了，演完到下一局開始只剩幾百毫秒（art-direction §6.1 的壓縮），
 * 一般的輪詢約一秒一次會漏掉。
 */
export async function waitNextRound(page: Page): Promise<void> {
  await page.waitForFunction(
    () => document.querySelector('[data-act=main]')?.textContent.includes('下一局') === true,
    undefined,
    { polling: 'raf', timeout: 10_000 },
  );
}
