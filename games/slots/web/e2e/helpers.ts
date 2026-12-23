// slots 的 L4 共用：等到能轉、轉一局、讀紀錄頁。等待一律等頁面上的事本身，不用固定秒數。
import { expect } from '@playwright/test';
import type { Page } from '@playwright/test';

/** 固定的玩家種子：測試建置才讀網址的 test_seed（src/app/testSeed.ts）。和 playwright.config.ts 的固定伺服器種子一起，每一局的結果事先就定了。 */
export const TEST_CLIENT_SEED = '0123456789abcdef0123456789abcdef';

const READY = 'button.spin:not([aria-disabled="true"])';

/** 追加流程播放中：主鈕是能按的「快停」，「略過全部」看得到也能按（game-rules §12.5）。開始播放的頭一段不收輸入，這裡會等它過去。 */
export async function expectPlaying(page: Page): Promise<void> {
  const spin = page.locator('button.spin');
  await expect(spin).toHaveText('快停');
  await expect(spin).toHaveAttribute('aria-disabled', 'false');
  const skip = page.getByTestId('skip');
  await expect(skip).toBeVisible();
  await expect(skip).toHaveAttribute('aria-disabled', 'false');
}

/** 打開一款，等到「旋轉」可以按。 */
export async function open(page: Page, query = ''): Promise<void> {
  await page.goto(`/${query}`);
  await page.waitForSelector(READY);
}

/**
 * 按「旋轉」並等到這一局連同追加流程都播完。
 * 接管主鍵的流程（鎖定重轉、連消）播放中主鈕是能按的「快停」，所以「能按」不等於播完：要一次看三件事，
 * 字是「旋轉」、能按、主畫面不在停輪中（view.ts 的 .rolling）。只看能按時，連轉幾局會在播放途中返回、下一次按到「快停」。
 */
export async function spin(page: Page): Promise<void> {
  const button = page.locator('button.spin');
  await button.click();
  await expect(button).toHaveAttribute('aria-disabled', 'true');
  await page.waitForFunction(
    () => {
      const b = document.querySelector('button.spin');
      return (
        b?.textContent === '旋轉' &&
        b.getAttribute('aria-disabled') === 'false' &&
        document.querySelector('.g.rolling') === null
      );
    },
    null,
    { timeout: 30_000 },
  );
}

/**
 * 慶祝的看板只佔轉輪最下面一列（game-rules §12.3；驗收 c-slots-fx F13），上面兩列的中獎格子與連線看得到。
 * 容許往上多出一列高的一成：那是符號四周的留白（符號佔格子 84%）。回傳看板的寬度。
 */
export async function boardOnLastRow(page: Page): Promise<number> {
  const board = await page.locator('.fx-board').boundingBox();
  const reel = await page.locator('.reel').first().boundingBox();
  if (board === null || reel === null) throw new Error('看板或轉輪不在畫面上');
  const row = reel.height / 3;
  expect(board.y).toBeGreaterThanOrEqual(reel.y + row * 1.9);
  expect(board.y + board.height).toBeLessThanOrEqual(reel.y + reel.height + row * 0.1);
  return board.width;
}

/** 大獎以上看板跑分時，贏分欄寫的字（game-rules §12.3；驗收 c-slots-fx F19）。 */
export const PENDING_WIN = '跑分中';

/** 看板的「n 倍押注」至少 14 px（設計符記 font.size.sm；驗收 c-slots-fx F21）。回傳量到的字級。 */
export async function boardTimesReadable(page: Page): Promise<number> {
  const px = await page.locator('.fx-x').evaluate((e) => parseFloat(getComputedStyle(e).fontSize));
  expect(px).toBeGreaterThanOrEqual(14);
  return px;
}

/** 重新整理或重開後記下的畫面變化（watchNextLoad）。 */
export interface Seen {
  labels: string[];
  why: string[];
  moves: number;
}

/** 這一頁下一次載入起（頁面的程式還沒跑就開始）記下：主鈕出現過的字、提示行出現過的字、轉輪移動了幾次。 */
export async function watchNextLoad(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const seen = { labels: [] as string[], why: [] as string[], moves: 0 };
    (window as unknown as { loadSeen: typeof seen }).loadSeen = seen;
    new MutationObserver((records) => {
      for (const r of records) {
        const el = r.target instanceof Element ? r.target : r.target.parentElement;
        if (el === null) continue;
        if (r.type === 'attributes' && el.classList.contains('strip')) seen.moves++;
        const spin = el.closest('button.spin');
        if (spin !== null) seen.labels.push(spin.textContent);
        const why = el.closest('.why');
        if (why !== null) seen.why.push(why.textContent);
      }
    }).observe(document, {
      subtree: true,
      childList: true,
      characterData: true,
      attributes: true,
      attributeFilter: ['style'],
    });
  });
}

/** watchNextLoad 從這一頁載入起記下的。 */
export const seenSinceLoad = (page: Page): Promise<Seen> =>
  page.evaluate(() => (window as unknown as { loadSeen: Seen }).loadSeen);

/** 紀錄頁最新一局的明細：承諾、玩家種子、盤面與事實欄，原樣回傳給呼叫端比對。 */
export async function lastRound(
  page: Page,
): Promise<{ facts: string; seeds: string; board: string }> {
  await page.click('button.rec');
  const row = page.locator('.rounds button').first();
  await row.waitFor();
  await row.click();
  await page.waitForSelector('.hdt:not([hidden]) .facts');
  return page.evaluate(() => {
    const text = (s: string): string => document.querySelector(`.hdt ${s}`)?.textContent ?? '';
    return {
      facts: text('.facts'),
      seeds: text('.seeds'),
      board: document.querySelector('.hdt .board')?.innerHTML ?? '',
    };
  });
}

/** 紀錄頁明細的事實欄，逐列讀成 [名稱, 內容]。 */
export async function facts(page: Page): Promise<[string, string][]> {
  return page.evaluate(() =>
    [...document.querySelectorAll('.hdt .facts dt')].map((dt): [string, string] => [
      dt.textContent,
      dt.nextElementSibling?.textContent ?? '',
    ]),
  );
}

/** 主畫面的版面量測（L-1601）：哪些元件超出畫面、上列哪些元件互相重疊、招牌的字超出框幾 px、轉輪頂端在哪。 */
export interface Layout {
  readonly outside: readonly string[];
  readonly headerHits: readonly string[];
  readonly signCut: number;
  readonly reelTop: number;
}

export async function layout(page: Page): Promise<Layout> {
  return page.evaluate(() => {
    const box = (e: Element): DOMRect => e.getBoundingClientRect();
    const shown = (e: Element): boolean => e instanceof HTMLElement && e.offsetParent !== null;
    const name = (e: Element): string => e.className || e.tagName.toLowerCase();
    const parts = [...document.querySelectorAll('.g > *, .g .skip, .g .chips button')].filter(
      shown,
    );
    const outside = parts
      .filter((e) => {
        const r = box(e);
        return (
          r.left < -0.5 ||
          r.top < -0.5 ||
          r.right > innerWidth + 0.5 ||
          r.bottom > innerHeight + 0.5
        );
      })
      .map(name);
    const head = [...(document.querySelector('.hd')?.children ?? [])].filter(shown);
    const headerHits: string[] = [];
    head.forEach((a, i) => {
      for (const b of head.slice(i + 1)) {
        const p = box(a);
        const q = box(b);
        if (
          p.left < q.right - 0.5 &&
          q.left < p.right - 0.5 &&
          p.top < q.bottom - 0.5 &&
          q.top < p.bottom - 0.5
        )
          headerHits.push(`${name(a)} × ${name(b)}`);
      }
    });
    const sign = document.querySelector('.sign');
    const mach = document.querySelector('.mach');
    return {
      outside,
      headerHits,
      signCut: sign === null ? 0 : sign.scrollWidth - sign.clientWidth,
      reelTop: mach === null ? Number.NaN : Math.round(box(mach).top),
    };
  });
}
