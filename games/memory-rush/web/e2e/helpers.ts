// L4 共用：開頁、配對、等階段、讀測試鉤子（netcode §12）。
import { expect, test } from '@playwright/test';
import type { APIRequestContext, Page } from '@playwright/test';

export const Phase = { Waiting: 1, Countdown: 2, Playing: 3, Boss: 4, Settling: 5 } as const;
export { ROUND_TICKS } from '../src/shared/rules';

/** 開首頁、等 PixiJS 與測試鉤子就緒。首頁對 baseURL 解析（相對參照），prefix 專案才會開在前綴底下。 */
export async function openGame(page: Page, query = ''): Promise<void> {
  await page.goto(`./${query}`);
  await page.waitForSelector('body[data-ready="1"]');
  await page.waitForFunction(() => window.__MR_TEST__ !== undefined);
}

/** 開首頁、在大廳填好名稱，停在按「開始配對」之前。 */
async function readyInLobby(page: Page, name: string): Promise<void> {
  await openGame(page);
  await page.getByTestId('name').fill(name);
  await expect(page.getByTestId('start')).toBeEnabled();
}

/** 等到拿到房間與座位，回傳房間 id。 */
async function waitRoom(page: Page): Promise<string> {
  const handle = await page.waitForFunction(
    () => {
      const id = window.__MR_TEST__?.roomId() ?? '';
      return id === '' ? null : id;
    },
    undefined,
    { timeout: 20_000 },
  );
  const id = await handle.jsonValue();
  await handle.dispose();
  return id ?? '';
}

/** 單頁：在大廳輸入名稱、按開始配對，等到拿到房間與座位。多頁同房用 joinTogether。 */
export async function joinGame(page: Page, name: string): Promise<void> {
  await readyInLobby(page, name);
  await page.getByTestId('start').click();
  await waitRoom(page);
}

/**
 * 多頁同房（lessons L-040）：每頁都載入完、填好名稱之後，才一起按開始。
 * 伺服器從第一個人加入配對起只等 3 秒湊人（playwright.config.ts 的 MR_MATCH_WAIT_MS），頁面載入的快慢不能算進這個窗：
 * 各頁各自「載入 → 填名 → 按開始」的話，CI 上載入最慢的那頁會晚到、被分進新房。
 * 回傳共同的房間 id；沒有全部分進同一房就失敗，訊息附各頁的房間與按下開始的時間。
 */
export async function joinTogether(
  pages: readonly Page[],
  names: readonly string[],
): Promise<string> {
  if (names.length !== pages.length) throw new Error('joinTogether：頁數與名稱數不同');
  await Promise.all(pages.map((p, i) => readyInLobby(p, names[i] ?? '')));
  const t0 = Date.now();
  const pressedMs = await Promise.all(
    pages.map(async (p) => {
      await p.getByTestId('start').click();
      return Date.now() - t0;
    }),
  );
  const rooms = await Promise.all(pages.map((p) => waitRoom(p)));
  expect(
    new Set(rooms).size,
    `房間：${rooms.join(', ')}；各頁按下開始的時間（ms）：${pressedMs.join(', ')}`,
  ).toBe(1);
  return rooms[0] ?? '';
}

/** 鉤子 predictions() 的一筆（netcode §12）。 */
export interface PredictionView {
  clientSeq: number;
  bet: number;
  status: string;
  bulletId: number;
  reason: number;
}

/** 同一個 JS 工作內讀出的鉤子狀態：欄位之間可以互相比較。籌碼欄位都是自己座位的。 */
export interface Sample {
  tick: number;
  desync: number;
  /** 權威籌碼（鏡像的 seats[seat].chips）。 */
  chips: number;
  /** 累計派彩。命中派彩隨時會讓 chips 往上跳；chips − paidOut 只隨開火與到期退還變動。 */
  paidOut: number;
  /** 顯示用籌碼 = 權威籌碼 − 未確認押注（netcode §6）。 */
  displayChips: number;
  predictions: PredictionView[];
}

/** 在取樣之間送出的一發；unchecked 走 fireUnchecked（跳過本地預檢）。 */
export interface Shot {
  angle: number;
  bet: number;
  unchecked?: boolean;
}

/**
 * 在同一個 JS 工作內：取樣、依序開火、再取樣（lessons L-040）。
 * 兩次 page.evaluate 之間瀏覽器會處理新到的 Frame，命中派彩與到期退還隨時會改籌碼；
 * 要互相比較的值一律取自同一次呼叫，不拿兩次 evaluate 讀到的值比較。shots 為空就是單純取樣。
 */
export async function sampleAround(
  page: Page,
  shots: readonly Shot[] = [],
): Promise<{ before: Sample; seqs: number[]; after: Sample }> {
  return page.evaluate((list) => {
    const h = window.__MR_TEST__;
    if (h === undefined) throw new Error('沒有測試鉤子');
    // 欄位改名或拿掉時會讀到 undefined，相減得 NaN；toBe 用 Object.is，NaN 等於 NaN，
    // 斷言會默默通過。所以每個數字都先確認是有限的數。
    const num = (v: unknown, name: string): number => {
      if (typeof v !== 'number' || !Number.isFinite(v)) {
        throw new Error(`${name} 不是有限的數字：${String(v)}`);
      }
      return v;
    };
    const read = (): Sample => {
      const seat = h.seat();
      const state = h.publicState() as { seats?: { chips?: unknown; paidOut?: unknown }[] };
      const me = state.seats?.[seat];
      if (me === undefined) throw new Error(`publicState 沒有座位 ${String(seat)}`);
      return {
        tick: num(h.tick(), 'tick'),
        desync: num(h.desyncCount(), 'desyncCount'),
        chips: num(me.chips, 'chips'),
        paidOut: num(me.paidOut, 'paidOut'),
        displayChips: num(h.displayChips(), 'displayChips'),
        predictions: h.predictions(),
      };
    };
    const before = read();
    const seqs = list.map((s) =>
      s.unchecked === true ? h.fireUnchecked(s.angle, s.bet) : h.fire(s.angle, s.bet),
    );
    return { before, seqs, after: read() };
  }, shots);
}

/** 同一瞬間讀出可以互相比較的值（見 sampleAround）。 */
export async function sample(page: Page): Promise<Sample> {
  return (await sampleAround(page)).after;
}

export async function waitPhase(page: Page, phase: number, timeout = 20_000): Promise<void> {
  await page.waitForFunction((p) => (window.__MR_TEST__?.phase() ?? 0) >= p, phase, { timeout });
}

export async function waitResult(page: Page, timeout = 130_000): Promise<void> {
  await page.waitForFunction(() => window.__MR_TEST__?.result() !== null, undefined, { timeout });
}

/** 合法角度範圍的中間值加上偏移（夾在範圍內）。 */
export async function aimAt(page: Page, offset: number): Promise<number> {
  const [lo, hi] = await page.evaluate(() => window.__MR_TEST__?.aimRange() ?? [0, 0]);
  return Math.max(lo, Math.min(hi, Math.round((lo + hi) / 2 + offset)));
}

/** 在頁面內每 intervalMs 以隨機角度開一槍（走與 UI 相同的路徑），直到結算。 */
export async function autoFire(page: Page, intervalMs: number, bet: number): Promise<void> {
  await page.evaluate(
    ([ms, b]) => {
      const hook = window.__MR_TEST__;
      if (hook === undefined) return;
      const [lo, hi] = hook.aimRange();
      const id = window.setInterval(() => {
        if (hook.result() !== null) {
          window.clearInterval(id);
          return;
        }
        hook.fire(Math.round(lo + Math.random() * (hi - lo)), b);
      }, ms);
    },
    [intervalMs, bet] as const,
  );
}

/** 伺服器在測試模式提供的狀態雜湊（保留最近 200 tick；沒有回 null）。 */
export async function serverHash(
  request: APIRequestContext,
  room: string,
  tick: number,
): Promise<string | null> {
  const res = await request.get(
    `/debug/hash?room=${encodeURIComponent(room)}&tick=${String(tick)}`,
  );
  if (res.status() === 404) return null;
  expect(res.status()).toBe(200);
  return (await res.text()).trim();
}

/** 失敗時把每頁的 publicState() 附到報告（L4：失敗時保存四頁狀態）。 */
export async function attachStates(pages: readonly Page[]): Promise<void> {
  for (const [i, p] of pages.entries()) {
    const state = await p
      .evaluate(() => JSON.stringify(window.__MR_TEST__?.publicState() ?? null))
      .catch((e: unknown) => `讀不到：${String(e)}`);
    await test.info().attach(`publicState-${String(i + 1)}.json`, {
      body: state,
      contentType: 'application/json',
    });
  }
}
